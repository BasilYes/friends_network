// Package agent implements the Linux device agent: key custody, provider
// client, state reconciliation, exposure rendering and instance management.
package agent

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/basilyes/friends_network/internal/agentconfig"
	"github.com/basilyes/friends_network/internal/pki"
)

// Agent is the device agent rooted at a local directory.
type Agent struct {
	Dir  string
	Cfg  *agentconfig.Config
	Keys *KeyStore

	// Test hooks.
	RunConfigTest func(configPath string) error
	RunCommand    func(command string, args ...string) error
	RunStatus     func(command string) (string, error)
	RunHandshake  func(membershipKey string) (bool, error)
	IPForwarding  func() bool
	Now           func() time.Time
}

// KeyStore manages device and per-membership Nebula private keys. It never
// sends a private key anywhere.
type KeyStore struct {
	Dir string
}

// DeviceKey returns the device's Ed25519 private key, generating it on first
// use.
func (k *KeyStore) DeviceKey() (ed25519.PrivateKey, error) {
	path := filepath.Join(k.Dir, "keys", "device.key")
	if b, err := os.ReadFile(path); err == nil {
		block, _ := pem.Decode(b)
		if block == nil {
			return nil, fmt.Errorf("device key is not PEM")
		}
		key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return nil, err
		}
		ed, ok := key.(ed25519.PrivateKey)
		if !ok {
			return nil, fmt.Errorf("device key is not Ed25519")
		}
		return ed, nil
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return nil, err
	}
	b := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	if err := writeFileAtomic(path, b, 0o600); err != nil {
		return nil, err
	}
	return priv, nil
}

// DevicePublicKeyBase64 returns the raw public key for the signed API header.
func (k *KeyStore) DevicePublicKeyBase64() (string, error) {
	priv, err := k.DeviceKey()
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey)), nil
}

// MembershipKey loads or creates a Nebula keypair for a membership. The
// returned public key is PEM encoded; the private key stays on disk.
func (k *KeyStore) MembershipKey(membership string) (pubPEM string, err error) {
	dir := filepath.Join(k.Dir, "memberships", membership)
	keyPath := filepath.Join(dir, "nebula.key")
	pubPath := filepath.Join(dir, "nebula.pub")
	if b, err := os.ReadFile(keyPath); err == nil {
		priv, err := pki.ParseNebulaPrivatePEM(b)
		if err != nil {
			return "", err
		}
		pub, err := nebulaPublicFromPrivate(priv)
		if err != nil {
			return "", err
		}
		if _, err := os.Stat(pubPath); err != nil {
			_ = writeFileAtomic(pubPath, []byte(pki.NebulaPublicPEM(pub)), 0o600)
		}
		return pki.NebulaPublicPEM(pub), nil
	}
	pub, priv, err := pki.GenerateNebulaKey()
	if err != nil {
		return "", err
	}
	if err := writeFileAtomic(keyPath, []byte(pki.NebulaPrivatePEM(priv)), 0o600); err != nil {
		return "", err
	}
	if err := writeFileAtomic(pubPath, []byte(pki.NebulaPublicPEM(pub)), 0o600); err != nil {
		return "", err
	}
	return pki.NebulaPublicPEM(pub), nil
}

// MembershipPrivateKeyPEM loads a membership's Nebula private key.
func (k *KeyStore) MembershipPrivateKeyPEM(membership string) (string, error) {
	b, err := os.ReadFile(filepath.Join(k.Dir, "memberships", membership, "nebula.key"))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// MembershipPrivateKeyBytes loads and parses a membership's Nebula private key
// for decrypting provider-published state.
func (k *KeyStore) MembershipPrivateKeyBytes(membership string) ([]byte, error) {
	pemText, err := k.MembershipPrivateKeyPEM(membership)
	if err != nil {
		return nil, err
	}
	return pki.ParseNebulaPrivatePEM([]byte(pemText))
}

func nebulaPublicFromPrivate(priv []byte) ([]byte, error) {
	// X25519 public key derivation via the standard library.
	k, err := x25519NewPrivateKey(priv)
	if err != nil {
		return nil, err
	}
	return k.PublicKey().Bytes(), nil
}

// Open loads the agent config and initializes the key store.
func Open(dir string) (*Agent, error) {
	cfg, err := agentconfig.LoadOrCreate(agentconfig.DefaultPath(dir))
	if err != nil {
		return nil, err
	}
	// Load validates every time; a corrupted config must not silently start.
	a := &Agent{Dir: dir, Cfg: cfg, Keys: &KeyStore{Dir: dir}, Now: time.Now}
	if _, err := a.Keys.DeviceKey(); err != nil {
		return nil, fmt.Errorf("device key: %w", err)
	}
	return a, nil
}

// Save writes the in-memory config snapshot without taking config.lock. It is
// intended for tests and one-shot fixture seeding only; production paths must
// use the locked update helpers so concurrent changes are preserved.
func (a *Agent) Save() error { return a.Cfg.Save(agentconfig.DefaultPath(a.Dir)) }

// MembershipDir returns the local directory for a membership.
func (a *Agent) MembershipDir(m agentconfig.Membership) string {
	return filepath.Join(a.Dir, "memberships", m.Key)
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

// TrimPEM returns the PEM string without leading/trailing whitespace.
func TrimPEM(s string) string { return strings.TrimSpace(s) + "\n" }
