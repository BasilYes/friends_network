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

// startMaintenance runs the provider-push renewal check. A renewal is published
// to the lighthouses without any host request.
func (s *Service) startMaintenance(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.runMaintenance(ctx)
			}
		}
	}()
}

// RunMaintenance performs one provider-push renewal pass. It is exported for
// operators and tests.
func (s *Service) RunMaintenance(ctx context.Context) error {
	s.runMaintenance(ctx)
	return nil
}

func (s *Service) runMaintenance(ctx context.Context) {
	nets, err := s.store.ListNetworks(ctx)
	if err != nil {
		return
	}
	for i := range nets {
		n := &nets[i]
		expired, _ := s.store.ClearExpiredInviteKeys(ctx, n.ID, s.Now())
		changed, err := s.renewDueHosts(ctx, n)
		if err != nil {
			continue
		}
		if changed || expired {
			_ = s.publishNetwork(ctx, n.ID)
		}
	}
}

// renewDueHosts reissues every host certificate at or below the renewal
// threshold, including already expired certificates.
func (s *Service) renewDueHosts(ctx context.Context, n *Network) (bool, error) {
	hosts, err := s.store.ListHosts(ctx, n.ID)
	if err != nil {
		return false, err
	}
	changed := false
	for i := range hosts {
		h := &hosts[i]
		if h.RevokedAt != nil {
			continue
		}
		ok, err := s.renewHostCert(ctx, n, h)
		if err != nil {
			return changed, err
		}
		changed = changed || ok
	}
	return changed, nil
}

func (s *Service) renewHostCert(ctx context.Context, n *Network, h *Host) (bool, error) {
	if !certNeedsRenewal(h.CertNotBefore, h.CertNotAfter, s.Now()) {
		return false, nil
	}
	caRec, err := s.store.GetActiveCA(ctx, n.ID)
	if err != nil {
		return false, err
	}
	ca, err := pki.UnlockCA(caRec.CertPEM, caRec.KeyEnc, s.master)
	if err != nil {
		return false, err
	}
	nebPub, err := pki.ParseNebulaPublicPEM([]byte(h.NebulaPubKey))
	if err != nil {
		return false, err
	}
	var addrs []netip.Prefix
	for _, a := range h.Addresses {
		p, err := netip.ParsePrefix(a)
		if err != nil {
			return false, err
		}
		addrs = append(addrs, p)
	}
	now := s.Now()
	hc, err := ca.Sign(h.Name, addrs, h.Groups, nebPub, now.Add(-time.Minute), now.Add(s.CertLifetime()))
	if err != nil {
		return false, err
	}
	if err := s.store.UpdateHostCert(ctx, h.ID, hc.CertPEM, hc.Fingerprint, caRec.ID, h.Groups, h.Addresses, hc.NotBefore, hc.NotAfter); err != nil {
		return false, err
	}
	if _, err := s.store.BumpRevision(ctx, n.ID); err != nil {
		return false, err
	}
	_ = s.store.Audit(ctx, "provider", "host.renew", h.ID, map[string]any{"network": n.Name, "not_after": hc.NotAfter})
	return true, nil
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
