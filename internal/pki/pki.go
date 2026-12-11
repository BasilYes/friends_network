// Package pki wraps Nebula's certificate package for CA creation, host
// certificate issuance, control-plane identities, pinning and encryption of
// private keys at rest.
package pki

import (
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net/netip"
	"strings"
	"time"

	nebula "github.com/slackhq/nebula/cert"
)

// Errors returned by this package.
var (
	ErrExpiredCA = errors.New("certificate authority has expired")
	ErrBadKey    = errors.New("invalid private key")
)

// CA is an unlocked certificate authority or a locked record loaded from the
// store.
type CA struct {
	Cert        nebula.Certificate
	CertPEM     string
	Key         ed25519.PrivateKey
	KeyEnc      []byte
	Fingerprint string
	NotBefore   time.Time
	NotAfter    time.Time
}

// HostCert is a signed host certificate and its metadata.
type HostCert struct {
	Cert        nebula.Certificate
	CertPEM     string
	Fingerprint string
	NotBefore   time.Time
	NotAfter    time.Time
}

// Fingerprint returns the Nebula fingerprint of a certificate.
func Fingerprint(c nebula.Certificate) (string, error) { return c.Fingerprint() }

// ParseCertificate parses the first Nebula certificate PEM block.
func ParseCertificate(pemBytes []byte) (nebula.Certificate, error) {
	c, _, err := nebula.UnmarshalCertificateFromPEM(pemBytes)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// ParseCABundle parses every certificate in a PEM bundle.
func ParseCABundle(pemBytes []byte) ([]nebula.Certificate, error) {
	var out []nebula.Certificate
	rest := pemBytes
	for len(strings.TrimSpace(string(rest))) > 0 {
		c, r, err := nebula.UnmarshalCertificateFromPEM(rest)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
		rest = r
	}
	return out, nil
}

// NewCA creates a self-signed Nebula CA. networks are the prefixes the CA may
// sign for. The private key is returned unlocked and encrypted.
func NewCA(name string, networks []netip.Prefix, notBefore, notAfter time.Time, master []byte) (*CA, error) {
	if len(master) == 0 {
		return nil, ErrBadKey
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	tbs := &nebula.TBSCertificate{
		Version:   nebula.Version2,
		Name:      name,
		Networks:  networks,
		IsCA:      true,
		NotBefore: notBefore,
		NotAfter:  notAfter,
		PublicKey: pub,
		Curve:     nebula.Curve_CURVE25519,
	}
	c, err := tbs.Sign(nil, nebula.Curve_CURVE25519, priv)
	if err != nil {
		return nil, err
	}
	pemBytes, err := c.MarshalPEM()
	if err != nil {
		return nil, err
	}
	enc, err := Encrypt(master, priv)
	if err != nil {
		return nil, err
	}
	fp, err := c.Fingerprint()
	if err != nil {
		return nil, err
	}
	return &CA{
		Cert: c, CertPEM: string(pemBytes), Key: priv, KeyEnc: enc,
		Fingerprint: fp, NotBefore: c.NotBefore(), NotAfter: c.NotAfter(),
	}, nil
}

// UnlockCA parses a CA and decrypts its key with the master key.
func UnlockCA(certPEM string, keyEnc, master []byte) (*CA, error) {
	c, err := ParseCertificate([]byte(certPEM))
	if err != nil {
		return nil, err
	}
	key, err := Decrypt(master, keyEnc)
	if err != nil {
		return nil, err
	}
	if len(key) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("%w: CA key has length %d", ErrBadKey, len(key))
	}
	fp, err := c.Fingerprint()
	if err != nil {
		return nil, err
	}
	return &CA{Cert: c, CertPEM: certPEM, Key: ed25519.PrivateKey(key), KeyEnc: keyEnc,
		Fingerprint: fp, NotBefore: c.NotBefore(), NotAfter: c.NotAfter()}, nil
}

// Sign issues a host certificate. addresses are the overlay host addresses.
// Nebula decides whether two peers share a VPN network by intersecting the
// certificate network prefixes, so the stored host address is widened to the
// containing CA network (for example 10.73.14.5/32 becomes 10.73.14.5/24).
// Keeping /32 and /128 here would make every handshake fail with "no
// vpnNetworks in common" even though the peers are in the same overlay.
func (ca *CA) Sign(name string, addresses []netip.Prefix, groups []string, publicKey []byte, notBefore, notAfter time.Time) (*HostCert, error) {
	if time.Now().After(ca.NotAfter) {
		return nil, fmt.Errorf("%w: %s expired at %s", ErrExpiredCA, ca.Cert.Name(), ca.NotAfter.UTC().Format(time.RFC3339))
	}
	if notAfter.After(ca.NotAfter) {
		notAfter = ca.NotAfter
	}
	networks := make([]netip.Prefix, len(addresses))
	for i, a := range addresses {
		networks[i] = a
		for _, n := range ca.Cert.Networks() {
			if n.Contains(a.Addr()) {
				networks[i] = netip.PrefixFrom(a.Addr(), n.Bits())
				break
			}
		}
	}
	tbs := &nebula.TBSCertificate{
		Version:   nebula.Version2,
		Name:      name,
		Networks:  networks,
		Groups:    groups,
		IsCA:      false,
		NotBefore: notBefore,
		NotAfter:  notAfter,
		PublicKey: publicKey,
		Curve:     nebula.Curve_CURVE25519,
	}
	c, err := tbs.Sign(ca.Cert, nebula.Curve_CURVE25519, ca.Key)
	if err != nil {
		return nil, err
	}
	pemBytes, err := c.MarshalPEM()
	if err != nil {
		return nil, err
	}
	fp, err := c.Fingerprint()
	if err != nil {
		return nil, err
	}
	return &HostCert{Cert: c, CertPEM: string(pemBytes), Fingerprint: fp,
		NotBefore: c.NotBefore(), NotAfter: c.NotAfter()}, nil
}

// GenerateNebulaKey creates an X25519 key pair used by Nebula. The private key
// is returned as raw bytes for PEM encoding and must never leave the device.
func GenerateNebulaKey() (pub, priv []byte, err error) {
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	return k.PublicKey().Bytes(), k.Bytes(), nil
}

// NebulaPublicPEM encodes a Nebula public key for transport.
func NebulaPublicPEM(pub []byte) string {
	return string(nebula.MarshalPublicKeyToPEM(nebula.Curve_CURVE25519, pub))
}

// NebulaPrivatePEM encodes a Nebula private key for local storage.
func NebulaPrivatePEM(priv []byte) string {
	return string(nebula.MarshalPrivateKeyToPEM(nebula.Curve_CURVE25519, priv))
}

// ParseNebulaPublicPEM decodes a Nebula public key, rejecting signing keys.
func ParseNebulaPublicPEM(pemBytes []byte) ([]byte, error) {
	pub, _, curve, err := nebula.UnmarshalPublicKeyFromPEM(pemBytes)
	if err != nil {
		return nil, err
	}
	if curve != nebula.Curve_CURVE25519 || len(pub) != 32 {
		return nil, fmt.Errorf("unsupported Nebula public key")
	}
	return pub, nil
}

// ParseNebulaPrivatePEM decodes a Nebula private key.
func ParseNebulaPrivatePEM(pemBytes []byte) ([]byte, error) {
	key, _, curve, err := nebula.UnmarshalPrivateKeyFromPEM(pemBytes)
	if err != nil {
		return nil, err
	}
	if curve != nebula.Curve_CURVE25519 || len(key) != 32 {
		return nil, fmt.Errorf("unsupported Nebula private key")
	}
	return key, nil
}

// Encrypt encrypts plaintext with AES-256-GCM using a key derived from master.
func Encrypt(master, plaintext []byte) ([]byte, error) {
	return encrypt(master, plaintext)
}

// Decrypt decrypts a value produced by Encrypt.
func Decrypt(master, ciphertext []byte) ([]byte, error) {
	return decrypt(master, ciphertext)
}

// NewMasterKey returns 32 random bytes.
func NewMasterKey() ([]byte, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return b, nil
}

// EncodeMasterKey renders a master key as base64 for environment variables.
func EncodeMasterKey(k []byte) string { return base64.StdEncoding.EncodeToString(k) }

// DecodeMasterKey parses a base64 master key.
func DecodeMasterKey(s string) ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return nil, err
	}
	if len(b) != 32 {
		return nil, fmt.Errorf("master key must be 32 bytes, got %d", len(b))
	}
	return b, nil
}

// ControlPlane is the provider's long-lived TLS and signing identity.
type ControlPlane struct {
	CertPEM     string
	KeyPEM      string
	KeyEnc      []byte
	Fingerprint string
	TLSCert     tls.Certificate
	// PublicKey is the raw Ed25519 signing public key. Cached state is signed
	// with the matching private key.
	PublicKey ed25519.PublicKey
}

// SigningPublicKey returns the base64 raw Ed25519 signing public key.
func (cp *ControlPlane) SigningPublicKey() string {
	return base64.StdEncoding.EncodeToString(cp.PublicKey)
}

// Sign signs data with the control-plane private key.
func (cp *ControlPlane) Sign(data []byte) ([]byte, error) {
	block, _ := pem.Decode([]byte(cp.KeyPEM))
	if block == nil {
		return nil, fmt.Errorf("control-plane key is not PEM")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	priv, ok := key.(ed25519.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("control-plane key is not Ed25519")
	}
	return ed25519.Sign(priv, data), nil
}

// ParseEd25519PublicKey decodes a base64 raw Ed25519 public key.
func ParseEd25519PublicKey(v string) (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(v)
	if err != nil {
		return nil, err
	}
	if len(b) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("ed25519 public key must be %d bytes", ed25519.PublicKeySize)
	}
	return ed25519.PublicKey(b), nil
}

// NewControlPlane creates a self-signed Ed25519 TLS identity. The SPKI
// fingerprint is the provider pin used by invites, agents and lighthouses.
func NewControlPlane(name string, master []byte, notBefore, notAfter time.Time) (*ControlPlane, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: name, Organization: []string{"friendsnet"}},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		DNSNames:              []string{name},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	if err != nil {
		return nil, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return nil, err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	enc, err := Encrypt(master, keyPEM)
	if err != nil {
		return nil, err
	}
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	fp, err := SPKIFingerprint(parsed)
	if err != nil {
		return nil, err
	}
	tlsCert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, err
	}
	return &ControlPlane{CertPEM: string(certPEM), KeyPEM: string(keyPEM), KeyEnc: enc,
		Fingerprint: fp, TLSCert: tlsCert, PublicKey: pub}, nil
}

// UnlockControlPlane decrypts a stored control-plane key.
func UnlockControlPlane(certPEM string, keyEnc, master []byte) (*ControlPlane, error) {
	keyPEM, err := Decrypt(master, keyEnc)
	if err != nil {
		return nil, err
	}
	tlsCert, err := tls.X509KeyPair([]byte(certPEM), keyPEM)
	if err != nil {
		return nil, err
	}
	leaf, err := x509.ParseCertificate(tlsCert.Certificate[0])
	if err != nil {
		return nil, err
	}
	fp, err := SPKIFingerprint(leaf)
	if err != nil {
		return nil, err
	}
	pub, ok := leaf.PublicKey.(ed25519.PublicKey)
	if !ok {
		return nil, fmt.Errorf("control-plane certificate does not carry an Ed25519 key")
	}
	return &ControlPlane{CertPEM: certPEM, KeyPEM: string(keyPEM), KeyEnc: keyEnc,
		Fingerprint: fp, TLSCert: tlsCert, PublicKey: pub}, nil
}

// SPKIFingerprint computes the sha256 SPKI fingerprint of a certificate.
func SPKIFingerprint(c *x509.Certificate) (string, error) {
	return SPKIFingerprintDER(c.RawSubjectPublicKeyInfo)
}

// SPKIFingerprintDER computes the sha256 SPKI fingerprint of DER-encoded SPKI.
func SPKIFingerprintDER(spki []byte) (string, error) {
	sum := sha256.Sum256(spki)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// FingerprintCertPEM returns the SPKI fingerprint of the first CERTIFICATE PEM
// block.
func FingerprintCertPEM(certPEM []byte) (string, error) {
	block, _ := pem.Decode(certPEM)
	if block == nil {
		return "", errors.New("no PEM certificate")
	}
	c, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return "", err
	}
	return SPKIFingerprint(c)
}

// VerifyPinnedConnection returns a tls.Config that accepts any certificate
// chain but requires the leaf SPKI fingerprint to match pin.
func VerifyPinnedConnection(pin, serverName string) *tls.Config {
	return &tls.Config{
		ServerName:         serverName,
		InsecureSkipVerify: true, // chain is replaced by an explicit pin check
		MinVersion:         tls.VersionTLS13,
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) == 0 {
				return errors.New("no peer certificate")
			}
			c, err := x509.ParseCertificate(rawCerts[0])
			if err != nil {
				return err
			}
			got, err := SPKIFingerprint(c)
			if err != nil {
				return err
			}
			if !strings.EqualFold(got, pin) {
				return fmt.Errorf("control-plane fingerprint mismatch: got %s want %s", got, pin)
			}
			return nil
		},
	}
}
