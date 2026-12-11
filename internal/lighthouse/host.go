package lighthouse

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/hostwire"
	"github.com/basilyes/friends_network/internal/signing"
)

const hostIdleTimeout = 30 * time.Second

// handleHostConn authenticates the preamble and serves state or relays one
// invitation acceptance.
func (i *Instance) handleHostConn(conn *trackedConn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(hostIdleTimeout))

	var auth apiv1.HostAuth
	if err := hostwire.ReadJSON(conn, &auth); err != nil {
		return
	}
	binding := i.binding()
	if binding == nil {
		refuse(conn, auth, apiv1.CodeUnavailable, "lighthouse has no provider")
		return
	}
	if err := validateHostAuth(auth, binding, i.state.InstanceID); err != nil {
		refuse(conn, auth, apiv1.CodeUnauthorized, err.Error())
		return
	}
	nonceKey := auth.DeviceKey + "|" + auth.Nonce
	if !i.replays.Add(nonceKey, time.Now(), 2*signing.MaxClockSkew) {
		refuse(conn, auth, apiv1.CodeConflict, "request nonce has already been used")
		return
	}
	switch auth.Purpose {
	case apiv1.PurposeState:
		i.serveState(conn, auth)
	case apiv1.PurposeEnroll:
		if !i.limiter.allow("enroll:"+remoteIP(conn.RemoteAddr().String()), i.cfg.ClaimRateLimit, time.Duration(i.cfg.ClaimRateWindowSeconds)*time.Second) {
			writeEnrollmentError(conn, apiv1.CodeRateLimited, "too many enrollment attempts")
			return
		}
		i.relayEnrollment(conn, auth)
	default:
		writeStateError(conn, apiv1.CodeBadRequest, "unknown purpose")
	}
}

func (i *Instance) binding() *ProviderBinding {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.state.Provider == nil {
		return nil
	}
	b := *i.state.Provider
	return &b
}

func validateHostAuth(auth apiv1.HostAuth, b *ProviderBinding, lighthouseID string) error {
	if auth.APIVersion != apiv1.Version {
		return fmt.Errorf("unsupported API version %q", auth.APIVersion)
	}
	if auth.ProviderID != b.ProviderID || auth.NetworkID != b.NetworkID {
		return errors.New("preamble is for a different provider or network")
	}
	if auth.LighthouseID != lighthouseID {
		return errors.New("preamble is for a different lighthouse")
	}
	if auth.Purpose == apiv1.PurposeEnroll && auth.InviteHash == "" {
		return errors.New("enrollment preamble has no invite hash")
	}
	if auth.Purpose == apiv1.PurposeState && auth.InviteHash != "" {
		return errors.New("state preamble carries an invite hash")
	}
	return signing.VerifyHost(auth.DeviceKey, auth.ProviderID, auth.NetworkID, auth.LighthouseID,
		auth.Purpose, auth.InviteHash, auth.Timestamp, auth.Nonce, auth.Signature, time.Now(), signing.MaxClockSkew)
}

func (i *Instance) serveState(conn net.Conn, auth apiv1.HostAuth) {
	entry, ok := i.lookupState(auth.DeviceKey)
	if !ok {
		writeStateResult(conn, apiv1.StateResult{OK: false, Error: &apiv1.ErrorResponse{Code: apiv1.CodeNotFound, Message: "no cached state for this device"}})
		return
	}
	if err := hostwire.WriteJSON(conn, apiv1.StateResult{OK: true, Entry: &entry}); err != nil {
		return
	}
	if err := i.recordObservation(auth.DeviceKey, entry.HostID, entry.Revision, time.Now()); err != nil {
		return
	}
	go i.reportObservations(context.Background())
}

func (i *Instance) relayEnrollment(conn net.Conn, auth apiv1.HostAuth) {
	inv, ok := i.lookupInvite(auth.InviteHash, time.Now())
	if !ok {
		writeEnrollmentError(conn, apiv1.CodeNotFound, "invite is not published here or has expired")
		return
	}
	i.mu.Lock()
	binding := i.state.Provider
	var at *activeTunnel
	if binding != nil {
		at = i.tunnels[binding.ProviderID]
	}
	i.mu.Unlock()
	if binding == nil || at == nil || at.mux == nil {
		// Refuse without consuming the invite. The host may retry later.
		writeEnrollmentError(conn, apiv1.CodeUnavailable, "provider is not connected; retry later")
		return
	}
	local, remote := net.Pipe()
	stream, err := at.mux.Open(remote)
	if err != nil {
		local.Close()
		writeEnrollmentError(conn, apiv1.CodeUnavailable, "provider relay is unavailable")
		return
	}
	defer stream.Close()
	defer local.Close()

	hdr := apiv1.InviteRelayHeader{
		APIVersion: apiv1.Version, ProviderID: binding.ProviderID, NetworkID: binding.NetworkID,
		LighthouseID: i.state.InstanceID, DeviceKey: auth.DeviceKey, InviteHash: auth.InviteHash,
	}
	if err := hostwire.WriteJSON(local, hdr); err != nil {
		writeEnrollmentError(conn, apiv1.CodeUnavailable, "provider relay failed")
		return
	}
	body, err := hostwire.ReadBlob(conn)
	if err != nil {
		return
	}
	if err := hostwire.WriteBlob(local, body); err != nil {
		writeEnrollmentError(conn, apiv1.CodeUnavailable, "provider relay failed")
		return
	}
	resp, err := hostwire.ReadBlob(local)
	if err != nil {
		writeEnrollmentError(conn, apiv1.CodeUnavailable, "provider did not answer")
		return
	}
	_ = hostwire.WriteBlob(conn, resp)
	_ = inv
}

func writeStateResult(conn net.Conn, result apiv1.StateResult) {
	_ = hostwire.WriteJSON(conn, result)
}

func writeStateError(conn net.Conn, code, msg string) {
	writeStateResult(conn, apiv1.StateResult{OK: false, Error: &apiv1.ErrorResponse{Code: code, Message: msg}})
}

func refuse(conn net.Conn, auth apiv1.HostAuth, code, msg string) {
	if auth.Purpose == apiv1.PurposeEnroll {
		writeEnrollmentError(conn, code, msg)
		return
	}
	writeStateError(conn, code, msg)
}

func writeEnrollmentError(conn net.Conn, code, msg string) {
	_ = hostwire.WriteJSON(conn, apiv1.EnrollmentReply{Error: &apiv1.ErrorResponse{Code: code, Message: msg}})
}

// reportObservations delivers the latest observation per host to the provider.
// It is best-effort and leaves the observations in the cache for reconnect.
func (i *Instance) reportObservations(ctx context.Context) {
	obs := i.pendingObservations()
	if len(obs) == 0 {
		return
	}
	i.mu.Lock()
	binding := i.state.Provider
	var at *activeTunnel
	if binding != nil {
		at = i.tunnels[binding.ProviderID]
	}
	i.mu.Unlock()
	if at == nil || at.mux == nil {
		return
	}
	payload, err := json.Marshal(apiv1.TunnelControl{Type: apiv1.TunnelControlObserve, Observed: obs})
	if err != nil {
		return
	}
	_, _ = at.mux.Control(payload)
}

func (i *Instance) maintenance(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			i.sweepExpiredInvites(time.Now())
			i.reportObservations(ctx)
		}
	}
}

// replayCache remembers host nonces for the timestamp window.
type replayCache struct {
	mu   sync.Mutex
	seen map[string]time.Time
}

func newReplayCache() *replayCache { return &replayCache{seen: map[string]time.Time{}} }

func (c *replayCache) Add(key string, now time.Time, ttl time.Duration) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, exp := range c.seen {
		if !exp.After(now) {
			delete(c.seen, k)
		}
	}
	if exp, ok := c.seen[key]; ok && exp.After(now) {
		return false
	}
	c.seen[key] = now.Add(ttl)
	return true
}
