package provider

import (
	"context"
	"fmt"
	"net/netip"
	"time"

	"github.com/basilyes/friends_network/internal/pki"
)

// certNeedsRenewal reports whether a certificate is at or below half its
// lifetime.
func certNeedsRenewal(notBefore, notAfter, now time.Time) bool {
	if notAfter.IsZero() || !notAfter.After(notBefore) {
		return false
	}
	return notAfter.Sub(now) <= notAfter.Sub(notBefore)/2
}

// ensureLighthouseCert renews a lighthouse certificate in place when it is at
// or below the renewal threshold. It never requires a new claim code.
func (s *Service) ensureLighthouseCert(ctx context.Context, lh *LighthouseRecord) error {
	cert, err := pki.ParseCertificate([]byte(lh.CertPEM))
	if err != nil {
		return err
	}
	if !certNeedsRenewal(cert.NotBefore(), cert.NotAfter(), s.Now()) {
		return nil
	}
	caRec, err := s.store.GetActiveCA(ctx, lh.NetworkID)
	if err != nil {
		return err
	}
	ca, err := pki.UnlockCA(caRec.CertPEM, caRec.KeyEnc, s.master)
	if err != nil {
		return err
	}
	nebPub, err := pki.ParseNebulaPublicPEM([]byte(lh.NebulaPubKey))
	if err != nil {
		return err
	}
	addrs := cert.Networks()
	now := s.Now()
	hc, err := ca.Sign(cert.Name(), addrs, lh.Groups, nebPub, now.Add(-time.Minute), now.Add(s.CertLifetime()))
	if err != nil {
		return err
	}
	if err := s.store.UpdateLighthouseCert(ctx, lh.ID, hc.CertPEM, prefixStrings(addrs), lh.Groups); err != nil {
		return err
	}
	lh.CertPEM = hc.CertPEM
	lh.NebulaIPs = prefixStrings(addrs)
	lh.NebulaIP = firstIP(lh.NebulaIPs)
	lh.Status = "ready"
	if _, err := s.store.BumpRevision(ctx, lh.NetworkID); err != nil {
		return err
	}
	_ = s.store.Audit(ctx, "provider", "lighthouse.renew", lh.ID, map[string]any{"not_after": hc.NotAfter})
	return nil
}

func prefixStrings(in []netip.Prefix) []string {
	out := make([]string, 0, len(in))
	for _, p := range in {
		out = append(out, p.String())
	}
	return out
}

// RenewLighthouseCertificate renews a lighthouse certificate in place. It is
// exposed for operators and tests; the normal reconnect path also calls it.
func (s *Service) RenewLighthouseCertificate(ctx context.Context, id string) (*LighthouseRecord, error) {
	lh, err := s.store.GetLighthouse(ctx, id)
	if err != nil {
		return nil, err
	}
	old, err := pki.ParseCertificate([]byte(lh.CertPEM))
	if err != nil {
		return nil, err
	}
	oldFP, _ := old.Fingerprint()
	if err := s.ensureLighthouseCert(ctx, lh); err != nil {
		return nil, err
	}
	fresh, err := s.store.GetLighthouse(ctx, id)
	if err != nil {
		return nil, err
	}
	newCert, err := pki.ParseCertificate([]byte(fresh.CertPEM))
	if err != nil {
		return nil, err
	}
	newFP, _ := newCert.Fingerprint()
	if newFP == oldFP {
		return nil, fmt.Errorf("certificate was not due for renewal")
	}
	return fresh, nil
}
