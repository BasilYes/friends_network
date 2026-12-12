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
		ControlPlanePublicKey: "cp-key", InviteEncryptionPublicKey: "invite-key",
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

func TestHostAuthAndCacheRoundTrip(t *testing.T) {
	auth := HostAuth{
		APIVersion: Version, ProviderID: "pr", NetworkID: "nw", LighthouseID: "lh",
		DeviceKey: "dev", Purpose: PurposeEnroll, InviteHash: "hash",
		Timestamp: 10, Nonce: "n", Signature: "s",
	}
	b, err := json.Marshal(auth)
	if err != nil {
		t.Fatal(err)
	}
	var out HostAuth
	if err := DecodeStrictBytes(b, &out); err != nil {
		t.Fatal(err)
	}
	if out.Purpose != PurposeEnroll || out.InviteHash != "hash" {
		t.Fatalf("bad auth: %+v", out)
	}
	env := StateEnvelope{ProviderID: "pr", NetworkID: "nw", HostID: "h", DeviceKey: "d",
		Revision: 3, StateID: "id", EphemeralPublicKey: "e", Nonce: "n", Ciphertext: "c", Signature: "s"}
	up := CacheUpdate{Revision: 3, Mode: CacheModeDelta,
		HostsPut:      []HostEntry{{DeviceKey: "d", HostID: "h", Revision: 3, StateID: "id", Envelope: env}},
		HostsDelete:   []string{"gone"},
		InvitesPut:    []InviteRecord{{TokenHash: "hash", ExpiresAt: time.Unix(9, 0).UTC()}},
		InvitesDelete: []string{"old"},
		Observed:      []HostObservation{{DeviceKey: "d", HostID: "h", Revision: 3, SeenAt: time.Unix(9, 0).UTC()}},
	}
	b, err = json.Marshal(up)
	if err != nil {
		t.Fatal(err)
	}
	var got CacheUpdate
	if err := DecodeStrictBytes(b, &got); err != nil {
		t.Fatal(err)
	}
	if got.HostsPut[0].Envelope.HostID != "h" || len(got.Observed) != 1 {
		t.Fatalf("bad update: %+v", got)
	}
	if err := DecodeStrictBytes([]byte(`{"revision":1,"mode":"delta","hosts_put":[{"device_key":"d","extra":1}]}`), &got); err == nil {
		t.Fatal("accepted an unknown cache field")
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

func TestErrorResponseError(t *testing.T) {
	e := APIError(CodeNotFound, "host revoked")
	if e.Code != CodeNotFound || e.Message != "host revoked" {
		t.Fatalf("bad error: %+v", e)
	}
	if got, want := e.Error(), "not_found: host revoked"; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
	inc := Incompatible("0")
	if got := inc.Error(); !strings.Contains(got, CodeIncompatibleVersion+": ") || !strings.Contains(got, Version) {
		t.Fatalf("Incompatible().Error() = %q", got)
	}
}

func TestStateTopLevelFieldsAreFrozen(t *testing.T) {
	// Provider state must stay free of device-local fields: no paths, TUN
	// devices, listen ports, firewall rules, DNS, unsafe routes or hooks
	// (see AGENTS.md). This test fails whenever a new top-level key appears
	// in the State JSON. Adding a legitimate provider-owned field requires
	// consciously extending the allowlists below; adding a device-local one
	// (tun_dev, listen_port, config_path, ...) must be rejected outright.
	in := State{
		APIVersion:              Version,
		ProviderID:              "pr_1",
		ProviderName:            "Alice",
		NetworkID:               "nw_1",
		NetworkName:             "family",
		ControlPlaneFingerprint: "sha256:abc",
		ControlPlanePublicKey:   "cp-key",
		AllowedCIDRs:            []string{"fd12::/64", "10.1.2.0/24"},
		GroupsCatalog:           []string{"admin", "friends"},
		Membership: Membership{
			HostID:          "host_1",
			DeviceID:        "dev_1",
			HostName:        "alice-laptop",
			OverlayIPs:      []string{"fd12::5/64"},
			Groups:          []string{"admin"},
			CertPEM:         "pem",
			CABundlePEM:     []string{"ca"},
			Blocklist:       []string{"ff"},
			CertFingerprint: "fp",
			NotBefore:       time.Unix(50, 0).UTC(),
			NotAfter:        time.Unix(100, 0).UTC(),
		},
		Lighthouses:       []Lighthouse{{ID: "lh_1", OverlayIPs: []string{"fd12::1/64"}, Underlay: "lh:4242"}},
		TransferEndpoints: []TransferEndpoint{{LighthouseID: "lh_1", Address: "lh:20001"}},
		Hosts:             []string{"alice-laptop", "desktop"},
		Revision:          42,
	}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	wantTop := map[string]bool{
		"api_version": true, "provider_id": true, "provider_name": true,
		"network_id": true, "network_name": true,
		"control_plane_fingerprint": true, "control_plane_public_key": true,
		"allowed_cidrs": true, "groups_catalog": true, "membership": true,
		"lighthouses": true, "transfer_endpoints": true, "hosts": true, "revision": true,
	}
	got := map[string]bool{}
	for k := range doc {
		got[k] = true
	}
	for k := range wantTop {
		if !got[k] {
			t.Fatalf("field %q disappeared from the State JSON; update the allowlist only if the removal was intended", k)
		}
	}
	for k := range got {
		if !wantTop[k] {
			t.Fatalf("new top-level State field %q: provider state must not gain device-local fields (paths, TUN, listen port, DNS, unsafe routes, hooks, firewall)", k)
		}
	}

	var mem map[string]json.RawMessage
	if err := json.Unmarshal(doc["membership"], &mem); err != nil {
		t.Fatal(err)
	}
	wantMembership := map[string]bool{
		"host_id": true, "device_id": true, "host_name": true, "overlay_ips": true,
		"groups": true, "cert_pem": true, "ca_bundle_pem": true, "blocklist": true,
		"cert_fingerprint": true, "not_after": true, "not_before": true,
	}
	if len(mem) != len(wantMembership) {
		t.Fatalf("membership gained or lost fields: %v", keys(mem))
	}
	for k := range wantMembership {
		if _, ok := mem[k]; !ok {
			t.Fatalf("membership field %q disappeared", k)
		}
	}
	for k := range mem {
		if !wantMembership[k] {
			t.Fatalf("new membership field %q: device-local fields do not belong in provider state", k)
		}
	}
}

func keys(m map[string]json.RawMessage) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
