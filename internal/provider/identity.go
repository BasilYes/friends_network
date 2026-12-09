package provider

import (
	"context"
	"fmt"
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
	if err := s.store.UpdateProviderControlPlane(ctx, s.provider.ID, cp.CertPEM, cp.KeyEnc, cp.Fingerprint); err != nil {
		return "", err
	}
	if err := s.store.RevokeUnusedInvites(ctx, s.provider.ID); err != nil {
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

var _ = fmt.Sprintf
