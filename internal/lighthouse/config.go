// Package lighthouse implements the public lighthouse/transfer node.
package lighthouse

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
)

// Config is the lighthouse instance configuration.
type Config struct {
	Name              string `json:"name"`
	PublicHost        string `json:"public_host"`
	ClaimAddr         string `json:"claim_addr"`
	AdminAddr         string `json:"admin_addr"`
	ClaimPort         int    `json:"claim_port"`
	TransferPortStart int    `json:"transfer_port_start"`
	TransferPortEnd   int    `json:"transfer_port_end"`
	// UDPPortStart and UDPPortEnd bound the per-binding Nebula UDP ports.
	UDPPortStart int `json:"udp_port_start"`
	UDPPortEnd   int `json:"udp_port_end"`
	// UDPPort is the legacy single-port setting. It is accepted for upgrades
	// and becomes a single-port range when the range is unset.
	UDPPort int `json:"udp_port,omitempty"`
	// ClaimRequireApproval keeps the pending-claim accept/reject flow instead
	// of auto-accepting valid claims.
	ClaimRequireApproval bool   `json:"claim_require_approval,omitempty"`
	NebulaBin            string `json:"nebula_bin,omitempty"`
	// NebulaMode selects who owns the Nebula process: auto (default),
	// child (the lighthouse supervises it), or systemd (a deployment unit
	// owns it). It takes precedence over nebula_*_command and systemd
	// detection.
	NebulaMode          string `json:"nebula_mode,omitempty"`
	NebulaStartCommand  string `json:"nebula_start_command,omitempty"`
	NebulaReloadCommand string `json:"nebula_reload_command,omitempty"`
	NebulaStopCommand   string `json:"nebula_stop_command,omitempty"`
	// Public endpoint limits.
	ClaimRateLimit         int `json:"claim_rate_limit,omitempty"`
	ClaimRateWindowSeconds int `json:"claim_rate_window_seconds,omitempty"`
	MaxPendingClaims       int `json:"max_pending_claims,omitempty"`
	MaxTransferConnections int `json:"max_transfer_connections,omitempty"`
}

// Paths is the lighthouse on-disk layout.
type Paths struct {
	Dir        string
	ConfigPath string
	StatePath  string
	ConfigDir  string
	DataDir    string
}

// Layout returns the on-disk layout for an instance directory.
func Layout(dir string) Paths {
	return Paths{
		Dir:        dir,
		ConfigPath: filepath.Join(dir, "config.json"),
		StatePath:  filepath.Join(dir, "state.json"),
		ConfigDir:  filepath.Join(dir, "nebula"),
		DataDir:    filepath.Join(dir, "data"),
	}
}

// DefaultConfig returns sane public-host defaults.
func DefaultConfig(name, publicHost string) Config {
	return Config{
		Name: name, PublicHost: publicHost,
		ClaimAddr: "0.0.0.0:9443", AdminAddr: "127.0.0.1:9444",
		ClaimPort: 9443, TransferPortStart: 20000, TransferPortEnd: 20100,
		UDPPortStart: 6000, UDPPortEnd: 6100, NebulaMode: NebulaModeAuto,
	}
}

// Supported Nebula supervision modes.
const (
	NebulaModeAuto    = "auto"
	NebulaModeChild   = "child"
	NebulaModeSystemd = "systemd"
)

// ValidNebulaMode reports whether mode is a supported supervision mode.
func ValidNebulaMode(mode string) bool {
	switch mode {
	case "", NebulaModeAuto, NebulaModeChild, NebulaModeSystemd:
		return true
	}
	return false
}

// MinimalConfigExample is the smallest valid config.json an operator can write.
const MinimalConfigExample = `{"public_host": "lh.example.net"}`

// LoadConfig loads a lighthouse config with actionable errors that name the
// resolved path and show a minimal example.
func LoadConfig(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("lighthouse config not found at %s; write a minimal config such as %s", path, MinimalConfigExample)
		}
		return nil, fmt.Errorf("read lighthouse config %s: %w", path, err)
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("invalid lighthouse config %s: %w; minimal example: %s", path, err, MinimalConfigExample)
	}
	c.ApplyDefaults()
	if err := c.Validate(); err != nil {
		return nil, fmt.Errorf("invalid lighthouse config %s: %w; minimal example: %s", path, err, MinimalConfigExample)
	}
	return &c, nil
}

// ApplyDefaults fills omitted values.
func (c *Config) ApplyDefaults() {
	if c.ClaimPort == 0 {
		c.ClaimPort = 9443
	}
	if c.ClaimAddr == "" {
		c.ClaimAddr = fmt.Sprintf("0.0.0.0:%d", c.ClaimPort)
	}
	if c.AdminAddr == "" {
		c.AdminAddr = "127.0.0.1:9444"
	}
	if c.TransferPortStart == 0 {
		c.TransferPortStart = 20000
	}
	if c.TransferPortEnd == 0 {
		c.TransferPortEnd = 20100
	}
	if c.UDPPortStart == 0 && c.UDPPortEnd == 0 {
		if c.UDPPort != 0 {
			// A legacy single-port configuration keeps working as a
			// one-address range until the operator widens it.
			c.UDPPortStart = c.UDPPort
			c.UDPPortEnd = c.UDPPort
		} else {
			c.UDPPortStart = 6000
			c.UDPPortEnd = 6100
		}
	}
	if c.UDPPortStart == 0 {
		c.UDPPortStart = c.UDPPortEnd
	}
	if c.UDPPortEnd == 0 {
		c.UDPPortEnd = c.UDPPortStart
	}
	if c.NebulaMode == "" {
		c.NebulaMode = NebulaModeAuto
	}
	if c.ClaimRateLimit == 0 {
		c.ClaimRateLimit = 10
	}
	if c.ClaimRateWindowSeconds == 0 {
		c.ClaimRateWindowSeconds = 60
	}
	if c.MaxPendingClaims == 0 {
		c.MaxPendingClaims = 8
	}
	if c.MaxTransferConnections == 0 {
		c.MaxTransferConnections = 128
	}
}

// Validate checks the config invariants.
func (c *Config) Validate() error {
	if c.PublicHost == "" {
		return errors.New("public host is required")
	}
	if c.Name == "" {
		c.Name = "lighthouse"
	}
	if c.TransferPortStart < 1 || c.TransferPortEnd > 65535 || c.TransferPortStart > c.TransferPortEnd {
		return fmt.Errorf("invalid transfer port range %d-%d", c.TransferPortStart, c.TransferPortEnd)
	}
	if c.UDPPortStart < 1 || c.UDPPortEnd > 65535 || c.UDPPortStart > c.UDPPortEnd {
		return fmt.Errorf("invalid UDP port range %d-%d", c.UDPPortStart, c.UDPPortEnd)
	}
	if c.ClaimPort < 1 || c.ClaimPort > 65535 {
		return fmt.Errorf("invalid claim port %d", c.ClaimPort)
	}
	if !ValidNebulaMode(c.NebulaMode) {
		return fmt.Errorf("invalid nebula mode %q (want auto, child, or systemd)", c.NebulaMode)
	}
	if c.ClaimRateLimit < 0 || c.ClaimRateWindowSeconds < 0 || c.MaxPendingClaims < 0 || c.MaxTransferConnections < 0 {
		return errors.New("claim and transfer limits must not be negative")
	}
	return nil
}

// Save writes the config atomically.
func (c *Config) Save(path string) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, b, 0o600)
}

// ProviderBinding is one provider/network association served by this
// lighthouse. Each binding owns its transfer port, Nebula UDP port, cache,
// configuration directory, Nebula process, and tunnel.
type ProviderBinding struct {
	ID                      string    `json:"id"`
	ProviderID              string    `json:"provider_id"`
	ProviderName            string    `json:"provider_name"`
	NetworkID               string    `json:"network_id"`
	NetworkName             string    `json:"network_name"`
	ControlPlaneFingerprint string    `json:"control_plane_fingerprint"`
	TransferPort            int       `json:"transfer_port"`
	TransferAddress         string    `json:"transfer_address"`
	UDPPort                 int       `json:"udp_port"`
	ApprovedAt              time.Time `json:"approved_at"`
	ClaimID                 string    `json:"claim_id"`
	Provisioned             bool      `json:"provisioned,omitempty"`
	LastProvision           time.Time `json:"last_provision,omitempty"`
	Cache                   *Cache    `json:"cache,omitempty"`
}

// ensureCache initializes a binding's cache in place.
func (b *ProviderBinding) ensureCache() *Cache {
	if b.Cache == nil {
		b.Cache = &Cache{}
	}
	b.Cache.ensure()
	return b.Cache
}

// CacheInvite is a published invite hash and its expiry.
type CacheInvite struct {
	TokenHash string    `json:"token_hash"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Cache is the latest-only host cache, invite table and observations.
type Cache struct {
	Revision     int64                            `json:"revision"`
	Entries      map[string]apiv1.HostEntry       `json:"entries,omitempty"`
	Invites      map[string]CacheInvite           `json:"invites,omitempty"`
	Observations map[string]apiv1.HostObservation `json:"observations,omitempty"`
}

// State is the persisted lighthouse instance state.
type State struct {
	InstanceID      string             `json:"instance_id"`
	Name            string             `json:"name"`
	IdentityPubKey  string             `json:"identity_pubkey"`
	IdentityPrivPEM string             `json:"identity_priv_pem"`
	NebulaPubKey    string             `json:"nebula_pubkey"`
	NebulaPrivPEM   string             `json:"nebula_priv_pem"`
	TLSCertPEM      string             `json:"tls_cert_pem"`
	TLSKeyPEM       string             `json:"tls_key_pem"`
	TLSPin          string             `json:"tls_pin"`
	ClaimCodeHash   string             `json:"claim_code_hash,omitempty"`
	ClaimCodeExpiry time.Time          `json:"claim_code_expiry,omitempty"`
	Bindings        []*ProviderBinding `json:"bindings,omitempty"`

	// Legacy single-binding fields. They are read once on Open, migrated into
	// Bindings, and then cleared before the state is saved.
	Provider      *ProviderBinding `json:"provider,omitempty"`
	Provisioned   bool             `json:"provisioned,omitempty"`
	LastProvision time.Time        `json:"last_provision,omitempty"`
	Cache         *Cache           `json:"cache,omitempty"`
}

// LoadState loads instance state.
func LoadState(path string) (*State, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var s State
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// SaveState writes instance state atomically with 0600 permissions.
func SaveState(path string, s *State) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, b, 0o600)
}

// saveStateNew writes a new state file atomically without replacing an
// existing one. It returns fs.ErrExist when another process won the race.
func saveStateNew(path string, s *State) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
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
	if err := f.Chmod(0o600); err != nil {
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
	if err := os.Link(tmp, path); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return fs.ErrExist
		}
		return err
	}
	return nil
}

// Exists reports whether an instance has been initialized.
func Exists(dir string) bool {
	_, err := os.Stat(Layout(dir).StatePath)
	return err == nil
}

func writeAtomic(path string, b []byte, mode os.FileMode) error {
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
