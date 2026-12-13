package provider

import (
	"context"
	"encoding/json"
	"io"
	"sync"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/hostwire"
	"github.com/basilyes/friends_network/internal/ids"
	"github.com/basilyes/friends_network/internal/pki"
)

// relayConn adapts a tunnel stream to the io.ReadWriteCloser the mux pumps.
type relayConn struct {
	remoteReader *io.PipeReader // mux writes peer data here
	remoteWriter *io.PipeWriter
	localReader  *io.PipeReader // mux reads data written by the handler
	localWriter  *io.PipeWriter
	once         sync.Once
}

func newRelayConn() *relayConn {
	rr, rw := io.Pipe()
	lr, lw := io.Pipe()
	return &relayConn{remoteReader: rr, remoteWriter: rw, localReader: lr, localWriter: lw}
}

// Read returns bytes the local handler wrote; the mux forwards them to the peer.
func (c *relayConn) Read(p []byte) (int, error) { return c.localReader.Read(p) }

// Write delivers peer bytes to the local handler.
func (c *relayConn) Write(p []byte) (int, error) { return c.remoteWriter.Write(p) }

func (c *relayConn) Close() error {
	c.once.Do(func() {
		c.remoteReader.Close()
		c.remoteWriter.Close()
		c.localReader.Close()
		c.localWriter.Close()
	})
	return nil
}

// handleInviteRelay processes one invitation stream opened by a lighthouse. It
// never parses tunnel framing; the relay header is the only structured part.
// The registration identifies the lighthouse instance on the wire and the
// provider-local row that owns the invite.
func (s *Service) handleInviteRelay(ctx context.Context, conn *relayConn, lh LighthouseRecord) {
	defer conn.Close()
	var hdr apiv1.InviteRelayHeader
	if err := hostwire.ReadJSON(conn.remoteReader, &hdr); err != nil {
		return
	}
	fail := func(code, msg string) {
		s.writeEnrollmentResult(conn, nil, apiv1.EnrollmentResult{OK: false, Error: &apiv1.ErrorResponse{Code: code, Message: msg}})
	}
	if hdr.APIVersion != apiv1.Version {
		fail(apiv1.CodeIncompatibleVersion, "unsupported relay API version")
		return
	}
	if hdr.ProviderID != s.provider.ID || hdr.LighthouseID != lh.InstanceID {
		fail(apiv1.CodeForbidden, "relay is for a different provider or lighthouse")
		return
	}
	inv, err := s.store.GetInviteByHash(ctx, hdr.InviteHash)
	if err != nil {
		fail(apiv1.CodeNotFound, "invite not found")
		return
	}
	if inv.NetworkID != hdr.NetworkID || inv.LighthouseID != lh.ID {
		fail(apiv1.CodeForbidden, "invite is for a different network or lighthouse")
		return
	}
	if inv.UsedAt != nil {
		fail(apiv1.CodeUsed, "invite has already been used")
		return
	}
	if inv.RevokedAt != nil {
		fail(apiv1.CodeForbidden, "invite has been revoked")
		return
	}
	if s.Now().After(inv.ExpiresAt) {
		fail(apiv1.CodeExpired, "invite expired at "+inv.ExpiresAt.UTC().Format(time.RFC3339))
		return
	}
	if len(inv.EncryptedPrivateKey) == 0 {
		fail(apiv1.CodeUnavailable, "invite key is no longer available")
		return
	}
	priv, err := pki.Decrypt(s.master, inv.EncryptedPrivateKey)
	if err != nil {
		fail(apiv1.CodeUnavailable, "invite key cannot be unlocked")
		return
	}
	blob, err := hostwire.ReadBlob(conn.remoteReader)
	if err != nil {
		return
	}
	var box apiv1.SealedBox
	if err := apiv1.DecodeStrictBytes(blob, &box); err != nil {
		fail(apiv1.CodeBadRequest, "invalid acceptance envelope")
		return
	}
	plain, err := pki.OpenBox(priv, box, pki.InviteAcceptanceAAD(s.provider.ID, inv.NetworkID, hdr.InviteHash))
	if err != nil {
		fail(apiv1.CodeUnauthorized, "acceptance could not be decrypted")
		return
	}
	var acc apiv1.InviteAcceptance
	if err := apiv1.DecodeStrictBytes(plain, &acc); err != nil {
		fail(apiv1.CodeBadRequest, "invalid acceptance")
		return
	}
	if acc.ProviderID != s.provider.ID || acc.NetworkID != inv.NetworkID {
		fail(apiv1.CodeForbidden, "acceptance is for a different provider or network")
		return
	}
	if acc.DevicePublicKey != hdr.DeviceKey {
		fail(apiv1.CodeUnauthorized, "acceptance device key does not match the preamble")
		return
	}
	if ids.HashToken(acc.Token) != hdr.InviteHash {
		fail(apiv1.CodeForbidden, "acceptance token does not match the invite")
		return
	}
	entry, err := s.enrollAcceptance(ctx, inv, acc)
	if err != nil {
		code := apiv1.CodeBadRequest
		if ee, ok := err.(*EnrollmentError); ok {
			code = ee.Response.Code
		}
		fail(code, err.Error())
		return
	}
	hostKey, keyErr := pki.ParseNebulaPublicPEM([]byte(acc.NebulaPublicKey))
	if keyErr != nil {
		hostKey = nil
	}
	s.writeEnrollmentResult(conn, hostKey, apiv1.EnrollmentResult{OK: true, Entry: entry})
}

func (s *Service) writeEnrollmentResult(conn *relayConn, hostKey []byte, result apiv1.EnrollmentResult) {
	if len(hostKey) == 0 {
		_ = hostwire.WriteJSON(conn.localWriter, apiv1.EnrollmentReply{Error: result.Error})
		return
	}
	plain, err := json.Marshal(result)
	if err != nil {
		return
	}
	deviceKey := ""
	if result.Entry != nil {
		deviceKey = result.Entry.DeviceKey
	}
	box, err := pki.SealTo(hostKey, plain, pki.EnrollmentResultAAD(deviceKey))
	if err != nil {
		return
	}
	_ = hostwire.WriteJSON(conn.localWriter, apiv1.EnrollmentReply{Sealed: &box})
}

// enrollAcceptance converts a decrypted acceptance to the normal enrollment
// path and publishes the resulting host entry.
func (s *Service) enrollAcceptance(ctx context.Context, inv *Invite, acc apiv1.InviteAcceptance) (*apiv1.HostEntry, error) {
	req := apiv1.EnrollmentRequest{
		APIVersion: apiv1.Version, NetworkID: acc.NetworkID, Token: acc.Token,
		Device: acc.Device, NebulaPublicKey: acc.NebulaPublicKey, DevicePublicKey: acc.DevicePublicKey,
		ProposedName: acc.ProposedName, ProposedGroups: acc.ProposedGroups,
		ExistingPrefixes: acc.ExistingPrefixes, ConflictingRoutes: acc.ConflictingRoutes,
		ExposureHints: acc.ExposureHints,
	}
	if _, err := s.Enroll(ctx, req); err != nil {
		return nil, err
	}
	_ = s.store.ClearInviteKey(ctx, inv.ID)
	device, err := s.store.GetDeviceByKey(ctx, s.provider.ID, acc.DevicePublicKey)
	if err != nil {
		return nil, err
	}
	host, err := s.store.GetHostByDevice(ctx, inv.NetworkID, device.ID)
	if err != nil {
		return nil, err
	}
	n, err := s.store.GetNetwork(ctx, inv.NetworkID)
	if err != nil {
		return nil, err
	}
	entry, err := s.buildHostEntry(ctx, n, host, acc.DevicePublicKey)
	if err != nil {
		return nil, err
	}
	return entry, nil
}
