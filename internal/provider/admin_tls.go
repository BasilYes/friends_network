package provider

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/basilyes/friends_network/internal/pki"
)

// adminTLSCertificate is an unlocked self-signed provider administration
// certificate and private key.
type adminTLSCertificate struct {
	CertPEM     string
	KeyPEM      []byte
	KeyEnc      []byte
	TLSCert     tls.Certificate
	SANs        []string
	Fingerprint string
	NotBefore   time.Time
	NotAfter    time.Time
}

// adminTLSSANs computes the normalized desired SAN set for the provider admin
// certificate: loopback names, the OS hostname, PublicName, the literal bind
// host when specific, local interface unicast addresses, and admin_tls_hosts.
func adminTLSSANs(cfg *Config) ([]string, error) {
	entries := []string{"localhost", "127.0.0.1", "::1"}
	if hostname, err := os.Hostname(); err == nil && hostname != "" {
		entries = append(entries, hostname)
	}
	if cfg.PublicName != "" {
		entries = append(entries, cfg.PublicName)
	}
	if host, _, err := net.SplitHostPort(cfg.AdminAddr); err == nil && !isWildcardAdminHost(host) {
		entries = append(entries, host)
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, fmt.Errorf("list local interface addresses: %w", err)
	}
	for _, addr := range addrs {
		var ip net.IP
		switch v := addr.(type) {
		case *net.IPNet:
			ip = v.IP
		case *net.IPAddr:
			ip = v.IP
		}
		if ip == nil || ip.IsUnspecified() || ip.IsMulticast() {
			continue
		}
		entries = append(entries, ip.String())
	}
	entries = append(entries, cfg.AdminTLSHosts...)
	return normalizeAdminSANs(entries)
}

func isWildcardAdminHost(host string) bool {
	if host == "" || host == "*" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
		return true
	}
	return false
}

// normalizeAdminSANs lowercases DNS names, canonicalizes IP literals, removes
// duplicates, and sorts the set. IP and DNS entries remain distinguishable by
// whether the normalized string parses as an IP address.
func normalizeAdminSANs(entries []string) ([]string, error) {
	seen := map[string]bool{}
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		v := strings.TrimSpace(entry)
		if v == "" {
			continue
		}
		if ip := net.ParseIP(v); ip != nil {
			v = ip.String()
		} else {
			v = strings.ToLower(strings.TrimSuffix(v, "."))
			if v == "" || strings.ContainsAny(v, ":/\t\r\n \"'\\") {
				return nil, fmt.Errorf("invalid admin_tls_hosts entry %q", entry)
			}
			for i := 0; i < len(v); i++ {
				if v[i] < 0x21 || v[i] > 0x7e {
					return nil, fmt.Errorf("invalid admin_tls_hosts entry %q", entry)
				}
			}
		}
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out, nil
}

// generateAdminTLSCertificate creates a self-signed ECDSA P-256 server
// certificate valid for one year and encrypts its PKCS#8 private key with the
// master key.
func generateAdminTLSCertificate(commonName string, sans []string, master []byte, now time.Time) (*adminTLSCertificate, error) {
	if len(master) == 0 {
		return nil, pki.ErrBadKey
	}
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, err
	}
	notBefore := now.Add(-time.Minute)
	notAfter := now.AddDate(1, 0, 0)
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: commonName, Organization: []string{"friendsnet"}},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	for _, san := range sans {
		if ip := net.ParseIP(san); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, san)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return nil, err
	}
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return nil, err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	keyEnc, err := pki.Encrypt(master, keyPEM)
	if err != nil {
		return nil, err
	}
	tlsCert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, err
	}
	tlsCert.Leaf = parsed
	return &adminTLSCertificate{
		CertPEM:     string(certPEM),
		KeyPEM:      keyPEM,
		KeyEnc:      keyEnc,
		TLSCert:     tlsCert,
		SANs:        append([]string(nil), sans...),
		Fingerprint: adminCertFingerprint(parsed.Raw),
		NotBefore:   parsed.NotBefore,
		NotAfter:    parsed.NotAfter,
	}, nil
}

// loadStoredAdminTLSCertificate decrypts and parses a stored administration
// certificate record. A wrong master key returns an error.
func loadStoredAdminTLSCertificate(rec *AdminTLSCertRecord, master []byte) (*adminTLSCertificate, error) {
	if rec == nil || rec.CertPEM == "" || len(rec.KeyEnc) == 0 {
		return nil, errors.New("no stored admin TLS certificate")
	}
	keyPEM, err := pki.Decrypt(master, rec.KeyEnc)
	if err != nil {
		return nil, fmt.Errorf("decrypt admin TLS key: %w", err)
	}
	tlsCert, err := tls.X509KeyPair([]byte(rec.CertPEM), keyPEM)
	if err != nil {
		return nil, fmt.Errorf("parse admin TLS key pair: %w", err)
	}
	leaf, err := x509.ParseCertificate(tlsCert.Certificate[0])
	if err != nil {
		return nil, fmt.Errorf("parse admin TLS certificate: %w", err)
	}
	tlsCert.Leaf = leaf
	sans, err := normalizeAdminSANs(rec.SANs)
	if err != nil {
		return nil, err
	}
	return &adminTLSCertificate{
		CertPEM:     rec.CertPEM,
		KeyPEM:      keyPEM,
		KeyEnc:      rec.KeyEnc,
		TLSCert:     tlsCert,
		SANs:        sans,
		Fingerprint: adminCertFingerprint(leaf.Raw),
		NotBefore:   leaf.NotBefore,
		NotAfter:    leaf.NotAfter,
	}, nil
}

func adminCertFingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func adminTLSCertificateValid(cert *adminTLSCertificate, now time.Time) bool {
	return !now.Before(cert.NotBefore) && now.Before(cert.NotAfter)
}

// prepareAdminTLSCertificate reuses the stored administration certificate when
// it decrypts, parses, is valid at now, and matches the desired SAN set;
// otherwise it generates, encrypts, and saves a replacement. generated reports
// whether a new certificate was made; replaced reports whether a previously
// stored certificate was overwritten.
func prepareAdminTLSCertificate(ctx context.Context, cfg *Config, providerName string, store *Store, master []byte, now time.Time) (*adminTLSCertificate, bool, bool, error) {
	sans, err := adminTLSSANs(cfg)
	if err != nil {
		return nil, false, false, err
	}
	commonName := cfg.PublicName
	if commonName == "" {
		commonName = providerName
	}
	if commonName == "" {
		commonName = cfg.ProviderName
	}
	if commonName == "" {
		commonName = "friendsnet"
	}
	rec, err := store.GetAdminTLSCert(ctx)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, false, false, err
	}
	hadStored := err == nil && rec.CertPEM != "" && len(rec.KeyEnc) > 0
	if err == nil && slices.Equal(rec.SANs, sans) {
		if cert, loadErr := loadStoredAdminTLSCertificate(rec, master); loadErr == nil && adminTLSCertificateValid(cert, now) {
			return cert, false, false, nil
		}
	}
	cert, err := generateAdminTLSCertificate(commonName, sans, master, now)
	if err != nil {
		return nil, false, false, fmt.Errorf("generate admin TLS certificate: %w", err)
	}
	if err := store.SaveAdminTLSCert(ctx, AdminTLSCertRecord{CertPEM: cert.CertPEM, KeyEnc: cert.KeyEnc, SANs: cert.SANs}); err != nil {
		return nil, false, false, fmt.Errorf("save admin TLS certificate: %w", err)
	}
	return cert, true, hadStored, nil
}
