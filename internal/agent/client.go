package agent

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/hostwire"
	"github.com/basilyes/friends_network/internal/ids"
	"github.com/basilyes/friends_network/internal/pki"
	"github.com/basilyes/friends_network/internal/signing"
)

// LighthouseClient speaks the host-facing lighthouse protocol. It never dials
// a provider.
type LighthouseClient struct {
	ProviderID            string
	NetworkID             string
	LighthouseID          string
	ControlPlanePublicKey string
	Endpoints             []apiv1.TransferEndpoint
	DeviceKey             ed25519.PrivateKey
	NebulaPrivateKey      []byte
	Timeout               time.Duration
	// UsedEndpoint records the endpoint of the last successful request.
	UsedEndpoint string
}

// EnrollClient builds a client pinned to the single lighthouse in an invite.
func EnrollClient(inv *apiv1.Invite, deviceKey ed25519.PrivateKey, nebulaPriv []byte) (*LighthouseClient, error) {
	if len(inv.TransferEndpoints) != 1 {
		return nil, fmt.Errorf("an invite must name exactly one lighthouse, got %d", len(inv.TransferEndpoints))
	}
	ep := inv.TransferEndpoints[0]
	return &LighthouseClient{
		ProviderID: inv.ProviderID, NetworkID: inv.NetworkID, LighthouseID: ep.LighthouseID,
		ControlPlanePublicKey: inv.ControlPlanePublicKey, Endpoints: inv.TransferEndpoints,
		DeviceKey: deviceKey, NebulaPrivateKey: nebulaPriv, Timeout: 30 * time.Second,
	}, nil
}

func decodeBase64(s string) ([]byte, error) { return base64.StdEncoding.DecodeString(s) }

func (c *LighthouseClient) deviceKeyString() string {
	return signing.PublicKeyHeader(c.DeviceKey.Public().(ed25519.PublicKey))
}

func (c *LighthouseClient) preamble(purpose, inviteHash, lighthouseID string) (apiv1.HostAuth, error) {
	nonce, err := signing.NewNonce()
	if err != nil {
		return apiv1.HostAuth{}, err
	}
	now := time.Now().Unix()
	auth := apiv1.HostAuth{
		APIVersion: apiv1.Version, ProviderID: c.ProviderID, NetworkID: c.NetworkID,
		LighthouseID: lighthouseID, DeviceKey: c.deviceKeyString(), Purpose: purpose,
		InviteHash: inviteHash, Timestamp: now, Nonce: nonce,
	}
	auth.Signature = signing.SignHost(c.DeviceKey, c.ProviderID, c.NetworkID, lighthouseID,
		purpose, auth.DeviceKey, inviteHash, now, nonce)
	return auth, nil
}

func (c *LighthouseClient) dial(ctx context.Context, address string) (net.Conn, error) {
	d := &net.Dialer{Timeout: 10 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	if c.Timeout > 0 {
		_ = conn.SetDeadline(time.Now().Add(c.Timeout))
	}
	return conn, nil
}

// FetchState retrieves the cached entry from any advertised endpoint.
func (c *LighthouseClient) FetchState(ctx context.Context) (*apiv1.HostEntry, *apiv1.State, error) {
	if len(c.Endpoints) == 0 {
		return nil, nil, fmt.Errorf("no advertised transfer endpoints")
	}
	var errs []string
	var firstErr error
	for _, ep := range c.Endpoints {
		entry, state, err := c.fetchEndpoint(ctx, ep)
		if err == nil {
			c.UsedEndpoint = ep.Address
			return entry, state, nil
		}
		if firstErr == nil {
			firstErr = err
		}
		errs = append(errs, ep.Address+": "+err.Error())
	}
	// Preserve a typed refusal (for example not_found for a revoked host) when
	// there is only one endpoint; a multi-endpoint failure is a transport error.
	if len(c.Endpoints) == 1 && firstErr != nil {
		return nil, nil, firstErr
	}
	return nil, nil, fmt.Errorf("no lighthouse could serve state: %s", strings.Join(errs, "; "))
}

func (c *LighthouseClient) fetchEndpoint(ctx context.Context, ep apiv1.TransferEndpoint) (*apiv1.HostEntry, *apiv1.State, error) {
	conn, err := c.dial(ctx, ep.Address)
	if err != nil {
		return nil, nil, err
	}
	defer conn.Close()
	auth, err := c.preamble(apiv1.PurposeState, "", ep.LighthouseID)
	if err != nil {
		return nil, nil, err
	}
	if err := hostwire.WriteJSON(conn, auth); err != nil {
		return nil, nil, err
	}
	var res apiv1.StateResult
	if err := hostwire.ReadJSON(conn, &res); err != nil {
		return nil, nil, err
	}
	if !res.OK {
		if res.Error != nil {
			return nil, nil, res.Error
		}
		return nil, nil, fmt.Errorf("lighthouse refused the request")
	}
	if res.Entry == nil {
		return nil, nil, fmt.Errorf("lighthouse returned no entry")
	}
	state, err := c.openEntry(res.Entry)
	if err != nil {
		return nil, nil, err
	}
	return res.Entry, state, nil
}

// Enroll redeems an invite through the designated lighthouse. It never fails
// over to another endpoint.
func (c *LighthouseClient) Enroll(ctx context.Context, inv *apiv1.Invite, device apiv1.DeviceInfo, nebulaPublicPEM string, existingPrefixes, conflictingRoutes []string) (*apiv1.HostEntry, *apiv1.State, error) {
	if len(c.Endpoints) != 1 {
		return nil, nil, fmt.Errorf("enrollment requires exactly one designated lighthouse")
	}
	address := c.Endpoints[0].Address
	entry, state, err := c.enrollEndpoint(ctx, inv, address, device, nebulaPublicPEM, existingPrefixes, conflictingRoutes)
	if err == nil {
		c.UsedEndpoint = address
		return entry, state, nil
	}
	// If the acceptance was processed but the response was lost, the initial
	// entry is already in the lighthouse cache.
	if e2, st2, ferr := c.fetchEndpoint(ctx, c.Endpoints[0]); ferr == nil {
		c.UsedEndpoint = address
		return e2, st2, nil
	}
	return nil, nil, err
}

func (c *LighthouseClient) enrollEndpoint(ctx context.Context, inv *apiv1.Invite, address string, device apiv1.DeviceInfo, nebulaPublicPEM string, existingPrefixes, conflictingRoutes []string) (*apiv1.HostEntry, *apiv1.State, error) {
	inviteHash := ids.HashToken(inv.Token)
	pub, err := pki.ParseX25519PublicKey(inv.InviteEncryptionPublicKey)
	if err != nil {
		return nil, nil, fmt.Errorf("invite encryption key: %w", err)
	}
	acc := apiv1.InviteAcceptance{
		APIVersion: apiv1.Version, ProviderID: inv.ProviderID, NetworkID: inv.NetworkID,
		Token: inv.Token, Device: device, NebulaPublicKey: nebulaPublicPEM,
		DevicePublicKey: c.deviceKeyString(), ProposedName: inv.ProposedName,
		ProposedGroups: inv.ProposedGroups, ExistingPrefixes: existingPrefixes,
		ConflictingRoutes: conflictingRoutes, ExposureHints: inv.ExposureHints,
	}
	plain, err := json.Marshal(acc)
	if err != nil {
		return nil, nil, err
	}
	box, err := pki.SealTo(pub, plain, pki.InviteAcceptanceAAD(inv.ProviderID, inv.NetworkID, inviteHash))
	if err != nil {
		return nil, nil, err
	}
	conn, err := c.dial(ctx, address)
	if err != nil {
		return nil, nil, err
	}
	defer conn.Close()
	auth, err := c.preamble(apiv1.PurposeEnroll, inviteHash, c.Endpoints[0].LighthouseID)
	if err != nil {
		return nil, nil, err
	}
	if err := hostwire.WriteJSON(conn, auth); err != nil {
		return nil, nil, err
	}
	blob, err := json.Marshal(box)
	if err != nil {
		return nil, nil, err
	}
	if err := hostwire.WriteBlob(conn, blob); err != nil {
		return nil, nil, err
	}
	var reply apiv1.EnrollmentReply
	if err := hostwire.ReadJSON(conn, &reply); err != nil {
		return nil, nil, err
	}
	if reply.Error != nil {
		return nil, nil, reply.Error
	}
	if reply.Sealed == nil {
		return nil, nil, fmt.Errorf("empty enrollment response")
	}
	opened, err := pki.OpenBox(c.NebulaPrivateKey, *reply.Sealed, pki.EnrollmentResultAAD(c.deviceKeyString()))
	if err != nil {
		return nil, nil, fmt.Errorf("decrypt enrollment response: %w", err)
	}
	var result apiv1.EnrollmentResult
	if err := apiv1.DecodeStrictBytes(opened, &result); err != nil {
		return nil, nil, err
	}
	if !result.OK {
		if result.Error != nil {
			return nil, nil, result.Error
		}
		return nil, nil, fmt.Errorf("enrollment rejected")
	}
	if result.Entry == nil {
		return nil, nil, fmt.Errorf("enrollment response has no state")
	}
	state, err := c.openEntry(result.Entry)
	if err != nil {
		return nil, nil, err
	}
	return result.Entry, state, nil
}

// openEntry verifies the provider signature and binding, then decrypts the
// state with the membership's Nebula key.
func (c *LighthouseClient) openEntry(entry *apiv1.HostEntry) (*apiv1.State, error) {
	env := entry.Envelope
	if entry.DeviceKey == "" || entry.DeviceKey != c.deviceKeyString() {
		return nil, fmt.Errorf("cache entry is bound to a different device key")
	}
	if env.ProviderID != c.ProviderID || env.NetworkID != c.NetworkID {
		return nil, fmt.Errorf("cache entry is for a different provider or network")
	}
	if env.DeviceKey != entry.DeviceKey || env.HostID != entry.HostID {
		return nil, fmt.Errorf("cache entry binding mismatch")
	}
	if env.Revision != entry.Revision || env.StateID != entry.StateID {
		return nil, fmt.Errorf("cache entry revision or state ID mismatch")
	}
	if pki.StateID(env.Ciphertext) != env.StateID {
		return nil, fmt.Errorf("cache entry state ID does not match its ciphertext")
	}
	if c.ControlPlanePublicKey == "" {
		return nil, fmt.Errorf("no provider signing key is pinned")
	}
	pub, err := pki.ParseEd25519PublicKey(c.ControlPlanePublicKey)
	if err != nil {
		return nil, fmt.Errorf("provider signing key: %w", err)
	}
	sig, err := decodeBase64(env.Signature)
	if err != nil {
		return nil, fmt.Errorf("cache entry signature encoding: %w", err)
	}
	if !ed25519.Verify(pub, []byte(pki.StateEnvelopeCanonical(env)), sig) {
		return nil, fmt.Errorf("cache entry is not signed by the trusted provider key")
	}
	aad := pki.StateEnvelopeAAD(env.ProviderID, env.NetworkID, env.HostID, env.DeviceKey, env.Revision)
	plain, err := pki.OpenBox(c.NebulaPrivateKey, apiv1.SealedBox{
		EphemeralPublicKey: env.EphemeralPublicKey, Nonce: env.Nonce, Ciphertext: env.Ciphertext,
	}, aad)
	if err != nil {
		return nil, fmt.Errorf("decrypt cached state: %w", err)
	}
	var state apiv1.State
	if err := apiv1.DecodeStrictBytes(plain, &state); err != nil {
		return nil, err
	}
	if state.ProviderID != c.ProviderID || state.NetworkID != c.NetworkID {
		return nil, fmt.Errorf("decrypted state is for a different provider or network")
	}
	if state.ControlPlanePublicKey != "" && state.ControlPlanePublicKey != c.ControlPlanePublicKey {
		return nil, fmt.Errorf("decrypted state names a different provider signing key")
	}
	return &state, nil
}
