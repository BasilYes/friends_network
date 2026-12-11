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

func TestHostPreambleSignature(t *testing.T) {
	priv := key(7)
	deviceKey := PublicKeyHeader(priv.Public().(ed25519.PublicKey))
	now := time.Unix(1700000000, 0)
	sig := SignHost(priv, "pr", "nw", "lh", apiv1.PurposeState, deviceKey, "", now.Unix(), "nonce")
	if err := VerifyHost(deviceKey, "pr", "nw", "lh", apiv1.PurposeState, "", now.Unix(), "nonce", sig, now, time.Minute); err != nil {
		t.Fatal(err)
	}
	// Wrong audience.
	if err := VerifyHost(deviceKey, "pr", "nw", "other", apiv1.PurposeState, "", now.Unix(), "nonce", sig, now, time.Minute); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("wrong lighthouse accepted: %v", err)
	}
	// Wrong provider.
	if err := VerifyHost(deviceKey, "other", "nw", "lh", apiv1.PurposeState, "", now.Unix(), "nonce", sig, now, time.Minute); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("wrong provider accepted: %v", err)
	}
	// Missing nonce.
	if err := VerifyHost(deviceKey, "pr", "nw", "lh", apiv1.PurposeState, "", now.Unix(), "", sig, now, time.Minute); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("missing nonce accepted: %v", err)
	}
	// Stale timestamp.
	if err := VerifyHost(deviceKey, "pr", "nw", "lh", apiv1.PurposeState, "", now.Unix(), "nonce", sig, now.Add(2*time.Minute), time.Minute); !errors.Is(err, ErrStale) {
		t.Fatalf("stale preamble accepted: %v", err)
	}
	// Tampered purpose.
	if err := VerifyHost(deviceKey, "pr", "nw", "lh", apiv1.PurposeEnroll, "", now.Unix(), "nonce", sig, now, time.Minute); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("tampered purpose accepted: %v", err)
	}
}

func TestHostPreambleBindsInviteHash(t *testing.T) {
	priv := key(9)
	deviceKey := PublicKeyHeader(priv.Public().(ed25519.PublicKey))
	now := time.Unix(1700000000, 0)
	sig := SignHost(priv, "pr", "nw", "lh", apiv1.PurposeEnroll, deviceKey, "hash", now.Unix(), "nonce")
	if err := VerifyHost(deviceKey, "pr", "nw", "lh", apiv1.PurposeEnroll, "hash", now.Unix(), "nonce", sig, now, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := VerifyHost(deviceKey, "pr", "nw", "lh", apiv1.PurposeEnroll, "other", now.Unix(), "nonce", sig, now, time.Minute); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("different invite hash accepted: %v", err)
	}
}

func TestNonceIsRandom(t *testing.T) {
	a, err := NewNonce()
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewNonce()
	if err != nil {
		t.Fatal(err)
	}
	if a == "" || a == b {
		t.Fatal("nonces are not random")
	}
}
