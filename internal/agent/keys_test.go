package agent

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/basilyes/friends_network/internal/agentconfig"
)

func writeDeviceKeyFile(t *testing.T, dir string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "keys"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "keys", "device.key"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestDeviceKeyRejectsCorruptFiles(t *testing.T) {
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ecDER, err := x509.MarshalPKCS8PrivateKey(ecKey)
	if err != nil {
		t.Fatal(err)
	}
	ecPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: ecDER})
	wrongTypePEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("junk")})
	cases := []struct {
		name    string
		key     []byte
		wantErr string
	}{
		{name: "not PEM", key: []byte("this is not pem"), wantErr: "device key is not PEM"},
		{name: "wrong PEM block type", key: wrongTypePEM},
		{name: "not an Ed25519 key", key: ecPEM, wantErr: "device key is not Ed25519"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			k := &KeyStore{Dir: t.TempDir()}
			writeDeviceKeyFile(t, k.Dir, tc.key)
			_, err := k.DeviceKey()
			if err == nil {
				t.Fatal("corrupt device key accepted")
			}
			if tc.wantErr != "" && !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error %q does not contain %q", err.Error(), tc.wantErr)
			}
		})
	}
}

func TestDevicePublicKeyBase64MatchesDeviceKey(t *testing.T) {
	k := &KeyStore{Dir: t.TempDir()}
	got, err := k.DevicePublicKeyBase64()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.StdEncoding.DecodeString(got)
	if err != nil {
		t.Fatalf("public key is not base64: %v", err)
	}
	if len(raw) != ed25519.PublicKeySize {
		t.Fatalf("public key has %d bytes, want %d", len(raw), ed25519.PublicKeySize)
	}
	priv, err := k.DeviceKey()
	if err != nil {
		t.Fatal(err)
	}
	if !ed25519.PublicKey(raw).Equal(priv.Public().(ed25519.PublicKey)) {
		t.Fatal("reported public key does not match the device private key")
	}
	// A corrupt key file propagates instead of being silently regenerated.
	bad := &KeyStore{Dir: t.TempDir()}
	writeDeviceKeyFile(t, bad.Dir, []byte("junk"))
	if _, err := bad.DevicePublicKeyBase64(); err == nil {
		t.Fatal("corrupt device key produced a public key")
	}
}

func TestOpenConcurrentWithUpdatePreservesMembership(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 20; i++ {
		dir := filepath.Join(root, fmt.Sprintf("run-%d", i))
		start := make(chan struct{})
		errs := make(chan error, 2)
		go func() {
			<-start
			_, err := Open(dir)
			errs <- err
		}()
		go func() {
			<-start
			_, err := agentconfig.Update(agentconfig.DefaultPath(dir), func(c *agentconfig.Config) error {
				c.UpsertMembership(agentconfig.Membership{
					Key: agentconfig.MembershipKey("p", "n"), ProviderID: "p", NetworkID: "n",
					NetworkName: "family", TUN: "fn0", Service: "svc",
				})
				return nil
			})
			errs <- err
		}()
		close(start)
		for j := 0; j < 2; j++ {
			if err := <-errs; err != nil {
				t.Fatalf("iteration %d: %v", i, err)
			}
		}
		loaded, err := agentconfig.Load(agentconfig.DefaultPath(dir))
		if err != nil {
			t.Fatalf("iteration %d load: %v", i, err)
		}
		if _, ok := loaded.FindMembership("p", "n"); !ok {
			t.Fatalf("iteration %d: concurrent first-open lost membership", i)
		}
	}
}

func TestMembershipKeyRegeneratesPubFromPrivateKey(t *testing.T) {
	k := &KeyStore{Dir: t.TempDir()}
	pub1, err := k.MembershipKey("p-n")
	if err != nil {
		t.Fatal(err)
	}
	pubPath := filepath.Join(k.Dir, "memberships", "p-n", "nebula.pub")
	if err := os.Remove(pubPath); err != nil {
		t.Fatal(err)
	}
	pub2, err := k.MembershipKey("p-n")
	if err != nil {
		t.Fatal(err)
	}
	if pub2 != pub1 {
		t.Fatalf("regenerated public key changed:\n%s\n%s", pub1, pub2)
	}
	b, err := os.ReadFile(pubPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != pub1 {
		t.Fatalf("regenerated .pub file does not match the private key:\n%s", b)
	}
	info, err := os.Stat(pubPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("regenerated .pub mode = %o", info.Mode().Perm())
	}
}
