package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/slackhq/nebula/localapi"

	"github.com/basilyes/friends_network/internal/agentconfig"
	"github.com/basilyes/friends_network/internal/apiv1"
)

// SyncResult reports reconciliation for one membership.
type SyncResult struct {
	Key         string
	Provider    string
	Network     string
	Revision    int64
	Applied     bool
	Unreachable bool
	Error       string
	Endpoint    string
}

// Sync reconciles every membership (or one when key is non-empty) from the
// lighthouse cache. It never contacts the provider. The config is reloaded at
// pass start and daemon observations are merged under the config lock.
func (a *Agent) Sync(ctx context.Context, key string) []SyncResult {
	if err := a.reloadConfig(); err != nil {
		return []SyncResult{{Key: "config", Error: err.Error()}}
	}
	var out []SyncResult
	observations := make([]membershipObservation, 0, len(a.Cfg.Memberships))
	providers := map[string]providerObservation{}
	for i := range a.Cfg.Memberships {
		m := &a.Cfg.Memberships[i]
		if key != "" && m.Key != key {
			continue
		}
		obs := membershipObservation{}
		res := a.syncOne(ctx, m, &obs, providers)
		obs.membership = *m
		observations = append(observations, obs)
		out = append(out, res)
	}
	if err := a.mergeSyncObservations(observations, providers); err != nil {
		out = append(out, SyncResult{Key: "config", Error: err.Error()})
	}
	return out
}

func (a *Agent) mergeSyncObservations(observations []membershipObservation, providers map[string]providerObservation) error {
	err := a.updateConfig(func(cfg *agentconfig.Config) error {
		for _, obs := range observations {
			mergeMembershipObservation(cfg, obs)
		}
		for _, obs := range providers {
			mergeProviderObservation(cfg, obs)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("merge config: %w", err)
	}
	return nil
}

func (a *Agent) syncOne(ctx context.Context, m *agentconfig.Membership, obs *membershipObservation, providers map[string]providerObservation) SyncResult {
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
	nebulaPriv, err := a.Keys.MembershipPrivateKeyBytes(m.Key)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	client := &LighthouseClient{
		ProviderID: p.ID, NetworkID: p.NetworkID, ControlPlanePublicKey: p.ControlPlanePublicKey,
		Endpoints: p.TransferEndpoints, DeviceKey: deviceKey, NebulaPrivateKey: nebulaPriv,
		Timeout: 30 * time.Second,
	}
	_, state, err := client.FetchState(ctx)
	if err != nil {
		var apiErr *apiv1.ErrorResponse
		if errors.As(err, &apiErr) {
			res.Error = err.Error()
		} else {
			res.Unreachable = true
			res.Error = err.Error()
		}
		return res
	}
	res.Endpoint = client.UsedEndpoint
	m.TransferEndpoint = client.UsedEndpoint
	obs.transferEndpoint = true
	if state.Revision > m.Revision {
		if err := a.Apply(ctx, *p, m, state); err != nil {
			res.Error = err.Error()
			return res
		}
		res.Applied = true
		res.Revision = state.Revision
	}
	// Persist any endpoint list changes from state.
	if len(state.TransferEndpoints) > 0 {
		endpoints := append([]apiv1.TransferEndpoint(nil), state.TransferEndpoints...)
		p.TransferEndpoints = endpoints
		a.Cfg.UpsertProvider(*p)
		providers[agentconfig.MembershipKey(p.ID, p.NetworkID)] = providerObservation{
			providerID: p.ID, networkID: p.NetworkID, endpoints: append([]apiv1.TransferEndpoint(nil), endpoints...),
		}
	}
	// Health stays local: record the instance state and last handshake for
	// `fn status`; nothing is sent to the provider.
	m.InstanceState = a.instanceState(ctx, m)
	obs.instanceState = true
	if hs := a.observeHandshake(ctx, m); !hs.IsZero() {
		m.LastHandshake = hs.UTC().Format(time.RFC3339)
		obs.lastHandshake = true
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
	ControlPlanePublicKey   string   `json:"control_plane_public_key"`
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
			ControlPlaneFingerprint: p.ControlPlaneFingerprint, ControlPlanePublicKey: p.ControlPlanePublicKey,
			CAFingerprint: p.CAFingerprint}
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
	if err := a.reloadConfig(); err != nil {
		return err
	}
	m, ok := a.Cfg.FindMembership(providerID, networkID)
	if !ok {
		return fmt.Errorf("membership %s/%s not found", providerID, networkID)
	}
	if err := a.disableService(ctx, m); err != nil {
		return fmt.Errorf("membership preserved: %w", err)
	}
	if err := os.RemoveAll(a.MembershipDir(*m)); err != nil {
		return err
	}
	return a.updateConfig(func(cfg *agentconfig.Config) error {
		if !cfg.RemoveMembership(providerID, networkID) {
			return fmt.Errorf("membership not found")
		}
		return nil
	})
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
