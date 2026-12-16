package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/agentconfig"
	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/invite"
)

func lighthouseIPs(dual bool) []string {
	if dual {
		return []string{"fd12:3456:789a::1/128", "10.73.14.1/32"}
	}
	return []string{"fd12:3456:789a::1/128"}
}

func testState(provider, network string, dual bool) *apiv1.State {
	ips := []string{"fd12:3456:789a::5/128"}
	cidrs := []string{"fd12:3456:789a::/64"}
	if dual {
		ips = append(ips, "10.73.14.5/32")
		cidrs = append(cidrs, "10.73.14.0/24")
	}
	return &apiv1.State{
		APIVersion: apiv1.Version, ProviderID: provider, ProviderName: "Alice",
		NetworkID: network, NetworkName: "family", ControlPlaneFingerprint: "sha256:cp",
		AllowedCIDRs: cidrs, GroupsCatalog: []string{"admin", "friends"},
		Hosts: []string{"laptop", "desktop"},
		Membership: apiv1.Membership{
			HostID: "host_1", HostName: "laptop", OverlayIPs: ips, Groups: []string{"friends"},
			CertPEM: "cert", CABundlePEM: []string{"ca"}, CertFingerprint: "fp",
			NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		},
		Lighthouses:       []apiv1.Lighthouse{{ID: "lh1", OverlayIPs: lighthouseIPs(dual), Underlay: "lh.example:4242"}},
		TransferEndpoints: []apiv1.TransferEndpoint{{LighthouseID: "lh1", Address: "lh.example:20001"}},
		Revision:          2,
	}
}

func TestRenderDualStackAndLighthouse(t *testing.T) {
	dir := t.TempDir()
	m := &agentconfig.Membership{Key: "p-n", TUN: "fn0", Service: "friendsnet-nebula@p-n.service"}
	st := testState("p", "n", true)
	cfg, err := RenderConfig(st, m, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"dev: fn0", "port: 0", `"fd12:3456:789a::1": ["lh.example:4242"]`, `"10.73.14.1": ["lh.example:4242"]`, "am_lighthouse: false", "inbound_action: drop"} {
		if !strings.Contains(cfg, want) {
			t.Fatalf("config missing %q:\n%s", want, cfg)
		}
	}
}

func TestRenderIPv6Only(t *testing.T) {
	m := &agentconfig.Membership{TUN: "fn1"}
	cfg, err := RenderConfig(testState("p", "n", false), m, "/x", nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(cfg, "10.73.14.1") {
		t.Fatal("IPv4 lighthouse leaked into IPv6-only config")
	}
}

func TestExposureIsolationAndRules(t *testing.T) {
	dir := t.TempDir()
	ex := []agentconfig.ExposeEntry{
		{Network: "family", Service: "ssh", Port: 22, Proto: "tcp", Allow: []string{"admin"}},
		{Network: "lab", Service: "grafana", Port: 3000, Proto: "tcp", Allow: []string{"friends"}},
	}
	stA := testState("a", "na", true)
	stB := testState("b", "nb", true)
	stB.NetworkName = "lab"
	ra := ExposureForState(&agentconfig.Exposure{Expose: ex}, stA)
	rb := ExposureForState(&agentconfig.Exposure{Expose: ex}, stB)
	cfgA, _ := RenderConfig(stA, &agentconfig.Membership{TUN: "fn0"}, dir, ra)
	cfgB, _ := RenderConfig(stB, &agentconfig.Membership{TUN: "fn1"}, dir, rb)
	if !strings.Contains(cfgA, "port: 22") || strings.Contains(cfgA, "port: 3000") {
		t.Fatalf("network A rules wrong:\n%s", cfgA)
	}
	if !strings.Contains(cfgB, "port: 3000") || strings.Contains(cfgB, "port: 22") {
		t.Fatalf("network B rules wrong:\n%s", cfgB)
	}
}

func TestExposureValidation(t *testing.T) {
	st := testState("p", "n", true)
	for _, e := range []agentconfig.Exposure{
		{Expose: []agentconfig.ExposeEntry{{Network: "family", Port: 22, Allow: []string{"nope"}}}},
		{Expose: []agentconfig.ExposeEntry{{Network: "family", Port: 22, Allow: []string{"host:unknown"}}}},
	} {
		if err := ValidateExposure(&e, st, agentconfig.Guardrails{}); err == nil {
			t.Fatalf("accepted invalid exposure %+v", e)
		}
	}
	denied := agentconfig.Guardrails{DeniedPorts: []int{22}}
	if err := ValidateExposure(&agentconfig.Exposure{Expose: []agentconfig.ExposeEntry{{Network: "family", Port: 22, Allow: []string{"admin"}}}}, st, denied); err == nil {
		t.Fatal("accepted a denied port")
	}
	allowed := agentconfig.Guardrails{AllowedPorts: []int{22}}
	if err := ValidateExposure(&agentconfig.Exposure{Expose: []agentconfig.ExposeEntry{{Network: "family", Port: 3000, Allow: []string{"admin"}}}}, st, allowed); err == nil {
		t.Fatal("accepted a port outside the allow list")
	}
	if err := ValidateExposure(&agentconfig.Exposure{Expose: []agentconfig.ExposeEntry{{Network: "family", Port: 22, Allow: []string{"admin"}, Proto: "tcp"}}}, st, agentconfig.Guardrails{}); err != nil {
		t.Fatal(err)
	}
}

func TestConflictDetection(t *testing.T) {
	candidate := []netip.Prefix{netip.MustParsePrefix("10.1.2.0/24"), netip.MustParsePrefix("fd00::/64")}
	others := map[string][]netip.Prefix{"bob/lab": {netip.MustParsePrefix("10.1.0.0/16")}}
	local := []netip.Prefix{netip.MustParsePrefix("fd00::/48")}
	c := DetectConflicts(candidate, others, local)
	if len(c) != 2 {
		t.Fatalf("conflicts = %+v", c)
	}
	// Transfer endpoints are not overlay routes; a non-overlapping candidate
	// has no conflicts.
	if c := DetectConflicts([]netip.Prefix{netip.MustParsePrefix("10.9.0.0/24")}, others, local); len(c) != 0 {
		t.Fatalf("unexpected conflicts: %+v", c)
	}
}

func TestNeedsRenewal(t *testing.T) {
	now := time.Now()
	start := now.Add(-10 * 24 * time.Hour)
	end := now.Add(80 * 24 * time.Hour)
	if NeedsRenewal(start, end, now) {
		t.Fatal("renewed too early")
	}
	if !NeedsRenewal(start, now.Add(10*24*time.Hour), now) {
		t.Fatal("did not renew below half lifetime")
	}
}

func TestInvalidStateRejected(t *testing.T) {
	st := testState("p", "n", true)
	st.Lighthouses[0].OverlayIPs = []string{"192.0.2.1/32"}
	if err := ValidateState(st, "p", "n"); err == nil {
		t.Fatal("accepted out-of-prefix lighthouse address")
	}
	bad := []byte(`{"api_version":"1","provider_id":"p","network_id":"n","membership":{"host_name":"x"},"firewall":{"inbound":[]}}`)
	var s apiv1.State
	if err := apiv1.DecodeStrictBytes(bad, &s); err == nil {
		t.Fatal("accepted provider-supplied firewall field")
	}
}

func TestAtomicApplyRollsBack(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st := testState("p", "n", true)
	key := agentconfig.MembershipKey("p", "n")
	if _, err := a.Keys.MembershipKey(key); err != nil {
		t.Fatal(err)
	}
	m := &agentconfig.Membership{Key: key, ProviderID: "p", NetworkID: "n", NetworkName: "family", TUN: "fn0", Service: "svc"}
	dir := a.MembershipDir(*m)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	oldConfig := filepath.Join(dir, "config.yml")
	if err := os.WriteFile(oldConfig, []byte("old-config"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.RunConfigTest = func(string) error { return errors.New("bad config") }
	a.RunCommand = func(string, ...string) error { return nil }
	a.RunStatus = func(string) (string, error) { return "active", nil }
	providerRec := agentconfig.Provider{ID: "p", NetworkID: "n"}
	if err := a.Apply(context.Background(), providerRec, m, st); err == nil {
		t.Fatal("expected validation failure")
	}
	got, _ := os.ReadFile(oldConfig)
	if string(got) != "old-config" {
		t.Fatalf("old config replaced after failure: %q", got)
	}
	a.RunConfigTest = func(string) error { return nil }
	if err := a.Apply(context.Background(), providerRec, m, st); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(oldConfig)
	if !strings.Contains(string(got), "dev: fn0") {
		t.Fatalf("new config not applied:\n%s", got)
	}
	if m.Revision != st.Revision || m.CertFingerprint != st.Membership.CertFingerprint {
		t.Fatalf("membership not updated: %+v", m)
	}
}

func TestAddressChangeRestarts(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	key := agentconfig.MembershipKey("p", "n")
	if _, err := a.Keys.MembershipKey(key); err != nil {
		t.Fatal(err)
	}
	m := &agentconfig.Membership{
		Key: key, ProviderID: "p", NetworkID: "n", NetworkName: "family",
		TUN: "fn0", Service: "svc", Revision: 2,
		OverlayIPs: []string{"fd12:3456:789a::5/128", "10.73.14.5/32"},
	}
	st := testState("p", "n", true)
	st.Revision = 3
	// Same address families, different addresses: this must restart, not
	// hot-reload the running instance.
	st.Membership.OverlayIPs = []string{"fd12:3456:789a::6/128", "10.73.14.6/32"}
	var commands []string
	a.RunConfigTest = func(string) error { return nil }
	a.RunCommand = func(cmd string, _ ...string) error {
		commands = append(commands, cmd)
		return nil
	}
	a.RunStatus = func(string) (string, error) { return "active", nil }
	if err := a.Apply(context.Background(), agentconfig.Provider{ID: "p", NetworkID: "n"}, m, st); err != nil {
		t.Fatal(err)
	}
	if len(commands) < 2 || commands[0] != "systemctl enable --now svc" || commands[1] != "systemctl restart svc" {
		t.Fatalf("address change did not enable then restart: %v", commands)
	}
}

func TestApplyEnableFailureRollsBack(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	key := agentconfig.MembershipKey("p", "n")
	if _, err := a.Keys.MembershipKey(key); err != nil {
		t.Fatal(err)
	}
	m := &agentconfig.Membership{Key: key, ProviderID: "p", NetworkID: "n", NetworkName: "family",
		TUN: "fn0", Service: "svc", Revision: 2,
		OverlayIPs: []string{"fd12:3456:789a::5/128", "10.73.14.5/32"}}
	st := testState("p", "n", true)
	st.Revision = 3
	dir := a.MembershipDir(*m)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	oldConfig := filepath.Join(dir, "config.yml")
	if err := os.WriteFile(oldConfig, []byte("old-config"), 0o600); err != nil {
		t.Fatal(err)
	}
	var commands []string
	a.RunConfigTest = func(string) error { return nil }
	a.RunCommand = func(cmd string, _ ...string) error {
		commands = append(commands, cmd)
		if cmd == "systemctl enable --now svc" {
			return errors.New("enable failed")
		}
		return nil
	}
	a.RunStatus = func(string) (string, error) { return "active", nil }
	err = a.Apply(context.Background(), agentconfig.Provider{ID: "p", NetworkID: "n"}, m, st)
	if err == nil || !strings.Contains(err.Error(), "enable failed") {
		t.Fatalf("enable failure accepted: %v", err)
	}
	got, err := os.ReadFile(oldConfig)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "old-config" {
		t.Fatalf("old config not restored after enable failure: %q", got)
	}
	if m.Revision != 2 {
		t.Fatalf("failed enable advanced revision: %d", m.Revision)
	}
	if len(commands) != 2 || commands[0] != "systemctl enable --now svc" || commands[1] != "systemctl restart svc" {
		t.Fatalf("enable failure commands = %v, want enable then rollback restart", commands)
	}
}

func TestAddressRenewalWithoutChangeReloads(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	key := agentconfig.MembershipKey("p", "n")
	if _, err := a.Keys.MembershipKey(key); err != nil {
		t.Fatal(err)
	}
	m := &agentconfig.Membership{
		Key: key, ProviderID: "p", NetworkID: "n", NetworkName: "family",
		TUN: "fn0", Service: "svc", Revision: 2,
		OverlayIPs: []string{"fd12:3456:789a::5/128", "10.73.14.5/32"},
	}
	st := testState("p", "n", true)
	st.Revision = 3
	var commands []string
	a.RunConfigTest = func(string) error { return nil }
	a.RunCommand = func(cmd string, _ ...string) error {
		commands = append(commands, cmd)
		return nil
	}
	a.RunStatus = func(string) (string, error) { return "active", nil }
	if err := a.Apply(context.Background(), agentconfig.Provider{ID: "p", NetworkID: "n"}, m, st); err != nil {
		t.Fatal(err)
	}
	if len(commands) < 2 || commands[0] != "systemctl enable --now svc" || commands[1] != "systemctl reload-or-restart svc" {
		t.Fatalf("unchanged addresses should enable then reload: %v", commands)
	}
}

func TestAtomicApplyRollsBackOnHealthFailure(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st := testState("p", "n", true)
	key := agentconfig.MembershipKey("p", "n")
	if _, err := a.Keys.MembershipKey(key); err != nil {
		t.Fatal(err)
	}
	m := &agentconfig.Membership{Key: key, ProviderID: "p", NetworkID: "n", NetworkName: "family", TUN: "fn0", Service: "svc"}
	dir := a.MembershipDir(*m)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	oldConfig := filepath.Join(dir, "config.yml")
	if err := os.WriteFile(oldConfig, []byte("old-config"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.RunConfigTest = func(string) error { return nil }
	a.RunCommand = func(string, ...string) error { return nil }
	a.RunStatus = func(string) (string, error) { return "inactive", nil }
	providerRec := agentconfig.Provider{ID: "p", NetworkID: "n"}
	if err := a.Apply(context.Background(), providerRec, m, st); err == nil {
		t.Fatal("expected health failure")
	}
	got, _ := os.ReadFile(oldConfig)
	if string(got) != "old-config" {
		t.Fatalf("old config not restored after health failure: %q", got)
	}
	if m.Revision != 0 {
		t.Fatalf("failed apply advanced revision: %d", m.Revision)
	}
}

func TestApplyRejectsConflictingPrefix(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	key := agentconfig.MembershipKey("p", "n")
	if _, err := a.Keys.MembershipKey(key); err != nil {
		t.Fatal(err)
	}
	other := agentconfig.Membership{Key: "other", ProviderID: "q", NetworkID: "m", State: &apiv1.State{AllowedCIDRs: []string{"10.73.14.0/24"}}}
	a.Cfg.Memberships = append(a.Cfg.Memberships, other)
	m := &agentconfig.Membership{Key: key, ProviderID: "p", NetworkID: "n", TUN: "fn0", Service: "svc"}
	st := testState("p", "n", true)
	st.AllowedCIDRs = []string{"10.73.14.0/24", "fd12:3456:789a::/64"}
	a.RunConfigTest = func(string) error { return nil }
	a.RunCommand = func(string, ...string) error { return nil }
	a.RunStatus = func(string) (string, error) { return "active", nil }
	err = a.Apply(context.Background(), agentconfig.Provider{ID: "p", NetworkID: "n"}, m, st)
	if err == nil || !strings.Contains(err.Error(), "conflicts") {
		t.Fatalf("conflicting prefix accepted: %v", err)
	}
}

func TestOlderRevisionIsIgnored(t *testing.T) {
	a, _ := Open(t.TempDir())
	key := agentconfig.MembershipKey("p", "n")
	a.Keys.MembershipKey(key)
	m := &agentconfig.Membership{Key: key, ProviderID: "p", NetworkID: "n", TUN: "fn0", Revision: 5}
	st := testState("p", "n", true)
	st.Revision = 4
	a.RunConfigTest = func(string) error { return nil }
	a.RunStatus = func(string) (string, error) { return "active", nil }
	if err := a.Apply(context.Background(), agentconfig.Provider{ID: "p", NetworkID: "n"}, m, st); err != nil {
		t.Fatal(err)
	}
	if m.Revision != 5 {
		t.Fatalf("stale revision applied: %d", m.Revision)
	}
}

func TestKeyFileModes(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	key := agentconfig.MembershipKey("p", "n")
	if _, err := a.Keys.MembershipKey(key); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		filepath.Join(a.Dir, "keys", "device.key"),
		filepath.Join(a.Dir, "memberships", key, "nebula.key"),
	} {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode = %o", p, info.Mode().Perm())
		}
	}
	// Private key is never part of the enrollment material.
	pub, err := a.Keys.MembershipKey(key)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(pub, "PRIVATE") {
		t.Fatal("public key material contains a private key")
	}
}

func TestExposureYAMLRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "expose.yaml")
	if err := AddExposure(path, agentconfig.ExposeEntry{Network: "family", Service: "ssh", Port: 22, Proto: "tcp", Allow: []string{"admin"}}); err != nil {
		t.Fatal(err)
	}
	e, err := LoadExposure(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Expose) != 1 || e.Expose[0].Port != 22 {
		t.Fatalf("round trip failed: %+v", e)
	}
	n, err := RemoveExposure(path, "family", "ssh", 0)
	if err != nil || n != 1 {
		t.Fatalf("remove: %d %v", n, err)
	}
	e, _ = LoadExposure(path)
	if len(e.Expose) != 0 {
		t.Fatalf("entry left: %+v", e)
	}
}

func TestStatusReportsEveryMembership(t *testing.T) {
	a, _ := Open(t.TempDir())
	st := testState("p", "n", true)
	a.Cfg.Memberships = []agentconfig.Membership{{Key: "p-n", ProviderID: "p", NetworkID: "n", NetworkName: "family", State: st, OverlayIPs: st.Membership.OverlayIPs, Groups: st.Membership.Groups}}
	a.Cfg.Providers = []agentconfig.Provider{{ID: "p", NetworkID: "n", Name: "Alice", TransferEndpoints: st.TransferEndpoints}}
	got := a.BuildStatus()
	if len(got.Memberships) != 1 {
		t.Fatalf("status = %+v", got)
	}
	b, _ := json.Marshal(got)
	if !strings.Contains(string(b), "family") {
		t.Fatalf("status missing membership: %s", b)
	}
}

func TestStatusReportsAllProvidersAndEndpoint(t *testing.T) {
	a, _ := Open(t.TempDir())
	st := testState("p", "n", true)
	a.Cfg.Memberships = []agentconfig.Membership{{
		Key: "p-n", ProviderID: "p", NetworkID: "n", NetworkName: "family",
		State: st, OverlayIPs: st.Membership.OverlayIPs, Groups: st.Membership.Groups,
		TransferEndpoint: "lh.example:20001",
	}}
	a.Cfg.Providers = []agentconfig.Provider{
		{ID: "p", NetworkID: "n", Name: "Alice", TransferEndpoints: st.TransferEndpoints},
		{ID: "q", NetworkID: "m", Name: "Bob", TransferEndpoints: []apiv1.TransferEndpoint{{Address: "lh2.example:20002"}}},
	}
	got := a.BuildStatus()
	if len(got.Providers) != 2 {
		t.Fatalf("status lists %d providers, want 2: %+v", len(got.Providers), got.Providers)
	}
	if len(got.Memberships) != 1 || got.Memberships[0].Endpoint != "lh.example:20001" {
		t.Fatalf("status endpoint missing: %+v", got.Memberships)
	}
}

func TestHealthReportsInstanceStateAndHandshake(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := &agentconfig.Membership{Key: "p-n", Service: "friendsnet-nebula@p-n.service"}
	a.RunStatus = func(string) (string, error) { return "active", nil }
	if got := a.instanceState(context.Background(), m); got != "running" {
		t.Fatalf("instance state = %q", got)
	}
	a.RunStatus = func(string) (string, error) { return "failed", nil }
	if got := a.instanceState(context.Background(), m); got != "stopped" {
		t.Fatalf("failed instance state = %q", got)
	}
	a.RunHandshake = func(string) (bool, error) { return true, nil }
	if hs := a.observeHandshake(context.Background(), m); hs.IsZero() {
		t.Fatal("handshake observation was not reported")
	}
	a.RunHandshake = func(string) (bool, error) { return false, nil }
	if hs := a.observeHandshake(context.Background(), m); !hs.IsZero() {
		t.Fatalf("disconnected handshake produced %v", hs)
	}
}

func TestStatusWarningsAreConfigurable(t *testing.T) {
	a, _ := Open(t.TempDir())
	a.Cfg.Guardrails.ExpiryWarnDays = 1
	a.IPForwarding = func() bool { return true }
	st := testState("p", "n", true)
	a.Cfg.Memberships = []agentconfig.Membership{{Key: "p-n", ProviderID: "p", NetworkID: "n", NetworkName: "family",
		State: st, OverlayIPs: st.Membership.OverlayIPs, Groups: st.Membership.Groups,
		NotAfter: time.Now().Add(10 * 24 * time.Hour).UTC().Format(time.RFC3339)}}
	got := a.BuildStatus()
	if len(got.Warnings) != 1 || !strings.Contains(got.Warnings[0], "IP forwarding") {
		t.Fatalf("warnings = %v", got.Warnings)
	}
	if got.Memberships[0].ExpiryWarning {
		t.Fatal("certificate warned outside the configured window")
	}
	a.Cfg.Guardrails.ExpiryWarnDays = 20
	got = a.BuildStatus()
	if !got.Memberships[0].ExpiryWarning {
		t.Fatal("certificate did not warn inside the configured window")
	}
}

func TestLeaveOneMembershipKeepsOthers(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"n1", "n2"} {
		key := agentconfig.MembershipKey("p", k)
		a.Keys.MembershipKey(key)
		m := agentconfig.Membership{Key: key, ProviderID: "p", NetworkID: k, NetworkName: k, TUN: a.Cfg.NextTUN(), Service: InstanceName("p", k)}
		if err := os.MkdirAll(a.MembershipDir(m), 0o700); err != nil {
			t.Fatal(err)
		}
		a.Cfg.UpsertMembership(m)
	}
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	a.RunCommand = func(string, ...string) error { return nil }
	if err := a.Leave(context.Background(), "p", "n1"); err != nil {
		t.Fatal(err)
	}
	if len(a.Cfg.Memberships) != 1 || a.Cfg.Memberships[0].NetworkID != "n2" {
		t.Fatalf("wrong memberships left: %+v", a.Cfg.Memberships)
	}
	if _, err := os.Stat(filepath.Join(a.Dir, "memberships", "p-n2")); err != nil {
		t.Fatal("other membership state was removed")
	}
}

func TestInteractiveConfirmationStopsBeforeNetwork(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inv := apiv1.Invite{APIVersion: apiv1.Version, Token: "t", ProviderID: "p", ProviderName: "Alice",
		NetworkID: "n", NetworkName: "family", ControlPlaneFingerprint: "sha256:cp",
		ControlPlanePublicKey: "cp-key", InviteEncryptionPublicKey: "enc-key", CAFingerprint: "ca",
		TransferEndpoints: []apiv1.TransferEndpoint{{LighthouseID: "lh", Address: "127.0.0.1:1"}},
		ExpiresAt:         time.Now().Add(time.Hour)}
	link, err := inviteEncode(inv)
	if err != nil {
		t.Fatal(err)
	}
	called := false
	_, err = a.Join(context.Background(), link, JoinOptions{Confirm: func(JoinPreview) error {
		called = true
		return errors.New("user declined")
	}})
	if err == nil || !called {
		t.Fatalf("confirmation not enforced: %v", err)
	}
}

func TestNonInteractiveRequiresFingerprints(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inv := apiv1.Invite{APIVersion: apiv1.Version, Token: "t", ProviderID: "p", ProviderName: "Alice",
		NetworkID: "n", NetworkName: "family", ControlPlaneFingerprint: "sha256:cp",
		ControlPlanePublicKey: "cp-key", InviteEncryptionPublicKey: "enc-key", CAFingerprint: "ca",
		TransferEndpoints: []apiv1.TransferEndpoint{{LighthouseID: "lh", Address: "127.0.0.1:1"}},
		ExpiresAt:         time.Now().Add(time.Hour)}
	link, err := inviteEncode(inv)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Join(context.Background(), link, JoinOptions{Yes: true}); err == nil {
		t.Fatal("non-interactive join without fingerprints succeeded")
	}
	if _, err := a.Join(context.Background(), link, JoinOptions{Yes: true, ExpectedControlPlane: inv.ControlPlaneFingerprint}); err == nil {
		t.Fatal("non-interactive join without CA fingerprint succeeded")
	}
}

func inviteEncode(inv apiv1.Invite) (string, error) { return invite.Encode(inv) }
