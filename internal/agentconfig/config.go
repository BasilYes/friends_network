// Package agentconfig defines the agent-local configuration and the
// device-owned exposure policy. The local file is the source of truth for
// providers, memberships, transfer endpoints and guardrails.
package agentconfig

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"github.com/basilyes/friends_network/internal/apiv1"
)

// Config is the agent-local configuration stored at <dir>/config.json.
type Config struct {
	Providers   []Provider   `json:"providers"`
	Memberships []Membership `json:"memberships"`
	Guardrails  Guardrails   `json:"guardrails"`
}

// Provider records a provider trust anchor as seen by this device.
type Provider struct {
	ID                      string                   `json:"id"`
	Name                    string                   `json:"name"`
	NetworkID               string                   `json:"network_id"`
	NetworkName             string                   `json:"network_name"`
	ControlPlaneFingerprint string                   `json:"control_plane_fingerprint"`
	ControlPlanePublicKey   string                   `json:"control_plane_public_key"`
	CAFingerprint           string                   `json:"ca_fingerprint"`
	TransferEndpoints       []apiv1.TransferEndpoint `json:"transfer_endpoints"`
}

// Membership records one joined network and its local instance resources.
type Membership struct {
	Key         string `json:"key"` // providerID + "-" + networkID
	ProviderID  string `json:"provider_id"`
	NetworkID   string `json:"network_id"`
	NetworkName string `json:"network_name"`
	HostID      string `json:"host_id"`
	HostName    string `json:"host_name"`
	TUN         string `json:"tun"`
	Service     string `json:"service"`
	Revision    int64  `json:"revision"`
	// CertFingerprint and NotAfter are the last applied certificate.
	CertFingerprint string `json:"cert_fingerprint"`
	NotAfter        string `json:"not_after"`
	// LastHandshake is the last time the agent observed a connected peer.
	LastHandshake string `json:"last_handshake,omitempty"`
	// TransferEndpoint is the endpoint that last reached the provider.
	TransferEndpoint string `json:"transfer_endpoint,omitempty"`
	// InstanceState is the last observed service state.
	InstanceState string `json:"instance_state,omitempty"`
	// Groups and OverlayIPs are the last applied network identity.
	Groups     []string `json:"groups"`
	OverlayIPs []string `json:"overlay_ips"`
	// ExposureHints are advisory only; they never change the local policy.
	ExposureHints []apiv1.ExposureHint `json:"exposure_hints,omitempty"`
	// State is the last known good provider state, used when offline.
	State *apiv1.State `json:"state,omitempty"`
}

// Guardrails are device-local safety limits.
type Guardrails struct {
	AllowedPorts     []int  `json:"allowed_ports,omitempty"`
	DeniedPorts      []int  `json:"denied_ports,omitempty"`
	WarnIPForward    *bool  `json:"warn_ip_forwarding,omitempty"`
	ConfigTestPath   string `json:"config_test_path,omitempty"`
	ReloadCommand    string `json:"reload_command,omitempty"`
	RestartCommand   string `json:"restart_command,omitempty"`
	StatusCommand    string `json:"status_command,omitempty"`
	EnableCommand    string `json:"enable_command,omitempty"`
	DisableCommand   string `json:"disable_command,omitempty"`
	HandshakeCommand string `json:"handshake_command,omitempty"`
	ExpiryWarnDays   int    `json:"expiry_warn_days,omitempty"`
}

// ShouldWarnIPForward reports whether the local forwarding warning is enabled.
// It defaults to enabled when the field is omitted.
func (g Guardrails) ShouldWarnIPForward() bool {
	return g.WarnIPForward == nil || *g.WarnIPForward
}

// Exposure is the parsed expose.yaml document.
type Exposure struct {
	Expose []ExposeEntry `yaml:"expose" json:"expose"`
}

// ExposeEntry is one device-owned service exposure.
type ExposeEntry struct {
	Network string   `yaml:"network" json:"network"`
	Service string   `yaml:"service" json:"service"`
	Port    int      `yaml:"port" json:"port"`
	Proto   string   `yaml:"proto" json:"proto"`
	Allow   []string `yaml:"allow" json:"allow"`
}

// DefaultPath returns the default config path under dir.
func DefaultPath(dir string) string { return filepath.Join(dir, "config.json") }

// ExposurePath returns the default expose.yaml path under dir.
func ExposurePath(dir string) string { return filepath.Join(dir, "expose.yaml") }

func lockPath(path string) string { return filepath.Join(filepath.Dir(path), "config.lock") }

// Update reloads the latest configuration, applies mutate while holding an
// exclusive advisory lock on <dir>/config.lock, validates, and saves it
// atomically. A missing config is created with defaults. The returned config
// is the saved document.
func Update(path string, mutate func(*Config) error) (*Config, error) {
	if mutate == nil {
		return nil, fmt.Errorf("config update requires a mutation")
	}
	var c *Config
	if err := withConfigLock(path, func() error {
		var err error
		c, err = loadOrCreate(path)
		if err != nil {
			return err
		}
		if err := mutate(c); err != nil {
			return err
		}
		if err := c.Validate(); err != nil {
			return err
		}
		return c.save(path)
	}); err != nil {
		return nil, err
	}
	return c, nil
}

func withConfigLock(path string, fn func() error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	lock, err := os.OpenFile(lockPath(path), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("open config lock: %w", err)
	}
	defer lock.Close()
	if err := flock(lock, syscall.LOCK_EX); err != nil {
		return fmt.Errorf("lock %s: %w", lockPath(path), err)
	}
	defer func() { _ = flock(lock, syscall.LOCK_UN) }()
	return fn()
}

func flock(f *os.File, how int) error {
	for {
		err := syscall.Flock(int(f.Fd()), how)
		if !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}

// Load reads and validates a config file. Missing files return fs.ErrNotExist.
func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	c.ApplyDefaults()
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

// LoadOrCreate loads the latest config while holding the config lock,
// creating a default one when the file is missing.
func LoadOrCreate(path string) (*Config, error) {
	var c *Config
	err := withConfigLock(path, func() error {
		var err error
		c, err = loadOrCreate(path)
		return err
	})
	if err != nil {
		return nil, err
	}
	return c, nil
}

// loadOrCreate is the unlocked load-or-create used while holding config.lock.
func loadOrCreate(path string) (*Config, error) {
	c, err := Load(path)
	if err == nil {
		return c, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	c = &Config{}
	c.ApplyDefaults()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if err := c.save(path); err != nil {
		return nil, err
	}
	return c, nil
}

// Save writes this in-memory snapshot atomically with private permissions. It
// is an unlocked snapshot writer for tests and fixture setup only; production
// paths must use Update or LoadOrCreate so concurrent changes merge under
// config.lock.
func (c *Config) Save(path string) error { return c.save(path) }

func (c *Config) save(path string) error {
	c.ApplyDefaults()
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, b, 0o600)
}

// ApplyDefaults fills the guardrail defaults.
func (c *Config) ApplyDefaults() {
	if c.Guardrails.ConfigTestPath == "" {
		c.Guardrails.ConfigTestPath = "nebula"
	}
	if c.Guardrails.RestartCommand == "" {
		c.Guardrails.RestartCommand = "systemctl restart %s"
	}
	if c.Guardrails.ReloadCommand == "" {
		c.Guardrails.ReloadCommand = "systemctl reload-or-restart %s"
	}
	if c.Guardrails.StatusCommand == "" {
		c.Guardrails.StatusCommand = "systemctl is-active %s"
	}
	if c.Guardrails.EnableCommand == "" {
		c.Guardrails.EnableCommand = "systemctl enable --now %s"
	}
	if c.Guardrails.DisableCommand == "" {
		c.Guardrails.DisableCommand = "systemctl disable --now %s"
	}
	if c.Guardrails.ExpiryWarnDays <= 0 {
		c.Guardrails.ExpiryWarnDays = 14
	}
}

// Validate checks the config invariants.
func (c *Config) Validate() error {
	seen := map[string]bool{}
	for i := range c.Providers {
		p := &c.Providers[i]
		if p.ID == "" {
			return fmt.Errorf("provider %d has no id", i)
		}
		if seen[p.ID+"|"+p.NetworkID] {
			return fmt.Errorf("duplicate provider membership %s/%s", p.ID, p.NetworkID)
		}
		seen[p.ID+"|"+p.NetworkID] = true
		for _, ep := range p.TransferEndpoints {
			if ep.Address == "" {
				return fmt.Errorf("provider %s has an empty transfer endpoint", p.ID)
			}
			if _, _, err := net.SplitHostPort(ep.Address); err != nil {
				return fmt.Errorf("provider %s transfer endpoint %q: %w", p.ID, ep.Address, err)
			}
		}
	}
	usedTUN := map[string]string{}
	for i := range c.Memberships {
		m := &c.Memberships[i]
		if m.Key == "" || m.ProviderID == "" || m.NetworkID == "" {
			return fmt.Errorf("membership %d missing key or ids", i)
		}
		if m.TUN != "" {
			if other, ok := usedTUN[m.TUN]; ok {
				return fmt.Errorf("duplicate tun %q shared by memberships %s and %s", m.TUN, other, m.Key)
			}
			usedTUN[m.TUN] = m.Key
		}
	}
	for _, p := range c.Guardrails.AllowedPorts {
		if p < 1 || p > 65535 {
			return fmt.Errorf("allowed port %d out of range", p)
		}
	}
	for _, p := range c.Guardrails.DeniedPorts {
		if p < 1 || p > 65535 {
			return fmt.Errorf("denied port %d out of range", p)
		}
	}
	return nil
}

// FindProvider returns the provider record for a provider/network pair.
func (c *Config) FindProvider(providerID, networkID string) (*Provider, bool) {
	for i := range c.Providers {
		if c.Providers[i].ID == providerID && c.Providers[i].NetworkID == networkID {
			return &c.Providers[i], true
		}
	}
	return nil, false
}

// FindMembership returns the membership for a provider/network pair.
func (c *Config) FindMembership(providerID, networkID string) (*Membership, bool) {
	for i := range c.Memberships {
		if c.Memberships[i].ProviderID == providerID && c.Memberships[i].NetworkID == networkID {
			return &c.Memberships[i], true
		}
	}
	return nil, false
}

// UpsertProvider adds or replaces a provider record.
func (c *Config) UpsertProvider(p Provider) {
	for i := range c.Providers {
		if c.Providers[i].ID == p.ID && c.Providers[i].NetworkID == p.NetworkID {
			c.Providers[i] = p
			return
		}
	}
	c.Providers = append(c.Providers, p)
}

// UpsertMembership adds or replaces a membership.
func (c *Config) UpsertMembership(m Membership) {
	for i := range c.Memberships {
		if c.Memberships[i].ProviderID == m.ProviderID && c.Memberships[i].NetworkID == m.NetworkID {
			c.Memberships[i] = m
			return
		}
	}
	c.Memberships = append(c.Memberships, m)
}

// RemoveMembership removes one membership and its provider record.
func (c *Config) RemoveMembership(providerID, networkID string) bool {
	removed := false
	out := c.Memberships[:0]
	for _, m := range c.Memberships {
		if m.ProviderID == providerID && m.NetworkID == networkID {
			removed = true
			continue
		}
		out = append(out, m)
	}
	c.Memberships = out
	ps := c.Providers[:0]
	for _, p := range c.Providers {
		if p.ID == providerID && p.NetworkID == networkID {
			continue
		}
		ps = append(ps, p)
	}
	c.Providers = ps
	return removed
}

// NextTUN picks the lowest free fnN device name.
func (c *Config) NextTUN() string {
	used := map[string]bool{}
	for _, m := range c.Memberships {
		used[m.TUN] = true
	}
	for i := 0; ; i++ {
		name := fmt.Sprintf("fn%d", i)
		if !used[name] {
			return name
		}
	}
}

// MembershipKey builds the canonical provider-network key.
func MembershipKey(providerID, networkID string) string { return providerID + "-" + networkID }

// SortExposure returns exposure entries in a deterministic order.
func SortExposure(e []ExposeEntry) {
	sort.Slice(e, func(i, j int) bool {
		if e[i].Network != e[j].Network {
			return e[i].Network < e[j].Network
		}
		if e[i].Port != e[j].Port {
			return e[i].Port < e[j].Port
		}
		return e[i].Service < e[j].Service
	})
}

// NormalizeProto validates and lowercases a protocol name.
func NormalizeProto(p string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "", "tcp":
		return "tcp", nil
	case "udp":
		return "udp", nil
	case "any":
		return "any", nil
	case "icmp":
		return "icmp", nil
	default:
		return "", fmt.Errorf("unsupported protocol %q", p)
	}
}

func writeFileAtomic(path string, b []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(mode); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// FindMembershipByKey returns a membership by its key.
func (c *Config) FindMembershipByKey(key string) (*Membership, bool) {
	for i := range c.Memberships {
		if c.Memberships[i].Key == key {
			return &c.Memberships[i], true
		}
	}
	return nil, false
}
