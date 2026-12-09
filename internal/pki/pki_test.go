package pki

import (
	"crypto/ed25519"
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestCACreateEncryptAndSign(t *testing.T) {
	master, _ := NewMasterKey()
	now := time.Now()
	ca, err := NewCA("family-ca", []netip.Prefix{
		netip.MustParsePrefix("fd12:3456:789a::/64"),
		netip.MustParsePrefix("10.73.14.0/24"),
	}, now.Add(-time.Hour), now.Add(365*24*time.Hour), master)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(ca.KeyEnc), "") || len(ca.KeyEnc) == 0 {
		t.Fatal("key not encrypted")
	}
	if strings.Contains(string(ca.KeyEnc), string(ca.Key)) {
		t.Fatal("encrypted key contains plaintext")
	}
	if _, err := UnlockCA(ca.CertPEM, ca.KeyEnc, master); err != nil {
		t.Fatal(err)
	}
	if _, err := UnlockCA(ca.CertPEM, ca.KeyEnc, []byte("wrong-master")); err == nil {
		t.Fatal("expected decrypt failure with wrong master")
	}

	nebPub, _, err := GenerateNebulaKey()
	if err != nil {
		t.Fatal(err)
	}
	hc, err := ca.Sign("host1", []netip.Prefix{
		netip.MustParsePrefix("fd12:3456:789a::5/128"),
		netip.MustParsePrefix("10.73.14.5/32"),
	}, []string{"friends"}, nebPub, now, now.Add(90*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseCertificate([]byte(hc.CertPEM))
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Version() != 2 {
		t.Fatalf("version = %d", parsed.Version())
	}
	if len(parsed.Networks()) != 2 {
		t.Fatalf("networks = %v", parsed.Networks())
	}
	// Nebula intersects these prefixes during the handshake. A host cert that
	// kept /32 and /128 would never share a VPN network with a peer.
	for _, n := range parsed.Networks() {
		wantBits := 64
		if n.Addr().Is4() {
			wantBits = 24
		}
		if n.Bits() != wantBits {
			t.Fatalf("host network %s has /%d, want /%d", n, n.Bits(), wantBits)
		}
	}
	if hc.Fingerprint == "" || parsed.IsCA() {
		t.Fatalf("bad cert: %+v", hc)
	}
}

func TestExpiredCARefusesSignature(t *testing.T) {
	master, _ := NewMasterKey()
	now := time.Now()
	ca, err := NewCA("old-ca", []netip.Prefix{netip.MustParsePrefix("10.0.0.0/24")}, now.Add(-48*time.Hour), now.Add(-time.Hour), master)
	if err != nil {
		t.Fatal(err)
	}
	nebPub, _, _ := GenerateNebulaKey()
	_, err = ca.Sign("host", []netip.Prefix{netip.MustParsePrefix("10.0.0.2/32")}, nil, nebPub, now, now.Add(time.Hour))
	if !errors.Is(err, ErrExpiredCA) {
		t.Fatalf("expected expired CA error, got %v", err)
	}
}

func TestControlPlanePin(t *testing.T) {
	master, _ := NewMasterKey()
	now := time.Now()
	cp, err := NewControlPlane("provider", master, now, now.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(cp.Fingerprint, "sha256:") {
		t.Fatalf("bad pin: %s", cp.Fingerprint)
	}
	unlocked, err := UnlockControlPlane(cp.CertPEM, cp.KeyEnc, master)
	if err != nil {
		t.Fatal(err)
	}
	if unlocked.Fingerprint != cp.Fingerprint {
		t.Fatal("fingerprint changed after unlock")
	}
	if _, err := UnlockControlPlane(cp.CertPEM, cp.KeyEnc, []byte("wrong")); err == nil {
		t.Fatal("expected unlock failure")
	}
}

func TestControlPlaneKeyProtectedByMaster(t *testing.T) {
	master, _ := NewMasterKey()
	now := time.Now()
	cp, _ := NewControlPlane("p", master, now, now.Add(time.Hour))
	if strings.Contains(string(cp.KeyEnc), "PRIVATE KEY") {
		t.Fatal("control-plane key not encrypted")
	}
	_ = ed25519.PrivateKeySize
}
