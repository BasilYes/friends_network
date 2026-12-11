package provider

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/basilyes/friends_network/internal/pki"
)

// Service is the provider's domain layer, shared by the HTTP server and CLI.
type Service struct {
	cfg      *Config
	paths    Paths
	store    *Store
	master   []byte
	provider *ProviderRecord
	cp       *pki.ControlPlane
	tunnels  *TunnelManager
	enrollMu sync.Mutex

	Now func() time.Time
}

// Open loads an initialized provider from dir.
func Open(ctx context.Context, dir string) (*Service, error) {
	paths := Layout(dir)
	cfg, err := LoadConfig(paths.ConfigPath)
	if err != nil {
		return nil, fmt.Errorf("load provider config: %w", err)
	}
	master, err := LoadMasterKey(paths.MasterKeyPath)
	if err != nil {
		return nil, fmt.Errorf("load master key: %w", err)
	}
	store, err := OpenStore(ctx, paths.DBPath)
	if err != nil {
		return nil, err
	}
	rec, err := store.GetProvider(ctx)
	if err != nil {
		store.Close()
		return nil, err
	}
	cp, err := pki.UnlockControlPlane(rec.ControlPlaneCertPEM, rec.ControlPlaneKeyEnc, master)
	if err != nil {
		store.Close()
		return nil, fmt.Errorf("unlock control-plane key: %w", err)
	}
	s := &Service{cfg: cfg, paths: paths, store: store, master: master, provider: rec, cp: cp, Now: time.Now}
	s.tunnels = NewTunnelManager(s)
	return s, nil
}

// Close releases the database.
func (s *Service) Close() error {
	if s.tunnels != nil {
		s.tunnels.Close()
	}
	return s.store.Close()
}

// Store exposes the store.
func (s *Service) Store() *Store { return s.store }

// Config exposes the config.
func (s *Service) Config() *Config { return s.cfg }

// Paths exposes the on-disk layout.
func (s *Service) Paths() Paths { return s.paths }

// Provider returns the provider record.
func (s *Service) Provider() *ProviderRecord { return s.provider }

// ControlPlane returns the unlocked control-plane identity.
func (s *Service) ControlPlane() *pki.ControlPlane { return s.cp }

// MasterKey returns the in-memory master key.
func (s *Service) MasterKey() []byte { return s.master }

// Tunnels returns the lighthouse tunnel manager.
func (s *Service) Tunnels() *TunnelManager { return s.tunnels }

// StopTunnels closes every outbound lighthouse tunnel while keeping the
// service usable. It is used by operators and tests that simulate a provider
// outage.
func (s *Service) StopTunnels() { s.tunnels.Close() }

// CertLifetime is the normal host certificate lifetime.
func (s *Service) CertLifetime() time.Duration {
	d := s.cfg.CertLifetimeDays
	if d <= 0 {
		d = 90
	}
	return time.Duration(d) * 24 * time.Hour
}
