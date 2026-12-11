package invite

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
)

func jsonMarshal(v any) ([]byte, error) { return json.Marshal(v) }

func sample() apiv1.Invite {
	return apiv1.Invite{
		APIVersion: apiv1.Version, Token: "token", ProviderID: "pr_1", ProviderName: "Alice",
		NetworkID: "nw_1", NetworkName: "family", ControlPlaneFingerprint: "sha256:cp",
		ControlPlanePublicKey: "cp-key", InviteEncryptionPublicKey: "invite-key", CAFingerprint: "ca",
		TransferEndpoints: []apiv1.TransferEndpoint{{LighthouseID: "lh_1", Address: "lh.example:20001"}},
		ExpiresAt:         time.Now().Add(time.Hour).UTC(),
	}
}

func TestRoundTrip(t *testing.T) {
	inv := sample()
	link, err := Encode(inv)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Parse(link, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got.ProviderID != inv.ProviderID || got.TransferEndpoints[0].Address != "lh.example:20001" {
		t.Fatalf("bad parse: %+v", got)
	}
}

func TestExpired(t *testing.T) {
	inv := sample()
	inv.ExpiresAt = time.Now().Add(-time.Minute)
	link, _ := Encode(inv)
	if _, err := Parse(link, time.Now()); err == nil {
		t.Fatal("expired invite accepted")
	}
}

func TestMalformed(t *testing.T) {
	for _, link := range []string{"", "not-base64", "friendsnet://join#aGVsbG8"} {
		if _, err := Parse(link, time.Now()); err == nil {
			t.Fatalf("accepted malformed invite %q", link)
		}
	}
}

func TestMissingEndpoint(t *testing.T) {
	inv := sample()
	inv.TransferEndpoints = nil
	link, _ := Encode(inv)
	if _, err := Parse(link, time.Now()); err == nil {
		t.Fatal("accepted invite without endpoints")
	}
}
