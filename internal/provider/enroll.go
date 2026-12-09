package provider

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/netip"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/ids"
	"github.com/basilyes/friends_network/internal/pki"
)

// EnrollmentError carries an HTTP-ish status alongside the API error.
type EnrollmentError struct {
	APIVersion string
	Status     int
	Response   apiv1.ErrorResponse
}

func (e *EnrollmentError) Error() string { return e.Response.Error() }

func enrollErr(status int, code, msg string) *EnrollmentError {
	return &EnrollmentError{Status: status, Response: apiv1.APIError(code, msg)}
}

// Enroll redeems an invite and returns the new membership state.
func (s *Service) Enroll(ctx context.Context, req apiv1.EnrollmentRequest) (*apiv1.State, error) {
	if req.APIVersion != apiv1.Version {
		e := apiv1.Incompatible(req.APIVersion)
		return nil, &EnrollmentError{Status: 400, Response: e}
	}
	if req.Token == "" {
		return nil, enrollErr(400, apiv1.CodeBadRequest, "missing invite token")
	}
	devKey, err := base64.StdEncoding.DecodeString(req.DevicePublicKey)
	if err != nil || len(devKey) != 32 {
		return nil, enrollErr(400, apiv1.CodeBadRequest, "invalid device public key")
	}
	nebPub, err := pki.ParseNebulaPublicPEM([]byte(req.NebulaPublicKey))
	if err != nil {
		return nil, enrollErr(400, apiv1.CodeBadRequest, "invalid Nebula public key: "+err.Error())
	}

	s.enrollMu.Lock()
	defer s.enrollMu.Unlock()

	inv, err := s.store.GetInviteByHash(ctx, hashToken(req.Token))
	if err != nil {
		return nil, enrollErr(404, apiv1.CodeNotFound, "invite not found")
	}
	if inv.UsedAt != nil {
		return nil, enrollErr(409, apiv1.CodeUsed, "invite has already been used")
	}
	if inv.RevokedAt != nil {
		return nil, enrollErr(403, apiv1.CodeForbidden, "invite has been revoked")
	}
	if s.Now().After(inv.ExpiresAt) {
		return nil, enrollErr(410, apiv1.CodeExpired, "invite expired at "+inv.ExpiresAt.UTC().Format(time.RFC3339))
	}
	n, err := s.store.GetNetwork(ctx, inv.NetworkID)
	if err != nil {
		return nil, enrollErr(404, apiv1.CodeNotFound, "network not found")
	}
	if req.NetworkID != "" && req.NetworkID != n.ID {
		return nil, enrollErr(400, apiv1.CodeBadRequest, "invite is for a different network")
	}
	caRec, err := s.store.GetActiveCA(ctx, n.ID)
	if err != nil {
		return nil, enrollErr(500, apiv1.CodeInternal, "network has no active CA")
	}
	ca, err := pki.UnlockCA(caRec.CertPEM, caRec.KeyEnc, s.master)
	if err != nil {
		return nil, enrollErr(500, apiv1.CodeInternal, "unlock CA: "+err.Error())
	}
	if s.Now().After(caRec.NotAfter) {
		return nil, enrollErr(500, apiv1.CodeExpired, "network CA has expired")
	}

	name := inv.ProposedName
	if name == "" {
		name = req.ProposedName
	}
	if name == "" {
		name = req.Device.Name
	}
	if name == "" {
		name = "device"
	}
	name = s.uniqueHostName(ctx, n.ID, SanitizeName(name))

	groups := append([]string{}, inv.ProposedGroups...)
	if len(groups) == 0 {
		groups = append(groups, req.ProposedGroups...)
	}
	groups, _ = GroupsValid(groups, n.Groups)

	dual := !s.ipv4Conflicts(ctx, n, req)
	addrs, err := s.AllocateAddresses(ctx, n, dual)
	if err != nil {
		return nil, enrollErr(500, apiv1.CodeInternal, "allocate addresses: "+err.Error())
	}
	now := s.Now()
	hc, err := ca.Sign(name, addrs, groups, nebPub, now.Add(-time.Minute), now.Add(s.CertLifetime()))
	if err != nil {
		return nil, enrollErr(500, apiv1.CodeInternal, "sign certificate: "+err.Error())
	}

	device, err := s.store.UpsertDevice(ctx, Device{
		ID: newID("dev"), ProviderID: s.provider.ID, APIPubKey: req.DevicePublicKey,
		Name: req.Device.Name, OS: req.Device.OS, Arch: req.Device.Arch, AgentVersion: req.Device.AgentVersion,
		CreatedAt: now, LastSeen: now,
	})
	if err != nil {
		return nil, enrollErr(500, apiv1.CodeInternal, "save device: "+err.Error())
	}
	if existing, err := s.store.GetHostByDevice(ctx, n.ID, device.ID); err == nil {
		// A second invite for the same device/network reissues the membership.
		if err := s.store.UpdateHostCert(ctx, existing.ID, hc.CertPEM, hc.Fingerprint, caRec.ID, groups, addrStrings(addrs), hc.NotBefore, hc.NotAfter); err != nil {
			return nil, enrollErr(500, apiv1.CodeInternal, "update host: "+err.Error())
		}
		if ok, err := s.store.MarkInviteUsed(ctx, inv.ID, existing.ID); err != nil || !ok {
			return nil, enrollErr(409, apiv1.CodeConflict, "invite could not be consumed")
		}
		host, _ := s.store.GetHost(ctx, existing.ID)
		state, err := s.BuildState(ctx, n, host)
		if err != nil {
			return nil, err
		}
		return state, nil
	}
	host := Host{
		ID: newID("host"), NetworkID: n.ID, DeviceID: device.ID, Name: name,
		NebulaPubKey: req.NebulaPublicKey, CertPEM: hc.CertPEM, CertFingerprint: hc.Fingerprint,
		Groups: groups, Addresses: addrStrings(addrs), CAID: caRec.ID,
		CertNotBefore: hc.NotBefore, CertNotAfter: hc.NotAfter, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.store.CreateHost(ctx, host); err != nil {
		return nil, enrollErr(500, apiv1.CodeInternal, "save host: "+err.Error())
	}
	ok, err := s.store.MarkInviteUsed(ctx, inv.ID, host.ID)
	if err != nil || !ok {
		return nil, enrollErr(409, apiv1.CodeConflict, "invite could not be consumed")
	}
	_, _ = s.store.BumpRevision(ctx, n.ID)
	n, _ = s.store.GetNetwork(ctx, n.ID)
	loaded, err := s.store.GetHost(ctx, host.ID)
	if err != nil {
		return nil, enrollErr(500, apiv1.CodeInternal, "load host: "+err.Error())
	}
	state, err := s.BuildState(ctx, n, loaded)
	if err != nil {
		return nil, enrollErr(500, apiv1.CodeInternal, err.Error())
	}
	_ = s.store.Audit(ctx, "device:"+name, "host.enroll", loaded.ID, map[string]any{
		"network": n.Name, "invite": inv.ID, "addresses": loaded.Addresses, "groups": loaded.Groups, "result": "ok",
	})
	return state, nil
}

func hashToken(t string) string { return ids.HashToken(t) }

func (s *Service) uniqueHostName(ctx context.Context, networkID, base string) string {
	name := base
	for i := 2; i < 1000; i++ {
		if _, err := s.store.GetHostByName(ctx, networkID, name); err != nil {
			return name
		}
		name = fmt.Sprintf("%s-%d", base, i)
	}
	return fmt.Sprintf("%s-%d", base, time.Now().UnixNano())
}

func (s *Service) ipv4Conflicts(ctx context.Context, n *Network, req apiv1.EnrollmentRequest) bool {
	_, v4, err := NetworkPrefixes(n)
	if err != nil {
		return true
	}
	existing := append([]string{}, req.ExistingPrefixes...)
	existing = append(existing, req.ConflictingRoutes...)
	for _, h := range mustHosts(s.store.ListHosts(ctx, "")) {
		if h.NetworkID != n.ID {
			existing = append(existing, h.Addresses...)
		}
	}
	for _, v := range existing {
		p, err := netip.ParsePrefix(v)
		if err != nil {
			continue
		}
		if p.Addr().Is4() && (p.Overlaps(v4) || v4.Overlaps(p)) {
			return true
		}
	}
	return false
}

func mustHosts(h []Host, err error) []Host {
	if err != nil {
		return nil
	}
	return h
}

func addrStrings(addrs []netip.Prefix) []string {
	out := make([]string, 0, len(addrs))
	for _, a := range addrs {
		out = append(out, a.String())
	}
	return out
}

// BuildState assembles the typed state document for a host.
func (s *Service) BuildState(ctx context.Context, n *Network, host *Host) (*apiv1.State, error) {
	bundle, err := s.store.GetTrustBundle(ctx, n.ID)
	if err != nil {
		return nil, err
	}
	blocklist, err := s.store.ListBlocklist(ctx, n.ID)
	if err != nil {
		return nil, err
	}
	endpoints, err := s.store.TransferEndpoints(ctx, n.ID)
	if err != nil {
		return nil, err
	}
	lhs, err := s.store.ListLighthouses(ctx, n.ID)
	if err != nil {
		return nil, err
	}
	var light []apiv1.Lighthouse
	for _, l := range lhs {
		light = append(light, apiv1.Lighthouse{ID: l.ID, OverlayIPs: l.OverlayIPs(), Underlay: l.UnderlayAddress,
			Groups: l.Groups, TransferPort: l.TransferPort})
	}
	return &apiv1.State{
		APIVersion: apiv1.Version,
		ProviderID: s.provider.ID, ProviderName: s.provider.Name,
		NetworkID: n.ID, NetworkName: n.Name,
		ControlPlaneFingerprint: s.provider.ControlPlaneFingerprint,
		AllowedCIDRs:            []string{n.PrefixV6, n.PrefixV4},
		GroupsCatalog:           n.Groups,
		Membership: apiv1.Membership{
			HostID: host.ID, DeviceID: host.DeviceID, HostName: host.Name,
			OverlayIPs: host.Addresses, Groups: host.Groups, CertPEM: host.CertPEM,
			CABundlePEM: bundle, Blocklist: blocklist, CertFingerprint: host.CertFingerprint,
			NotAfter: host.CertNotAfter, NotBefore: host.CertNotBefore,
		},
		Lighthouses: light, TransferEndpoints: endpoints, Hosts: s.knownHosts(ctx, n.ID), Revision: n.Revision,
	}, nil
}

func (s *Service) knownHosts(ctx context.Context, networkID string) []string {
	hosts, err := s.store.ListHosts(ctx, networkID)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(hosts))
	for _, h := range hosts {
		if h.RevokedAt == nil {
			out = append(out, h.Name)
		}
	}
	return out
}

// StateForDevice returns the current state for an authenticated device.
func (s *Service) StateForDevice(ctx context.Context, device *Device, networkID string) (*apiv1.State, error) {
	n, err := s.store.GetNetwork(ctx, networkID)
	if err != nil {
		return nil, err
	}
	host, err := s.store.GetHostByDevice(ctx, networkID, device.ID)
	if err != nil {
		return nil, fmt.Errorf("device has no membership in network %q", n.Name)
	}
	if host.RevokedAt != nil {
		return nil, fmt.Errorf("membership has been revoked")
	}
	return s.BuildState(ctx, n, host)
}

// Renew reissues the caller's host certificate with the same identity.
func (s *Service) Renew(ctx context.Context, device *Device, networkID string) (*apiv1.State, error) {
	n, err := s.store.GetNetwork(ctx, networkID)
	if err != nil {
		return nil, err
	}
	host, err := s.store.GetHostByDevice(ctx, networkID, device.ID)
	if err != nil {
		return nil, err
	}
	if host.RevokedAt != nil {
		return nil, fmt.Errorf("membership has been revoked")
	}
	caRec, err := s.store.GetActiveCA(ctx, n.ID)
	if err != nil {
		return nil, err
	}
	ca, err := pki.UnlockCA(caRec.CertPEM, caRec.KeyEnc, s.master)
	if err != nil {
		return nil, err
	}
	nebPub, err := pki.ParseNebulaPublicPEM([]byte(host.NebulaPubKey))
	if err != nil {
		return nil, err
	}
	var addrs []netip.Prefix
	for _, a := range host.Addresses {
		p, err := netip.ParsePrefix(a)
		if err != nil {
			return nil, err
		}
		addrs = append(addrs, p)
	}
	now := s.Now()
	hc, err := ca.Sign(host.Name, addrs, host.Groups, nebPub, now.Add(-time.Minute), now.Add(s.CertLifetime()))
	if err != nil {
		return nil, err
	}
	if err := s.store.UpdateHostCert(ctx, host.ID, hc.CertPEM, hc.Fingerprint, caRec.ID, host.Groups, host.Addresses, hc.NotBefore, hc.NotAfter); err != nil {
		return nil, err
	}
	rev, _ := s.store.BumpRevision(ctx, n.ID)
	n.Revision = rev
	host, _ = s.store.GetHost(ctx, host.ID)
	_ = s.store.Audit(ctx, "device:"+host.Name, "host.renew", host.ID, map[string]any{"network": n.Name, "not_after": hc.NotAfter})
	return s.BuildState(ctx, n, host)
}
