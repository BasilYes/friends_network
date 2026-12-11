package provider

import (
	"context"
	"time"

	"github.com/basilyes/friends_network/internal/pki"
)

// RotateControlPlane generates a new control-plane key and certificate. Existing
// invites are invalidated; the new fingerprint must be distributed through a
// trusted channel. Lighthouse associations pinned to the old identity must be
// re-claimed.
func (s *Service) RotateControlPlane(ctx context.Context) (string, error) {
	now := s.Now()
	cp, err := pki.NewControlPlane(s.provider.Name, s.master, now.Add(-time.Minute), now.AddDate(5, 0, 0))
	if err != nil {
		return "", err
	}
	// Collect the invites that are about to be invalidated so their published
	// hashes can be removed from the designated lighthouses. The deletion is
	// best-effort and is published over the still-valid old identity tunnels.
	networks, err := s.store.ListNetworks(ctx)
	if err != nil {
		return "", err
	}
	var invalidated []Invite
	for i := range networks {
		invites, err := s.store.ListUsableInvites(ctx, networks[i].ID, "")
		if err != nil {
			return "", err
		}
		invalidated = append(invalidated, invites...)
	}
	// Revoke first so a failed identity update cannot leave usable invites that
	// carry the old signing key. Revocation also clears the per-invite keys.
	if err := s.store.RevokeUnusedInvites(ctx, s.provider.ID); err != nil {
		return "", err
	}
	// Publish the hash deletions best-effort over the still-valid old tunnels,
	// bounded so an unreachable lighthouse cannot block the rotation.
	pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	_ = s.publishInviteDeletions(pctx, invalidated)
	cancel()
	if err := s.store.UpdateProviderControlPlane(ctx, s.provider.ID, cp.CertPEM, cp.KeyEnc, cp.Fingerprint); err != nil {
		return "", err
	}
	s.provider.ControlPlaneCertPEM = cp.CertPEM
	s.provider.ControlPlaneKeyEnc = cp.KeyEnc
	s.provider.ControlPlaneFingerprint = cp.Fingerprint
	s.cp = cp
	_ = s.store.Audit(ctx, "admin", "identity.rotate", s.provider.ID, map[string]any{"fingerprint": cp.Fingerprint})
	return cp.Fingerprint, nil
}

// Identity returns the current provider pin.
func (s *Service) Identity() (string, time.Time) {
	return s.cp.Fingerprint, s.provider.CreatedAt
}
