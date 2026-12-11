package pki

import (
	"bytes"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
)

func timeNow() time.Time { return time.Now().Add(-time.Minute) }

func x25519Pair(t *testing.T) (pub, priv []byte) {
	t.Helper()
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k.PublicKey().Bytes(), k.Bytes()
}

func TestSealAndOpen(t *testing.T) {
	pub, priv := x25519Pair(t)
	aad := []byte("metadata")
	box, err := SealTo(pub, []byte("secret"), aad)
	if err != nil {
		t.Fatal(err)
	}
	got, err := OpenBox(priv, box, aad)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "secret" {
		t.Fatalf("got %q", got)
	}
	if _, err := OpenBox(priv, box, []byte("other")); err == nil {
		t.Fatal("tampered associated data accepted")
	}
	bad := box
	bad.Ciphertext = box.Ciphertext[:len(box.Ciphertext)-4] + "AAAA"
	if _, err := OpenBox(priv, bad, aad); err == nil {
		t.Fatal("tampered ciphertext accepted")
	}
	_, wrong := x25519Pair(t)
	if _, err := OpenBox(wrong, box, aad); err == nil {
		t.Fatal("wrong recipient key accepted")
	}
}

func TestParseX25519PublicKey(t *testing.T) {
	pub, _ := x25519Pair(t)
	got, err := ParseX25519PublicKey(base64.StdEncoding.EncodeToString(pub))
	if err != nil || !bytes.Equal(got, pub) {
		t.Fatalf("parse x25519 key: got %x err %v", got, err)
	}
	if _, err := ParseX25519PublicKey("not-base64!"); err == nil {
		t.Fatal("invalid base64 accepted")
	}
	if _, err := ParseX25519PublicKey(base64.StdEncoding.EncodeToString(make([]byte, SealedKeySize-1))); err == nil {
		t.Fatal("short key accepted")
	}
}

func TestStateIDIsCiphertextHash(t *testing.T) {
	if StateID("abc") != StateID("abc") || StateID("abc") == StateID("abd") {
		t.Fatal("state ID is not a stable ciphertext hash")
	}
}

func TestControlPlaneSigningRoundTrip(t *testing.T) {
	master, _ := NewMasterKey()
	cp, err := NewControlPlane("alice", master, timeNow(), timeNow().AddDate(1, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	msg := []byte("FNHOST1")
	sig, err := cp.Sign(msg)
	if err != nil {
		t.Fatal(err)
	}
	if !ed25519.Verify(cp.PublicKey, msg, sig) {
		t.Fatal("signature did not verify with the published key")
	}
	pub, err := ParseEd25519PublicKey(cp.SigningPublicKey())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(pub, cp.PublicKey) {
		t.Fatal("published signing key does not match")
	}
	unlocked, err := UnlockControlPlane(cp.CertPEM, cp.KeyEnc, master)
	if err != nil {
		t.Fatal(err)
	}
	if !ed25519.Verify(unlocked.PublicKey, msg, sig) {
		t.Fatal("unlocked control plane has a different key")
	}
}

func TestStateEnvelopeCanonicalBindsMetadata(t *testing.T) {
	base := apiv1.StateEnvelope{ProviderID: "pr", NetworkID: "nw", HostID: "h", DeviceKey: "d", Revision: 1, StateID: "id", EphemeralPublicKey: "e", Nonce: "n", Ciphertext: "c"}
	other := base
	other.HostID = "other"
	if StateEnvelopeCanonical(base) == StateEnvelopeCanonical(other) {
		t.Fatal("canonical bytes do not bind host ID")
	}
}
