package signing

import (
	"crypto/ed25519"
	"errors"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
)

func key(seed byte) ed25519.PrivateKey {
	b := make([]byte, ed25519.SeedSize)
	for i := range b {
		b[i] = seed + byte(i)
	}
	return ed25519.NewKeyFromSeed(b)
}

func TestKnownVector(t *testing.T) {
	priv := key(1)
	now := time.Unix(1700000000, 0)
	body := []byte(`{"hello":"world"}`)
	nonce := "test-nonce"
	h := HeadersWithNonce(priv, "pr_alice", PublicKeyHeader(priv.Public().(ed25519.PublicKey)), "POST", "/v1/enroll", body, now, nonce)
	canon := Canonical("pr_alice", "POST", "/v1/enroll", body, now.Unix(), nonce)
	if want := "FNSIG1\npr_alice\nPOST\n/v1/enroll\n" + "93a23971a914e5eacbf0a8d25154cda309c3c1c72fbb9914d47c60f3cb681588\n1700000000\ntest-nonce"; canon != want {
		t.Fatalf("canonical mismatch\ngot  %q\nwant %q", canon, want)
	}
	if err := Verify(priv.Public().(ed25519.PublicKey), "pr_alice", "POST", "/v1/enroll", body, h.Get(apiv1.HeaderTimestamp), h.Get(apiv1.HeaderNonce), h.Get(apiv1.HeaderSignature), now, time.Minute); err != nil {
		t.Fatal(err)
	}
}

func TestMissingNonceRejected(t *testing.T) {
	priv := key(9)
	now := time.Now()
	body := []byte("{}")
	h := HeadersWithNonce(priv, "pr_alice", PublicKeyHeader(priv.Public().(ed25519.PublicKey)), "POST", "/v1/state", body, now, "")
	err := Verify(priv.Public().(ed25519.PublicKey), "pr_alice", "POST", "/v1/state", body, h.Get(apiv1.HeaderTimestamp), "", h.Get(apiv1.HeaderSignature), now, time.Minute)
	if !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("expected invalid signature, got %v", err)
	}
}

func TestNonceChangesSignature(t *testing.T) {
	priv := key(10)
	now := time.Now()
	body := []byte("{}")
	a := HeadersWithNonce(priv, "pr_alice", PublicKeyHeader(priv.Public().(ed25519.PublicKey)), "POST", "/v1/state", body, now, "one")
	b := HeadersWithNonce(priv, "pr_alice", PublicKeyHeader(priv.Public().(ed25519.PublicKey)), "POST", "/v1/state", body, now, "two")
	if a.Get(apiv1.HeaderSignature) == b.Get(apiv1.HeaderSignature) {
		t.Fatal("nonce did not change the signature")
	}
}

func TestCrossProviderReplayFails(t *testing.T) {
	priv := key(2)
	now := time.Now()
	body := []byte("{}")
	h := Headers(priv, "pr_alice", PublicKeyHeader(priv.Public().(ed25519.PublicKey)), "POST", "/v1/state", body, now)
	err := Verify(priv.Public().(ed25519.PublicKey), "pr_bob", "POST", "/v1/state", body, h.Get(apiv1.HeaderTimestamp), h.Get(apiv1.HeaderNonce), h.Get(apiv1.HeaderSignature), now, time.Minute)
	if !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("expected invalid signature, got %v", err)
	}
}

func TestEndpointChangeDoesNotInvalidate(t *testing.T) {
	priv := key(3)
	now := time.Now()
	body := []byte("{}")
	h := Headers(priv, "pr_alice", PublicKeyHeader(priv.Public().(ed25519.PublicKey)), "GET", "/v1/state", body, now)
	// The signature never contains the transfer endpoint. Verify it as if the
	// request had arrived through a different lighthouse.
	if err := Verify(priv.Public().(ed25519.PublicKey), "pr_alice", "GET", "/v1/state", body, h.Get(apiv1.HeaderTimestamp), h.Get(apiv1.HeaderNonce), h.Get(apiv1.HeaderSignature), now, time.Minute); err != nil {
		t.Fatal(err)
	}
}

func TestStaleRequestRejected(t *testing.T) {
	priv := key(4)
	now := time.Now()
	h := Headers(priv, "pr_alice", PublicKeyHeader(priv.Public().(ed25519.PublicKey)), "GET", "/v1/state", nil, now.Add(-time.Hour))
	err := Verify(priv.Public().(ed25519.PublicKey), "pr_alice", "GET", "/v1/state", nil, h.Get(apiv1.HeaderTimestamp), h.Get(apiv1.HeaderNonce), h.Get(apiv1.HeaderSignature), now, time.Minute)
	if !errors.Is(err, ErrStale) {
		t.Fatalf("expected stale error, got %v", err)
	}
}

func TestTamperedBodyRejected(t *testing.T) {
	priv := key(5)
	now := time.Now()
	body := []byte(`{"a":1}`)
	h := Headers(priv, "pr_alice", PublicKeyHeader(priv.Public().(ed25519.PublicKey)), "POST", "/v1/state", body, now)
	err := Verify(priv.Public().(ed25519.PublicKey), "pr_alice", "POST", "/v1/state", []byte(`{"a":2}`), h.Get(apiv1.HeaderTimestamp), h.Get(apiv1.HeaderNonce), h.Get(apiv1.HeaderSignature), now, time.Minute)
	if !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("expected invalid signature, got %v", err)
	}
}
