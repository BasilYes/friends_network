package provider

import (
	"context"
	"fmt"
	"net/netip"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/pki"
)

// RotateCA creates a successor CA and starts a trust-bundle rollover.
func (s *Service) RotateCA(ctx context.Context, networkName string) (*CARecord, error) {
	n, err := s.store.GetNetworkByName(ctx, networkName)
	if err != nil {
		return nil, err
	}
	old, err := s.store.GetActiveCA(ctx, n.ID)
	if err != nil {
		return nil, err
	}
	v6, v4, err := NetworkPrefixes(n)
	if err != nil {
		return nil, err
	}
	now := s.Now()
	ca, err := pki.NewCA(n.Name+"-ca-"+now.UTC().Format("20060102"), []netip.Prefix{v6, v4}, now.Add(-time.Minute), now.AddDate(0, 0, s.cfg.CAExpiryDays), s.master)
	if err != nil {
		return nil, err
	}
	rec := CARecord{
		ID: newID("ca"), NetworkID: n.ID, Name: n.Name + "-ca", CertPEM: ca.CertPEM,
		KeyEnc: ca.KeyEnc, Fingerprint: ca.Fingerprint, NotBefore: ca.NotBefore,
		NotAfter: ca.NotAfter, PredecessorID: old.ID, Status: CAStatusActive, CreatedAt: now,
	}
	if err := s.store.SetCAStatus(ctx, old.ID, CAStatusPredecessor); err != nil {
		return nil, err
	}
	if err := s.store.CreateCA(ctx, rec); err != nil {
		// Best-effort restore.
		_ = s.store.SetCAStatus(ctx, old.ID, CAStatusActive)
		return nil, err
	}
	if _, err := s.store.BumpRevision(ctx, n.ID); err != nil {
		return nil, err
	}
	_ = s.publishNetwork(ctx, n.ID)
	_ = s.store.Audit(ctx, "admin", "ca.rotate", n.ID, map[string]any{"old": old.Fingerprint, "new": rec.Fingerprint})
	return &rec, nil
}

// RetireCA retires the predecessor CA when no live certificate depends on it.
func (s *Service) RetireCA(ctx context.Context, networkName string) error {
	n, err := s.store.GetNetworkByName(ctx, networkName)
	if err != nil {
		return err
	}
	cas, err := s.store.ListCAs(ctx, n.ID)
	if err != nil {
		return err
	}
	var predecessor *CARecord
	for i := range cas {
		if cas[i].Status == CAStatusPredecessor {
			predecessor = &cas[i]
		}
	}
	if predecessor == nil {
		return fmt.Errorf("network %q has no predecessor CA to retire", networkName)
	}
	deps, err := s.store.CountHostsByCA(ctx, predecessor.ID)
	if err != nil {
		return err
	}
	if deps > 0 {
		hosts, _ := s.store.ListHosts(ctx, n.ID)
		var names []string
		for _, h := range hosts {
			if h.CAID == predecessor.ID && h.RevokedAt == nil {
				names = append(names, h.Name)
			}
		}
		return fmt.Errorf("cannot retire CA: %d live host certificate(s) still depend on it: %v", deps, names)
	}
	if err := s.store.SetCAStatus(ctx, predecessor.ID, CAStatusRetired); err != nil {
		return err
	}
	if _, err := s.store.BumpRevision(ctx, n.ID); err != nil {
		return err
	}
	_ = s.publishNetwork(ctx, n.ID)
	_ = s.store.Audit(ctx, "admin", "ca.retire", n.ID, map[string]any{"fingerprint": predecessor.Fingerprint})
	return nil
}

// RevokeHost revokes a host's certificate and adds it to the blocklist.
func (s *Service) RevokeHost(ctx context.Context, hostID string) error {
	h, err := s.store.GetHost(ctx, hostID)
	if err != nil {
		return err
	}
	if h.RevokedAt != nil {
		return fmt.Errorf("host %s is already revoked", h.Name)
	}
	if err := s.store.RevokeHost(ctx, hostID); err != nil {
		return err
	}
	if _, err := s.store.BumpRevision(ctx, h.NetworkID); err != nil {
		return err
	}
	_ = s.publishNetwork(ctx, h.NetworkID)
	_ = s.store.Audit(ctx, "admin", "host.revoke", hostID, map[string]any{"name": h.Name, "fingerprint": h.CertFingerprint})
	return nil
}

// SetHostGroups changes a host's groups and reissues its certificate.
func (s *Service) SetHostGroups(ctx context.Context, hostID string, groups []string) (*Host, error) {
	h, err := s.store.GetHost(ctx, hostID)
	if err != nil {
		return nil, err
	}
	n, err := s.store.GetNetwork(ctx, h.NetworkID)
	if err != nil {
		return nil, err
	}
	valid, unknown := GroupsValid(groups, n.Groups)
	if len(unknown) > 0 {
		return nil, fmt.Errorf("unknown groups: %v", unknown)
	}
	caRec, err := s.store.GetActiveCA(ctx, n.ID)
	if err != nil {
		return nil, err
	}
	ca, err := pki.UnlockCA(caRec.CertPEM, caRec.KeyEnc, s.master)
	if err != nil {
		return nil, err
	}
	nebPub, err := pki.ParseNebulaPublicPEM([]byte(h.NebulaPubKey))
	if err != nil {
		return nil, err
	}
	var addrs []netip.Prefix
	for _, a := range h.Addresses {
		p, err := netip.ParsePrefix(a)
		if err != nil {
			return nil, err
		}
		addrs = append(addrs, p)
	}
	now := s.Now()
	hc, err := ca.Sign(h.Name, addrs, valid, nebPub, now.Add(-time.Minute), now.Add(s.CertLifetime()))
	if err != nil {
		return nil, err
	}
	if err := s.store.UpdateHostCert(ctx, h.ID, hc.CertPEM, hc.Fingerprint, caRec.ID, valid, h.Addresses, hc.NotBefore, hc.NotAfter); err != nil {
		return nil, err
	}
	if _, err := s.store.BumpRevision(ctx, n.ID); err != nil {
		return nil, err
	}
	_ = s.publishNetwork(ctx, n.ID)
	_ = s.store.Audit(ctx, "admin", "host.groups", hostID, map[string]any{"groups": valid})
	h, err = s.store.GetHost(ctx, hostID)
	if err != nil {
		return nil, err
	}
	return h, nil
}

// HostStatuses returns hosts with status and expiry visibility.
func (s *Service) HostStatuses(ctx context.Context, networkName string) ([]apiv1.HostStatus, error) {
	var networkID string
	if networkName != "" {
		n, err := s.store.GetNetworkByName(ctx, networkName)
		if err != nil {
			return nil, err
		}
		networkID = n.ID
	}
	hosts, err := s.store.ListHosts(ctx, networkID)
	if err != nil {
		return nil, err
	}
	now := s.Now()
	out := make([]apiv1.HostStatus, 0, len(hosts))
	for _, h := range hosts {
		st := apiv1.HostStatus{
			HostID: h.ID, DeviceID: h.DeviceID, Name: h.Name, NetworkID: h.NetworkID,
			Groups: h.Groups, OverlayIPs: h.Addresses, CertFingerprint: h.CertFingerprint,
			CertNotAfter: h.CertNotAfter, RevokedAt: h.RevokedAt, LastSeen: h.LastSeen,
			AppliedRevision: h.AppliedRevision, TransferEndpoint: h.TransferEndpoint,
			Stale: now.Sub(h.LastSeen) > s.cfg.StaleAfter(),
		}
		out = append(out, st)
	}
	return out, nil
}

// UpdateConfigCertificateLifetime is used by tests and operators.
func (s *Service) UpdateConfigCertificateLifetime(days, warnDays int) {
	if days > 0 {
		s.cfg.CertLifetimeDays = days
	}
	if warnDays > 0 {
		s.cfg.ExpiryWarnDays = warnDays
	}
}
