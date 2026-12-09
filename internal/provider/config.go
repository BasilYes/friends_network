package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/basilyes/friends_network/internal/pki"
)

// Config is the on-disk provider configuration. Secrets are not stored here.
type Config struct {
	ProviderName string `json:"provider_name"`
	AdminAddr    string `json:"admin_addr"`
	DeviceAddr   string `json:"device_addr"`
	// PublicName is used in TLS server names and display.
	PublicName       string `json:"public_name,omitempty"`
	CertLifetimeDays int    `json:"cert_lifetime_days,omitempty"`
	CAExpiryDays     int    `json:"ca_expiry_days,omitempty"`
	ExpiryWarnDays   int    `json:"expiry_warn_days,omitempty"`
	// StaleAfterSeconds is how long without a health report before a host is
	// shown as stale.
	StaleAfterSeconds int `json:"stale_after_seconds,omitempty"`
}

// Paths describes the provider's on-disk layout.
type Paths struct {
	Dir           string
	ConfigPath    string
	DBPath        string
	MasterKeyPath string
}

// Layout returns the standard layout under dir.
func Layout(dir string) Paths {
	return Paths{
		Dir:           dir,
		ConfigPath:    filepath.Join(dir, "config.json"),
		DBPath:        filepath.Join(dir, "provider.db"),
		MasterKeyPath: filepath.Join(dir, "master.key"),
	}
}

// DefaultConfig returns the default loopback-only provider configuration.
func DefaultConfig(name string) Config {
	return Config{
		ProviderName:      name,
		AdminAddr:         "127.0.0.1:8444",
		DeviceAddr:        "127.0.0.1:8443",
		CertLifetimeDays:  90,
		CAExpiryDays:      3650,
		ExpiryWarnDays:    14,
		StaleAfterSeconds: 7200,
	}
}

// LoadConfig loads the provider config file.
func LoadConfig(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	if c.CertLifetimeDays <= 0 {
		c.CertLifetimeDays = 90
	}
	if c.CAExpiryDays <= 0 {
		c.CAExpiryDays = 3650
	}
	if c.ExpiryWarnDays <= 0 {
		c.ExpiryWarnDays = 14
	}
	if c.StaleAfterSeconds <= 0 {
		c.StaleAfterSeconds = 7200
	}
	return &c, nil
}

// StaleAfter is the configured host staleness threshold.
func (c *Config) StaleAfter() time.Duration {
	if c.StaleAfterSeconds <= 0 {
		return 2 * time.Hour
	}
	return time.Duration(c.StaleAfterSeconds) * time.Second
}

// Save writes the config atomically.
func (c *Config) Save(path string) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, b, 0o600)
}

// LoadMasterKey loads the master key from an explicit environment value or
// from the key file. The key is never stored in the database.
func LoadMasterKey(path string) ([]byte, error) {
	if env := os.Getenv("FRIENDSNET_MASTER_KEY"); env != "" {
		return pki.DecodeMasterKey(env)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(b) == 32 {
		return b, nil
	}
	return pki.DecodeMasterKey(string(b))
}

// SaveMasterKey writes a raw 32-byte master key with 0600 permissions.
func SaveMasterKey(path string, key []byte) error {
	return writeAtomic(path, key, 0o600)
}

// InitOptions controls provider initialization.
type InitOptions struct {
	Dir           string
	ProviderName  string
	AdminPassword string
	AdminAddr     string
	DeviceAddr    string
	Now           time.Time
}

// InitResult reports the generated provider details.
type InitResult struct {
	ProviderID              string
	ProviderName            string
	ControlPlaneFingerprint string
	AdminPassword           string
	TOTPSecret              string
	Dir                     string
}

// Init creates a new provider in dir. It refuses to overwrite an existing
// provider.
func Init(ctx context.Context, opts InitOptions) (*InitResult, error) {
	if opts.Now.IsZero() {
		opts.Now = time.Now()
	}
	if opts.ProviderName == "" {
		opts.ProviderName = "friendsnet"
	}
	if opts.AdminAddr == "" {
		opts.AdminAddr = "127.0.0.1:8444"
	}
	if opts.DeviceAddr == "" {
		opts.DeviceAddr = "127.0.0.1:8443"
	}
	paths := Layout(opts.Dir)
	if _, err := os.Stat(paths.DBPath); err == nil {
		return nil, fmt.Errorf("provider already initialized at %s", opts.Dir)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err := os.MkdirAll(opts.Dir, 0o700); err != nil {
		return nil, err
	}
	master, err := pki.NewMasterKey()
	if err != nil {
		return nil, err
	}
	if err := SaveMasterKey(paths.MasterKeyPath, master); err != nil {
		return nil, err
	}
	cfg := DefaultConfig(opts.ProviderName)
	cfg.AdminAddr, cfg.DeviceAddr = opts.AdminAddr, opts.DeviceAddr
	if err := cfg.Save(paths.ConfigPath); err != nil {
		return nil, err
	}

	cp, err := pki.NewControlPlane(opts.ProviderName, master, opts.Now.Add(-time.Minute), opts.Now.AddDate(5, 0, 0))
	if err != nil {
		return nil, err
	}
	password := opts.AdminPassword
	if password == "" {
		var err error
		password, err = randomPassword()
		if err != nil {
			return nil, err
		}
	}
	hash, err := authHashPassword(password)
	if err != nil {
		return nil, err
	}
	totp, err := newTOTPSecret()
	if err != nil {
		return nil, err
	}
	providerID := newID("pr")
	store, err := OpenStore(ctx, paths.DBPath)
	if err != nil {
		return nil, err
	}
	defer store.Close()
	if err := store.SaveProvider(ctx, ProviderRecord{
		ID: providerID, Name: opts.ProviderName, ControlPlaneCertPEM: cp.CertPEM,
		ControlPlaneKeyEnc: cp.KeyEnc, ControlPlaneFingerprint: cp.Fingerprint,
		AdminPasswordHash: hash, AdminTOTPSecret: totp, CreatedAt: opts.Now,
	}); err != nil {
		return nil, err
	}
	if err := store.Audit(ctx, "system", "provider.init", providerID, map[string]any{"name": opts.ProviderName}); err != nil {
		return nil, err
	}
	return &InitResult{ProviderID: providerID, ProviderName: opts.ProviderName,
		ControlPlaneFingerprint: cp.Fingerprint, AdminPassword: password, TOTPSecret: totp, Dir: opts.Dir}, nil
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
