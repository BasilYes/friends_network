package provider

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/x509"
	"encoding/pem"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/pki"
)

func TestAdminTLSSANs(t *testing.T) {
	cfg := &Config{
		ProviderName:  "Alice",
		AdminAddr:     "192.0.2.44:8444",
		PublicName:    "Alice.Example",
		AdminTLSHosts: []string{"Console.Example.COM.", "192.0.2.55", "FD00::55", "console.example.com", " "},
	}
	sans, err := adminTLSSANs(cfg)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"localhost", "127.0.0.1", "::1",
		"alice.example", "192.0.2.44",
		"console.example.com", "192.0.2.55", "fd00::55",
	}
	if hostname, err := os.Hostname(); err == nil && hostname != "" {
		want = append(want, strings.ToLower(strings.TrimSuffix(hostname, ".")))
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, addr := range addrs {
		var ip net.IP
		switch v := addr.(type) {
		case *net.IPNet:
			ip = v.IP
		case *net.IPAddr:
			ip = v.IP
		}
		if ip != nil && !ip.IsUnspecified() && !ip.IsMulticast() {
			want = append(want, ip.String())
		}
	}
	for _, entry := range want {
		if !slices.Contains(sans, entry) {
			t.Errorf("SAN set %v missing %q", sans, entry)
		}
	}
	if !slices.IsSorted(sans) {
		t.Errorf("SAN set is not sorted: %v", sans)
	}
	seen := map[string]bool{}
	for _, san := range sans {
		if seen[san] {
			t.Errorf("duplicate SAN %q in %v", san, sans)
		}
		seen[san] = true
	}

	// Wildcard binds do not add a wildcard SAN, while loopback names remain.
	wildcard, err := adminTLSSANs(&Config{AdminAddr: "0.0.0.0:8444"})
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"0.0.0.0", "::"} {
		if slices.Contains(wildcard, forbidden) {
			t.Errorf("wildcard bind added SAN %q: %v", forbidden, wildcard)
		}
	}
	for _, required := range []string{"localhost", "127.0.0.1", "::1"} {
		if !slices.Contains(wildcard, required) {
			t.Errorf("wildcard SAN set %v missing %q", wildcard, required)
		}
	}

	if _, err := normalizeAdminSANs([]string{"bad host"}); err == nil {
		t.Fatal("invalid admin_tls_hosts entry accepted")
	}
}

func TestGenerateAndLoadAdminTLSCertificate(t *testing.T) {
	master := bytes.Repeat([]byte{7}, 32)
	wrongMaster := bytes.Repeat([]byte{9}, 32)
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	sans, err := normalizeAdminSANs([]string{"localhost", "127.0.0.1", "::1", "Console.Example.Test", "192.0.2.10"})
	if err != nil {
		t.Fatal(err)
	}
	cert, err := generateAdminTLSCertificate("Alice.Example", sans, master, now)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(cert.Fingerprint, "sha256:") {
		t.Fatalf("fingerprint = %q", cert.Fingerprint)
	}

	block, _ := pem.Decode([]byte(cert.CertPEM))
	if block == nil || block.Type != "CERTIFICATE" {
		t.Fatal("certificate PEM is not parseable")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if leaf.Subject.CommonName != "Alice.Example" {
		t.Fatalf("common name = %q", leaf.Subject.CommonName)
	}
	if !slices.Contains(leaf.ExtKeyUsage, x509.ExtKeyUsageServerAuth) {
		t.Fatalf("extended key usage = %v, want server auth", leaf.ExtKeyUsage)
	}
	if leaf.KeyUsage&x509.KeyUsageDigitalSignature == 0 {
		t.Fatalf("key usage = %v, want digital signature", leaf.KeyUsage)
	}
	if !leaf.NotBefore.Before(now) || !leaf.NotAfter.After(now) {
		t.Fatalf("validity window %v .. %v does not cover %v", leaf.NotBefore, leaf.NotAfter, now)
	}
	if lifetime := leaf.NotAfter.Sub(now); lifetime < 360*24*time.Hour || lifetime > 370*24*time.Hour {
		t.Fatalf("certificate lifetime = %v, want about one year", lifetime)
	}
	var gotDNS []string
	for _, d := range leaf.DNSNames {
		gotDNS = append(gotDNS, d)
	}
	slices.Sort(gotDNS)
	if !slices.Equal(gotDNS, []string{"console.example.test", "localhost"}) {
		t.Fatalf("DNS SANs = %v", gotDNS)
	}
	var gotIPs []string
	for _, ip := range leaf.IPAddresses {
		gotIPs = append(gotIPs, ip.String())
	}
	slices.Sort(gotIPs)
	if !slices.Equal(gotIPs, []string{"127.0.0.1", "192.0.2.10", "::1"}) {
		t.Fatalf("IP SANs = %v", gotIPs)
	}
	if cert.Fingerprint != adminCertFingerprint(leaf.Raw) {
		t.Fatalf("fingerprint = %q, want SHA-256 of DER", cert.Fingerprint)
	}

	// The stored private key is encrypted, decrypts with the master key, and
	// yields a parseable ECDSA P-256 PKCS#8 key.
	if len(cert.KeyEnc) == 0 || bytes.Contains(cert.KeyEnc, []byte("PRIVATE KEY")) {
		t.Fatal("admin private key was not stored encrypted")
	}
	keyPEM, err := pki.Decrypt(master, cert.KeyEnc)
	if err != nil {
		t.Fatalf("decrypt admin key: %v", err)
	}
	keyBlock, _ := pem.Decode(keyPEM)
	if keyBlock == nil || keyBlock.Type != "PRIVATE KEY" {
		t.Fatal("admin key PEM is not parseable")
	}
	parsedKey, err := x509.ParsePKCS8PrivateKey(keyBlock.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	ecKey, ok := parsedKey.(*ecdsa.PrivateKey)
	if !ok || ecKey.Curve != elliptic.P256() {
		t.Fatalf("admin key = %T, want ECDSA P-256", parsedKey)
	}

	// A wrong master key cannot load the record.
	rec := &AdminTLSCertRecord{CertPEM: cert.CertPEM, KeyEnc: cert.KeyEnc, SANs: sans}
	if _, err := loadStoredAdminTLSCertificate(rec, wrongMaster); err == nil {
		t.Fatal("wrong master key decrypted the admin TLS key")
	}
	loaded, err := loadStoredAdminTLSCertificate(rec, master)
	if err != nil {
		t.Fatalf("load stored certificate: %v", err)
	}
	if loaded.Fingerprint != cert.Fingerprint {
		t.Fatalf("fingerprint changed across load: %q != %q", loaded.Fingerprint, cert.Fingerprint)
	}
	if !slices.Equal(loaded.SANs, cert.SANs) {
		t.Fatalf("loaded SANs = %v, want %v", loaded.SANs, cert.SANs)
	}
	if loaded.TLSCert.PrivateKey == nil || len(loaded.TLSCert.Certificate) == 0 {
		t.Fatal("loaded TLS certificate is not usable")
	}

	second, err := generateAdminTLSCertificate("Alice.Example", sans, master, now)
	if err != nil {
		t.Fatal(err)
	}
	if second.Fingerprint == cert.Fingerprint {
		t.Fatal("two generated certificates share a fingerprint")
	}
}

func TestAdminTLSCertStoreRoundTrip(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	empty, err := svc.Store().GetAdminTLSCert(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if empty.CertPEM != "" || len(empty.KeyEnc) != 0 || len(empty.SANs) != 0 {
		t.Fatalf("initial admin TLS record = %+v, want empty", empty)
	}
	want := AdminTLSCertRecord{
		CertPEM: "CERTIFICATE-PEM",
		KeyEnc:  []byte{1, 2, 3, 4},
		SANs:    []string{"127.0.0.1", "localhost"},
	}
	if err := svc.Store().SaveAdminTLSCert(ctx, want); err != nil {
		t.Fatal(err)
	}
	got, err := svc.Store().GetAdminTLSCert(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(*got, want) {
		t.Fatalf("stored admin TLS record = %+v, want %+v", *got, want)
	}
}

func initAdminTLSProviderDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if _, err := Init(context.Background(), InitOptions{
		Dir: dir, ProviderName: "Alice", AdminPassword: "password123",
		AdminAddr: "127.0.0.1:8444",
	}); err != nil {
		t.Fatal(err)
	}
	return dir
}

func openAdminTLSServer(t *testing.T, dir string, now time.Time) (*Service, *Server) {
	t.Helper()
	svc, err := Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := NewServer(svc)
	if err != nil {
		svc.Close()
		t.Fatal(err)
	}
	srv.now = func() time.Time { return now }
	return svc, srv
}

func TestAdminTLSCertificateLifecycle(t *testing.T) {
	ctx := context.Background()
	dir := initAdminTLSProviderDir(t)
	base := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

	// First start: generate, encrypt, save, and report the fingerprint and SANs.
	svc, srv := openAdminTLSServer(t, dir, base)
	info, err := srv.PrepareAdmin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !info.HTTPS || !info.Generated || info.Regenerated {
		t.Fatalf("first preparation = %+v, want generated HTTPS cert", info)
	}
	if !strings.HasPrefix(info.Fingerprint, "sha256:") || len(info.SANs) == 0 {
		t.Fatalf("first preparation missing fingerprint or SANs: %+v", info)
	}
	rec, err := svc.Store().GetAdminTLSCert(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rec.CertPEM == "" || len(rec.KeyEnc) == 0 || !slices.Equal(rec.SANs, info.SANs) {
		t.Fatalf("stored admin TLS record incomplete: %+v", rec)
	}
	loaded, err := loadStoredAdminTLSCertificate(rec, svc.MasterKey())
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Fingerprint != info.Fingerprint {
		t.Fatalf("reported fingerprint %q != stored %q", info.Fingerprint, loaded.Fingerprint)
	}
	svc.Close()

	// Restart: reuse the stored certificate and fingerprint.
	svc, srv = openAdminTLSServer(t, dir, base.Add(time.Hour))
	reused, err := srv.PrepareAdmin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if reused.Generated || reused.Regenerated {
		t.Fatalf("restart preparation = %+v, want reuse", reused)
	}
	if reused.Fingerprint != info.Fingerprint || !slices.Equal(reused.SANs, info.SANs) {
		t.Fatalf("restart changed certificate: %+v vs %+v", reused, info)
	}

	// SAN change: regenerate and replace the stored record.
	svc.Config().AdminTLSHosts = append(svc.Config().AdminTLSHosts, "extra.example.test")
	srv, err = NewServer(svc)
	if err != nil {
		t.Fatal(err)
	}
	srv.now = func() time.Time { return base.Add(2 * time.Hour) }
	changed, err := srv.PrepareAdmin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !changed.Generated || !changed.Regenerated {
		t.Fatalf("SAN change preparation = %+v, want regeneration", changed)
	}
	if changed.Fingerprint == info.Fingerprint {
		t.Fatal("SAN change reused the old fingerprint")
	}
	if !slices.Contains(changed.SANs, "extra.example.test") {
		t.Fatalf("regenerated SANs = %v, missing extra host", changed.SANs)
	}

	// Expiry: a certificate outside its validity window is regenerated.
	srv, err = NewServer(svc)
	if err != nil {
		t.Fatal(err)
	}
	expiredAt := base.AddDate(2, 0, 0)
	srv.now = func() time.Time { return expiredAt }
	expired, err := srv.PrepareAdmin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !expired.Generated || !expired.Regenerated {
		t.Fatalf("expired preparation = %+v, want regeneration", expired)
	}
	if expired.Fingerprint == changed.Fingerprint {
		t.Fatal("expired certificate was not replaced")
	}

	// Missing certificate columns: generate a fresh certificate.
	if err := svc.Store().SaveAdminTLSCert(ctx, AdminTLSCertRecord{}); err != nil {
		t.Fatal(err)
	}
	srv, err = NewServer(svc)
	if err != nil {
		t.Fatal(err)
	}
	srv.now = func() time.Time { return expiredAt.Add(time.Hour) }
	missing, err := srv.PrepareAdmin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !missing.Generated {
		t.Fatalf("missing certificate preparation = %+v, want generation", missing)
	}
	if missing.Fingerprint == expired.Fingerprint || missing.Fingerprint == "" {
		t.Fatalf("missing certificate preparation fingerprint = %q", missing.Fingerprint)
	}
	svc.Close()
}

func TestBackupRestorePreservesAdminTLSCertificate(t *testing.T) {
	ctx := context.Background()
	dir := initAdminTLSProviderDir(t)

	svc, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := NewServer(svc)
	if err != nil {
		svc.Close()
		t.Fatal(err)
	}
	info, err := srv.PrepareAdmin(ctx)
	if err != nil {
		svc.Close()
		t.Fatal(err)
	}
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(t.TempDir(), "backup.tar.gz")
	if err := Backup(ctx, dir, out); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "restored")
	if _, err := Restore(ctx, dest, out); err != nil {
		t.Fatal(err)
	}
	restored, restoredSrv := openAdminTLSServer(t, dest, time.Now())
	defer restored.Close()
	got, err := restoredSrv.PrepareAdmin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Generated || got.Regenerated {
		t.Fatalf("restored provider regenerated the certificate: %+v", got)
	}
	if got.Fingerprint != info.Fingerprint {
		t.Fatalf("restored fingerprint = %q, want %q", got.Fingerprint, info.Fingerprint)
	}
}
