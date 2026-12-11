package agent

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/pki"
)

func makeEntry(t *testing.T) (*LighthouseClient, *apiv1.HostEntry) {
	t.Helper()
	master, _ := pki.NewMasterKey()
	cp, err := pki.NewControlPlane("alice", master, time.Now().Add(-time.Minute), time.Now().AddDate(1, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	devPub, devPriv, _ := ed25519.GenerateKey(rand.Reader)
	devKey := base64.StdEncoding.EncodeToString(devPub)
	nebPub, nebPriv, _ := pki.GenerateNebulaKey()
	state := apiv1.State{APIVersion: apiv1.Version, ProviderID: "pr", NetworkID: "nw",
		ControlPlanePublicKey: cp.SigningPublicKey()}
	plain, _ := json.Marshal(state)
	aad := pki.StateEnvelopeAAD("pr", "nw", "host", devKey, 7)
	box, err := pki.SealTo(nebPub, plain, aad)
	if err != nil {
		t.Fatal(err)
	}
	env := apiv1.StateEnvelope{ProviderID: "pr", NetworkID: "nw", HostID: "host", DeviceKey: devKey,
		Revision: 7, StateID: pki.StateID(box.Ciphertext), EphemeralPublicKey: box.EphemeralPublicKey,
		Nonce: box.Nonce, Ciphertext: box.Ciphertext}
	sig, err := cp.Sign([]byte(pki.StateEnvelopeCanonical(env)))
	if err != nil {
		t.Fatal(err)
	}
	env.Signature = base64.StdEncoding.EncodeToString(sig)
	entry := &apiv1.HostEntry{DeviceKey: devKey, HostID: "host", Revision: 7, StateID: env.StateID,
		IssuedAt: time.Now(), Envelope: env}
	client := &LighthouseClient{ProviderID: "pr", NetworkID: "nw", ControlPlanePublicKey: cp.SigningPublicKey(),
		DeviceKey: devPriv, NebulaPrivateKey: nebPriv}
	return client, entry
}

func TestOpenEntryVerifiesSignatureAndBinding(t *testing.T) {
	client, entry := makeEntry(t)
	pin := client.ControlPlanePublicKey
	state, err := client.openEntry(entry)
	if err != nil {
		t.Fatal(err)
	}
	if state.ProviderID != "pr" {
		t.Fatalf("state: %+v", state)
	}
	// Unknown signer.
	otherMaster, _ := pki.NewMasterKey()
	other, err := pki.NewControlPlane("mallory", otherMaster, time.Now().Add(-time.Minute), time.Now().AddDate(1, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	client.ControlPlanePublicKey = other.SigningPublicKey()
	if _, err := client.openEntry(entry); err == nil {
		t.Fatal("accepted state signed by an unknown key")
	}
	client.ControlPlanePublicKey = pin
	// Wrong device key.
	bad := *entry
	bad.DeviceKey = "different"
	if _, err := client.openEntry(&bad); err == nil {
		t.Fatal("accepted a misbound device key")
	}
	// Tampered ciphertext.
	bad = *entry
	bad.Envelope = entry.Envelope
	bad.Envelope.Ciphertext = entry.Envelope.Ciphertext[:len(entry.Envelope.Ciphertext)-4] + "AAAA"
	bad.StateID = pki.StateID(bad.Envelope.Ciphertext)
	bad.Envelope.StateID = bad.StateID
	if _, err := client.openEntry(&bad); err == nil {
		t.Fatal("accepted tampered ciphertext")
	}
}
