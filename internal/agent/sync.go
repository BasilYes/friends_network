package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/slackhq/nebula/localapi"

	"github.com/basilyes/friends_network/internal/agentconfig"
	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/version"
)

// SyncResult reports reconciliation for one membership.
type SyncResult struct {
	Key         string
	Provider    string
	Network     string
	Revision    int64
	Applied     bool
	Renewed     bool
	Unreachable bool
	Error       string
	Endpoint    string
}

// Sync reconciles every membership (or one when key is non-empty).
func (a *Agent) Sync(ctx context.Context, key string) []SyncResult {
	var out []SyncResult
	for i := range a.Cfg.Memberships {
		m := &a.Cfg.Memberships[i]
		if key != "" && m.Key != key {
			continue
		}
		res := a.syncOne(ctx, m)
		out = append(out, res)
	}
	_ = a.Save()
	return out
}

func (a *Agent) syncOne(ctx context.Context, m *agentconfig.Membership) SyncResult {
	res := SyncResult{Key: m.Key, Network: m.NetworkName, Revision: m.Revision}
	p, ok := a.Cfg.FindProvider(m.ProviderID, m.NetworkID)
	if !ok {
		res.Error = "provider configuration missing"
		return res
	}
	res.Provider = p.Name
	deviceKey, err := a.Keys.DeviceKey()
	if err != nil {
		res.Error = err.Error()
		return res
	}
	client := &ProviderClient{ProviderID: p.ID, PIN: p.ControlPlaneFingerprint, Endpoints: p.TransferEndpoints, DeviceKey: deviceKey, Timeout: 30 * time.Second}
	state, err := client.FetchState(ctx, m.NetworkID)
	if err != nil {
		res.Unreachable = true
		res.Error = err.Error()
		return res
	}
	res.Endpoint = client.UsedEndpoint
	m.TransferEndpoint = client.UsedEndpoint
	// Apply a newer revision.
	if state.Revision > m.Revision {
		if err := a.Apply(ctx, *p, m, state); err != nil {
			res.Error = err.Error()
			return res
		}
		res.Applied = true
		res.Revision = state.Revision
	}
	// Renew when at or below half of the certificate lifetime.
	notBefore := state.Membership.NotBefore
	notAfter := state.Membership.NotAfter
	now := a.Now()
	if NeedsRenewal(notBefore, notAfter, now) {
		if renewed, err := client.Renew(ctx, m.NetworkID, now.After(notAfter)); err == nil {
			if err := a.Apply(ctx, *p, m, renewed); err != nil {
				res.Error = err.Error()
				return res
			}
			state = renewed
			res.Renewed = true
			res.Applied = true
			res.Revision = renewed.Revision
		}
	}
	// Persist any endpoint list changes from state.
	if len(state.TransferEndpoints) > 0 {
		p.TransferEndpoints = state.TransferEndpoints
		a.Cfg.UpsertProvider(*p)
	}
	instState := a.instanceState(ctx, m)
	m.InstanceState = instState
	if hs := a.observeHandshake(ctx, m); !hs.IsZero() {
		m.LastHandshake = hs.UTC().Format(time.RFC3339)
	}
	lastHS, _ := time.Parse(time.RFC3339, m.LastHandshake)
	exposure, _ := LoadExposure(agentconfig.ExposurePath(a.Dir))
	rules := ExposureForState(exposure, state)
	_, err = client.ReportHealth(ctx, apiv1.HealthRequest{
		APIVersion: apiv1.Version, NetworkID: m.NetworkID, HostID: state.Membership.HostID,
		Revision: state.Revision, CertFingerprint: state.Membership.CertFingerprint,
		CertNotAfter: state.Membership.NotAfter, InstanceState: instState,
		LastHandshake: lastHS, AgentVersion: version.Version, TransferEndpoint: client.UsedEndpoint,
		EffectiveExposure: EffectiveRules(rules, state.NetworkName),
	})
	if err != nil {
		// Health reporting failing must not roll back a valid configuration.
		res.Error = fmt.Sprintf("health report: %v", err)
	}
	return res
}

// Status is the owner-facing view of every membership.
type Status struct {
	Providers   []ProviderStatus   `json:"providers"`
	Memberships []MembershipStatus `json:"memberships"`
	Warnings    []string           `json:"warnings,omitempty"`
}

// ProviderStatus is one provider trust anchor.
type ProviderStatus struct {
	ID                      string   `json:"id"`
	Name                    string   `json:"name"`
	Network                 string   `json:"network"`
	ControlPlaneFingerprint string   `json:"control_plane_fingerprint"`
	CAFingerprint           string   `json:"ca_fingerprint"`
	Endpoints               []string `json:"transfer_endpoints"`
}

// MembershipStatus is one membership's local state.
type MembershipStatus struct {
	Key           string               `json:"key"`
	Provider      string               `json:"provider"`
	Network       string               `json:"network"`
	HostName      string               `json:"host_name"`
	TUN           string               `json:"tun"`
	Service       string               `json:"service"`
	Addresses     []string             `json:"addresses"`
	Groups        []string             `json:"groups"`
	Revision      int64                `json:"revision"`
	CertExpiry    string               `json:"cert_expiry"`
	Endpoint      string               `json:"transfer_endpoint,omitempty"`
	ExpiryWarning bool                 `json:"expiry_warning"`
	Instance      string               `json:"instance_state"`
	Exposure      []apiv1.ExposureRule `json:"effective_exposure"`
}

// BuildStatus returns owner-facing status.
func (a *Agent) BuildStatus() Status {
	st := Status{}
	if a.Cfg.Guardrails.ShouldWarnIPForward() && a.ipForwardingEnabled() {
		st.Warnings = append(st.Warnings, "IP forwarding is enabled; a device in multiple networks may forward traffic between them")
	}
	for _, p := range a.Cfg.Providers {
		ps := ProviderStatus{ID: p.ID, Name: p.Name, Network: p.NetworkName,
			ControlPlaneFingerprint: p.ControlPlaneFingerprint, CAFingerprint: p.CAFingerprint}
		for _, ep := range p.TransferEndpoints {
			ps.Endpoints = append(ps.Endpoints, ep.Address)
		}
		st.Providers = append(st.Providers, ps)
	}
	exposure, _ := LoadExposure(agentconfig.ExposurePath(a.Dir))
	warnDays := a.Cfg.Guardrails.ExpiryWarnDays
	if warnDays <= 0 {
		warnDays = 14
	}
	for _, m := range a.Cfg.Memberships {
		p, _ := a.Cfg.FindProvider(m.ProviderID, m.NetworkID)
		ms := MembershipStatus{Key: m.Key, Network: m.NetworkName, HostName: m.HostName,
			TUN: m.TUN, Service: m.Service, Addresses: m.OverlayIPs, Groups: m.Groups,
			Revision: m.Revision, CertExpiry: m.NotAfter, Endpoint: m.TransferEndpoint,
			Instance: instanceState(m)}
		if p != nil {
			ms.Provider = p.Name
		}
		if t, err := time.Parse(time.RFC3339, m.NotAfter); err == nil {
			ms.ExpiryWarning = time.Until(t) <= time.Duration(warnDays)*24*time.Hour
			if ms.ExpiryWarning {
				st.Warnings = append(st.Warnings, fmt.Sprintf("%s/%s certificate expires %s", ms.Provider, ms.Network, m.NotAfter))
			}
		}
		if m.State != nil {
			ms.Exposure = EffectiveRules(ExposureForState(exposure, m.State), m.NetworkName)
		}
		st.Memberships = append(st.Memberships, ms)
	}
	return st
}

func instanceState(m agentconfig.Membership) string {
	if m.InstanceState != "" {
		return m.InstanceState
	}
	if m.Revision > 0 {
		return "configured"
	}
	return "pending"
}

// instanceState queries the local service status command.
func (a *Agent) instanceState(ctx context.Context, m *agentconfig.Membership) string {
	cmd := a.Cfg.Guardrails.StatusCommand
	if cmd == "" {
		return "unknown"
	}
	out, err := a.runStatus(ctx, formatCommand(cmd, m.Service))
	s := strings.ToLower(strings.TrimSpace(out))
	switch s {
	case "active", "running":
		return "running"
	case "activating", "reloading":
		return "starting"
	case "inactive", "failed", "deactivating":
		return "stopped"
	}
	if err != nil {
		return "unknown"
	}
	if s == "" {
		return "unknown"
	}
	return s
}

// observeHandshake reports a best-effort timestamp for the last live peer
// observation. The handshake command may print an RFC3339 timestamp; otherwise
// the Nebula control socket is asked for the hostmap.
func (a *Agent) observeHandshake(ctx context.Context, m *agentconfig.Membership) time.Time {
	if a.RunHandshake != nil {
		ok, err := a.RunHandshake(m.Key)
		if err == nil && ok {
			return a.Now()
		}
		return time.Time{}
	}
	if cmd := a.Cfg.Guardrails.HandshakeCommand; cmd != "" {
		out, err := a.runStatus(ctx, formatCommand(cmd, m.Service))
		if err != nil {
			return time.Time{}
		}
		if t, err := time.Parse(time.RFC3339, strings.TrimSpace(out)); err == nil {
			return t
		}
		return time.Time{}
	}
	return a.hostmapHandshake(m)
}

func (a *Agent) hostmapHandshake(m *agentconfig.Membership) time.Time {
	sock := filepath.Join(a.MembershipDir(*m), "control.sock")
	client := &localapi.Client{Path: sock, Timeout: 2 * time.Second}
	res, err := client.Invoke("list-hostmap", nil, nil, "")
	if err != nil || len(res.Result) == 0 {
		return time.Time{}
	}
	var hosts []json.RawMessage
	if err := json.Unmarshal(res.Result, &hosts); err != nil || len(hosts) == 0 {
		return time.Time{}
	}
	return a.Now()
}

// supportsIPForwarding reports whether the kernel has IPv4 or IPv6 forwarding
// enabled.
func supportsIPForwarding() bool {
	for _, path := range []string{
		"/proc/sys/net/ipv4/ip_forward",
		"/proc/sys/net/ipv6/conf/all/forwarding",
	} {
		if b, err := os.ReadFile(path); err == nil && strings.TrimSpace(string(b)) == "1" {
			return true
		}
	}
	return false
}

func (a *Agent) ipForwardingEnabled() bool {
	if a.IPForwarding != nil {
		return a.IPForwarding()
	}
	return supportsIPForwarding()
}

// Leave removes one membership and its state, leaving others untouched.
func (a *Agent) Leave(ctx context.Context, providerID, networkID string) error {
	m, ok := a.Cfg.FindMembership(providerID, networkID)
	if !ok {
		return fmt.Errorf("membership %s/%s not found", providerID, networkID)
	}
	if a.RunCommand != nil && m.Service != "" {
		_ = a.RunCommand("systemctl stop " + m.Service)
	}
	if err := os.RemoveAll(a.MembershipDir(*m)); err != nil {
		return err
	}
	if !a.Cfg.RemoveMembership(providerID, networkID) {
		return fmt.Errorf("membership not found")
	}
	return a.Save()
}

// FindState locates a membership and its last known state by network name,
// network ID, provider/network, or membership key.
func (a *Agent) FindState(ref string) (*agentconfig.Membership, *apiv1.State, error) {
	for i := range a.Cfg.Memberships {
		m := &a.Cfg.Memberships[i]
		p, _ := a.Cfg.FindProvider(m.ProviderID, m.NetworkID)
		match := ref == m.Key || ref == m.NetworkID || ref == m.NetworkName
		if p != nil && (ref == p.Name+"/"+m.NetworkName || ref == p.ID+"/"+m.NetworkName) {
			match = true
		}
		if match {
			if m.State == nil {
				return nil, nil, fmt.Errorf("membership %s has no applied state yet", ref)
			}
			return m, m.State, nil
		}
	}
	return nil, nil, fmt.Errorf("membership %q not found", ref)
}
