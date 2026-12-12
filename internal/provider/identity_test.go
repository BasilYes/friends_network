package provider

import (
	"context"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/ids"
	"github.com/basilyes/friends_network/internal/pki"
)

func TestIdentityReturnsCurrentPin(t *testing.T) {
	svc := newTestService(t)
	fp, created := svc.Identity()
	if fp != svc.ControlPlane().Fingerprint {
		t.Fatalf("Identity() fingerprint = %q, want %q", fp, svc.ControlPlane().Fingerprint)
	}
	if !strings.HasPrefix(fp, "sha256:") {
		t.Fatalf("Identity() fingerprint %q is not a sha256 pin", fp)
	}
	if !created.Equal(svc.Provider().CreatedAt) {
		t.Fatalf("Identity() creation time = %v, want %v", created, svc.Provider().CreatedAt)
	}
}

func TestRotateControlPlane(t *testing.T) {
	dir := t.TempDir()
	if _, err := Init(context.Background(), InitOptions{Dir: dir, ProviderName: "Alice",
		AdminPassword: "password123", AdminAddr: "127.0.0.1:0"}); err != nil {
		t.Fatal(err)
	}
	svc, err := Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	ctx := context.Background()

	oldFP, oldCreated := svc.Identity()
	oldSign := svc.ControlPlane().SigningPublicKey()
	oldPub, err := pki.ParseEd25519PublicKey(oldSign)
	if err != nil {
		t.Fatal(err)
	}

	n, err := svc.CreateNetwork(ctx, "family", nil)
	if err != nil {
		t.Fatal(err)
	}
	// One invite consumed by a real enrollment and one still unused but
	// carrying its per-invite key material.
	usedTok, _ := newStoreInvite(t, svc, n.ID, time.Now().Add(time.Hour))
	st, devKey := mustEnroll(t, svc, n.ID, usedTok)

	unusedTok, err := ids.Token()
	if err != nil {
		t.Fatal(err)
	}
	encPriv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	enc, err := pki.Encrypt(svc.master, encPriv.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	unused := Invite{ID: newID("inv"), NetworkID: n.ID, TokenHash: ids.HashToken(unusedTok),
		ExpiresAt: time.Now().Add(time.Hour), CreatedAt: time.Now(),
		EncryptedPrivateKey: enc, EncryptionPublicKey: base64.StdEncoding.EncodeToString(encPriv.PublicKey().Bytes()),
		LighthouseID: "lh_ghost"}
	if err := svc.store.CreateInvite(ctx, unused); err != nil {
		t.Fatal(err)
	}

	newFP, err := svc.RotateControlPlane(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if newFP == oldFP || !strings.HasPrefix(newFP, "sha256:") {
		t.Fatalf("fingerprint did not change: %q -> %q", oldFP, newFP)
	}
	if fp, created := svc.Identity(); fp != newFP || !created.Equal(oldCreated) {
		t.Fatalf("Identity() = (%q, %v), want (%q, %v)", fp, created, newFP, oldCreated)
	}
	newSign := svc.ControlPlane().SigningPublicKey()
	if newSign == oldSign {
		t.Fatal("signing public key did not change")
	}

	// Every unused invite is revoked and stripped of its key; used invites
	// are untouched.
	gotUnused, err := svc.store.GetInviteByID(ctx, unused.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotUnused.RevokedAt == nil {
		t.Fatal("unused invite was not revoked by rotation")
	}
	if len(gotUnused.EncryptedPrivateKey) != 0 || gotUnused.EncryptionPublicKey != "" {
		t.Fatalf("revoked invite kept key material: %+v", gotUnused)
	}
	gotUsed, err := svc.store.GetInviteByHash(ctx, ids.HashToken(usedTok))
	if err != nil {
		t.Fatal(err)
	}
	if gotUsed.RevokedAt != nil || gotUsed.UsedAt == nil {
		t.Fatalf("used invite was disturbed by rotation: %+v", gotUsed)
	}

	// Rotation is audited.
	entries, err := svc.store.ListAudit(ctx, 50)
	if err != nil {
		t.Fatal(err)
	}
	rotated := false
	for _, a := range entries {
		if a.Action == "identity.rotate" {
			rotated = true
		}
	}
	if !rotated {
		t.Fatal("rotation was not audited")
	}

	// A host entry signed after rotation verifies against the NEW signing
	// key and no longer against the old one.
	host, err := svc.store.GetHost(ctx, st.Membership.HostID)
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := svc.store.GetNetwork(ctx, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := svc.buildHostEntry(ctx, fresh, host, devKey)
	if err != nil {
		t.Fatal(err)
	}
	sig, err := base64.StdEncoding.DecodeString(entry.Envelope.Signature)
	if err != nil {
		t.Fatal(err)
	}
	newPub, err := pki.ParseEd25519PublicKey(newSign)
	if err != nil {
		t.Fatal(err)
	}
	canonical := []byte(pki.StateEnvelopeCanonical(entry.Envelope))
	if !ed25519.Verify(newPub, canonical, sig) {
		t.Fatal("entry signed after rotation does not verify against the new key")
	}
	if ed25519.Verify(oldPub, canonical, sig) {
		t.Fatal("entry signed after rotation still verifies against the old key")
	}

	// The rotated identity persists across a reopen.
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if fp, _ := reopened.Identity(); fp != newFP {
		t.Fatalf("reopened provider pin = %q, want %q", fp, newFP)
	}
	if reopened.ControlPlane().SigningPublicKey() != newSign {
		t.Fatal("reopened provider signing key does not match the rotated key")
	}
}
