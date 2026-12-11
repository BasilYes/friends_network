package provider

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/ids"
	"github.com/basilyes/friends_network/internal/pki"
)

func TestHostEntryIsStableForUnchangedRevision(t *testing.T) {
	dir := t.TempDir()
	if _, err := Init(context.Background(), InitOptions{Dir: dir, ProviderName: "Alice",
		AdminPassword: "password123", AdminAddr: "127.0.0.1:0"}); err != nil {
		t.Fatal(err)
	}
	s, err := Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	n, err := s.CreateNetwork(context.Background(), "family", nil)
	if err != nil {
		t.Fatal(err)
	}
	tok, _ := ids.Token()
	inv := Invite{ID: ids.New("inv"), NetworkID: n.ID, TokenHash: ids.HashToken(tok),
		ExpiresAt: time.Now().Add(time.Hour), CreatedAt: time.Now(), LighthouseID: "lh"}
	if err := s.store.CreateInvite(context.Background(), inv); err != nil {
		t.Fatal(err)
	}
	devPub, devPriv, _ := ed25519.GenerateKey(rand.Reader)
	nebPub, _, _ := pki.GenerateNebulaKey()
	state, err := s.Enroll(context.Background(), apiv1.EnrollmentRequest{
		APIVersion: apiv1.Version, NetworkID: n.ID, Token: tok,
		Device: apiv1.DeviceInfo{Name: "laptop"}, NebulaPublicKey: pki.NebulaPublicPEM(nebPub),
		DevicePublicKey: base64.StdEncoding.EncodeToString(devPub),
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = devPriv
	host, err := s.store.GetHost(context.Background(), state.Membership.HostID)
	if err != nil {
		t.Fatal(err)
	}
	n, _ = s.store.GetNetwork(context.Background(), n.ID)
	dev, err := s.store.GetDeviceByID(context.Background(), host.DeviceID)
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.buildHostEntry(context.Background(), n, host, dev.APIPubKey)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.buildHostEntry(context.Background(), n, host, dev.APIPubKey)
	if err != nil {
		t.Fatal(err)
	}
	if a.StateID != b.StateID || a.Envelope.Ciphertext != b.Envelope.Ciphertext {
		t.Fatal("unchanged revision produced a different entry")
	}
}
