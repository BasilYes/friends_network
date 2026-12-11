package provider

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/pki"
)

// buildHostEntry renders one provider-signed, host-encrypted cache entry. The
// ephemeral key is derived from the master key, host and revision so an
// unchanged revision always produces the same entry.
func (s *Service) buildHostEntry(ctx context.Context, n *Network, host *Host, deviceKey string) (*apiv1.HostEntry, error) {
	state, err := s.BuildState(ctx, n, host)
	if err != nil {
		return nil, err
	}
	plain, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	recipient, err := pki.ParseNebulaPublicPEM([]byte(host.NebulaPubKey))
	if err != nil {
		return nil, fmt.Errorf("host %s Nebula key: %w", host.Name, err)
	}
	eph, err := s.stateEphemeralKey(host.ID, n.Revision)
	if err != nil {
		return nil, err
	}
	aad := pki.StateEnvelopeAAD(s.provider.ID, n.ID, host.ID, deviceKey, n.Revision)
	nonce, err := s.stateNonce(host.ID, n.Revision)
	if err != nil {
		return nil, err
	}
	box, err := pki.SealToWithKeyNonce(recipient, eph, nonce, plain, aad)
	if err != nil {
		return nil, err
	}
	env := apiv1.StateEnvelope{
		ProviderID:         s.provider.ID,
		NetworkID:          n.ID,
		HostID:             host.ID,
		DeviceKey:          deviceKey,
		Revision:           n.Revision,
		StateID:            pki.StateID(box.Ciphertext),
		EphemeralPublicKey: box.EphemeralPublicKey,
		Nonce:              box.Nonce,
		Ciphertext:         box.Ciphertext,
	}
	sig, err := s.cp.Sign([]byte(pki.StateEnvelopeCanonical(env)))
	if err != nil {
		return nil, err
	}
	env.Signature = base64.StdEncoding.EncodeToString(sig)
	return &apiv1.HostEntry{
		DeviceKey: deviceKey,
		HostID:    host.ID,
		Revision:  n.Revision,
		StateID:   env.StateID,
		IssuedAt:  s.Now().UTC(),
		Envelope:  env,
	}, nil
}

// stateEphemeralKey derives a deterministic X25519 private key for a host and
// revision. It never leaves the provider.
func (s *Service) stateEphemeralKey(hostID string, revision int64) ([]byte, error) {
	if len(s.master) == 0 {
		return nil, pki.ErrBadKey
	}
	mac := hmac.New(sha256.New, s.master)
	mac.Write([]byte("friendsnet-state-ephemeral-v1\n" + hostID + "\n" + strconv.FormatInt(revision, 10)))
	return mac.Sum(nil), nil
}

// stateNonce derives a deterministic AES-GCM nonce for a host and revision.
// The ephemeral key is unique per (host, revision), so a stable nonce is safe
// and makes republishing an unchanged revision produce the same state ID.
func (s *Service) stateNonce(hostID string, revision int64) ([]byte, error) {
	if len(s.master) == 0 {
		return nil, pki.ErrBadKey
	}
	mac := hmac.New(sha256.New, s.master)
	mac.Write([]byte("friendsnet-state-nonce-v1\n" + hostID + "\n" + strconv.FormatInt(revision, 10)))
	return mac.Sum(nil)[:12], nil
}

// buildCacheUpdate renders a per-host update for one lighthouse. Both modes
// carry the current host entries and the invites targeting the lighthouse;
// snapshot replaces the lighthouse tables, while delta applies puts and deletes
// incrementally.
func (s *Service) buildCacheUpdate(ctx context.Context, n *Network, lighthouseID, mode string) (*apiv1.CacheUpdate, error) {
	hosts, err := s.store.ListHosts(ctx, n.ID)
	if err != nil {
		return nil, err
	}
	up := &apiv1.CacheUpdate{Revision: n.Revision, Mode: mode}
	for i := range hosts {
		h := &hosts[i]
		dev, err := s.store.GetDeviceByID(ctx, h.DeviceID)
		if err != nil {
			return nil, err
		}
		if h.RevokedAt != nil {
			up.HostsDelete = append(up.HostsDelete, dev.APIPubKey)
			continue
		}
		entry, err := s.buildHostEntry(ctx, n, h, dev.APIPubKey)
		if err != nil {
			return nil, err
		}
		up.HostsPut = append(up.HostsPut, *entry)
	}
	invites, err := s.store.ListInvites(ctx, n.ID)
	if err != nil {
		return nil, err
	}
	now := s.Now()
	for i := range invites {
		inv := &invites[i]
		if inv.LighthouseID != lighthouseID {
			continue
		}
		if inv.UsedAt == nil && inv.RevokedAt == nil && now.Before(inv.ExpiresAt) {
			up.InvitesPut = append(up.InvitesPut, apiv1.InviteRecord{TokenHash: inv.TokenHash, ExpiresAt: inv.ExpiresAt})
		} else {
			up.InvitesDelete = append(up.InvitesDelete, inv.TokenHash)
		}
	}
	return up, nil
}

// publishNetwork sends a revisioned delta to every lighthouse in the network.
// It is used after any state or lifecycle change. A network revision bump
// changes every host entry's revision and envelope, so the delta legitimately
// carries every current host entry; a full snapshot is only sent when a tunnel
// connects. The delta also puts current invites and deletes terminal ones for
// the target lighthouse.
func (s *Service) publishNetwork(ctx context.Context, networkID string) error {
	n, err := s.store.GetNetwork(ctx, networkID)
	if err != nil {
		return err
	}
	lhs, err := s.store.ListLighthouses(ctx, networkID)
	if err != nil {
		return err
	}
	var errs []string
	for _, lh := range lhs {
		up, err := s.buildCacheUpdate(ctx, n, lh.ID, apiv1.CacheModeDelta)
		if err != nil {
			errs = append(errs, lh.ID+": "+err.Error())
			continue
		}
		if err := s.tunnels.Publish(ctx, lh, up); err != nil {
			errs = append(errs, lh.ID+": "+err.Error())
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("publish state: %s", strings.Join(errs, "; "))
	}
	return nil
}

// publishInvite publishes one invite hash to its designated lighthouse.
func (s *Service) publishInvite(ctx context.Context, inv Invite) error {
	n, err := s.store.GetNetwork(ctx, inv.NetworkID)
	if err != nil {
		return err
	}
	if inv.LighthouseID == "" {
		return fmt.Errorf("invite has no designated lighthouse")
	}
	lh, err := s.store.GetLighthouse(ctx, inv.LighthouseID)
	if err != nil {
		return err
	}
	up := &apiv1.CacheUpdate{Revision: n.Revision, Mode: apiv1.CacheModeDelta,
		InvitesPut: []apiv1.InviteRecord{{TokenHash: inv.TokenHash, ExpiresAt: inv.ExpiresAt}}}
	return s.tunnels.Publish(ctx, *lh, up)
}

// publishInviteDeletion removes an invite hash from its designated lighthouse.
func (s *Service) publishInviteDeletion(ctx context.Context, inv Invite) error {
	if inv.LighthouseID == "" {
		return nil
	}
	lh, err := s.store.GetLighthouse(ctx, inv.LighthouseID)
	if err != nil {
		return err
	}
	n, err := s.store.GetNetwork(ctx, inv.NetworkID)
	if err != nil {
		return err
	}
	up := &apiv1.CacheUpdate{Revision: n.Revision, Mode: apiv1.CacheModeDelta,
		InvitesDelete: []string{inv.TokenHash}}
	return s.tunnels.Publish(ctx, *lh, up)
}

// publishInviteDeletions removes several invite hashes grouped by their
// designated lighthouse in one update per lighthouse.
func (s *Service) publishInviteDeletions(ctx context.Context, invites []Invite) error {
	byLighthouse := map[string][]string{}
	networks := map[string]string{}
	for _, inv := range invites {
		if inv.LighthouseID == "" {
			continue
		}
		byLighthouse[inv.LighthouseID] = append(byLighthouse[inv.LighthouseID], inv.TokenHash)
		networks[inv.LighthouseID] = inv.NetworkID
	}
	var errs []string
	for lighthouseID, hashes := range byLighthouse {
		lh, err := s.store.GetLighthouse(ctx, lighthouseID)
		if err != nil {
			errs = append(errs, lighthouseID+": "+err.Error())
			continue
		}
		n, err := s.store.GetNetwork(ctx, networks[lighthouseID])
		if err != nil {
			errs = append(errs, lighthouseID+": "+err.Error())
			continue
		}
		up := &apiv1.CacheUpdate{Revision: n.Revision, Mode: apiv1.CacheModeDelta, InvitesDelete: hashes}
		if err := s.tunnels.Publish(ctx, *lh, up); err != nil {
			errs = append(errs, lighthouseID+": "+err.Error())
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("publish invite deletions: %s", strings.Join(errs, "; "))
	}
	return nil
}

// publishSnapshot sends the current cache to a live tunnel. It is called by the
// tunnel session immediately after provisioning so a reconnect converges.
func (s *Service) publishSnapshot(ctx context.Context, lh LighthouseRecord, mux interface {
	Control([]byte) ([]byte, error)
}) error {
	n, err := s.store.GetNetwork(ctx, lh.NetworkID)
	if err != nil {
		return err
	}
	up, err := s.buildCacheUpdate(ctx, n, lh.ID, apiv1.CacheModeSnapshot)
	if err != nil {
		return err
	}
	return sendCacheUpdate(mux, up)
}

func sendCacheUpdate(mux interface {
	Control([]byte) ([]byte, error)
}, up *apiv1.CacheUpdate) error {
	payload, err := json.Marshal(apiv1.TunnelControl{Type: apiv1.TunnelControlUpdate, Update: up})
	if err != nil {
		return err
	}
	resp, err := mux.Control(payload)
	if err != nil {
		return err
	}
	var pr apiv1.ProvisionResult
	if len(resp) > 0 {
		if err := apiv1.DecodeStrictBytes(resp, &pr); err != nil {
			return err
		}
		if !pr.OK {
			return fmt.Errorf("lighthouse rejected update: %s", pr.Message)
		}
	}
	return nil
}
