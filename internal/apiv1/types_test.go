package apiv1

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestStateJSONRoundTrip(t *testing.T) {
	in := State{
		APIVersion:              Version,
		ProviderID:              "pr_1",
		ProviderName:            "Alice",
		NetworkID:               "nw_1",
		NetworkName:             "family",
		ControlPlaneFingerprint: "sha256:abc",
		AllowedCIDRs:            []string{"fd12::/64", "10.1.2.0/24"},
		GroupsCatalog:           []string{"admin", "friends"},
		Membership: Membership{
			HostID:          "host_1",
			DeviceID:        "dev_1",
			HostName:        "alice-laptop",
			OverlayIPs:      []string{"fd12::5/64", "10.1.2.5/24"},
			Groups:          []string{"admin"},
			CertPEM:         "pem",
			CABundlePEM:     []string{"ca"},
			Blocklist:       []string{"ff"},
			CertFingerprint: "ff",
			NotAfter:        time.Unix(100, 0).UTC(),
		},
		Lighthouses:       []Lighthouse{{ID: "lh_1", OverlayIPs: []string{"fd12::1/64"}, Underlay: "lh:4242"}},
		TransferEndpoints: []TransferEndpoint{{LighthouseID: "lh_1", Address: "lh:20001"}},
		Revision:          42,
	}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out State
	if err := DecodeStrictBytes(b, &out); err != nil {
		t.Fatal(err)
	}
	if out.Membership.HostName != "alice-laptop" || out.Revision != 42 {
		t.Fatalf("round trip lost data: %+v", out)
	}
}

func TestDecodeStrictRejectsUnknownFields(t *testing.T) {
	var st State
	err := DecodeStrictBytes([]byte(`{"api_version":"1","revision":1,"firewall":{"inbound":[]}}`), &st)
	if err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("expected unknown field error, got %v", err)
	}
}

func TestInviteRoundTrip(t *testing.T) {
	in := Invite{
		APIVersion: Version, Token: "tok", ProviderID: "pr", ProviderName: "A",
		NetworkID: "nw", NetworkName: "n", ControlPlaneFingerprint: "cp",
		CAFingerprint: "ca", TransferEndpoints: []TransferEndpoint{{LighthouseID: "lh", Address: "h:1"}},
		ExpiresAt: time.Unix(5, 0).UTC(),
	}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out Invite
	if err := DecodeStrictBytes(b, &out); err != nil {
		t.Fatal(err)
	}
	if out.TransferEndpoints[0].Address != "h:1" {
		t.Fatalf("bad invite: %+v", out)
	}
}

func TestDecodeStrictRejectsTrailingData(t *testing.T) {
	var st State
	if err := DecodeStrictBytes([]byte(`{"api_version":"1"}{"x":1}`), &st); err == nil {
		t.Fatal("expected trailing data error")
	}
}

func TestIncompatibleError(t *testing.T) {
	e := Incompatible("0")
	if e.Code != CodeIncompatibleVersion || e.SupportedVersion != Version {
		t.Fatalf("bad error: %+v", e)
	}
	if !strings.Contains(e.Message, Version) {
		t.Fatalf("message does not name supported version: %s", e.Message)
	}
}
