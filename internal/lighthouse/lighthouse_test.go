package lighthouse

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/claimurl"
	"github.com/basilyes/friends_network/internal/pki"
)

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func initInstance(t *testing.T) (string, *InitResult) {
	t.Helper()
	dir := t.TempDir()
	p := freePort(t)
	tp := freePort(t)
	res, err := Init(InitOptions{Dir: dir, Name: "lh", PublicHost: "127.0.0.1", ClaimPort: p,
		ClaimAddr: fmt.Sprintf("127.0.0.1:%d", p), AdminAddr: fmt.Sprintf("127.0.0.1:%d", freePort(t)),
		TransferPortStart: tp, TransferPortEnd: tp, UDPPort: 4242,
		Now: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	res2 := InitResult(*res)
	_ = res2
	return dir, res
}

func TestInitStoresOnlyHashAndPrivateFiles(t *testing.T) {
	dir, res := initInstance(t)
	paths := Layout(dir)
	b, err := os.ReadFile(paths.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), res.ClaimCode) {
		t.Fatal("claim code stored in plaintext")
	}
	st, err := LoadState(paths.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	if st.ClaimCodeHash == "" || st.TLSPin == "" || st.NebulaPrivPEM == "" {
		t.Fatalf("incomplete state: %+v", st)
	}
	for _, p := range []string{paths.StatePath, paths.ConfigPath} {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode %o", p, info.Mode().Perm())
		}
	}
	cu, err := claimurl.Parse(res.ClaimURL)
	if err != nil {
		t.Fatal(err)
	}
	if cu.Code != res.ClaimCode || cu.PIN != res.TLSPin {
		t.Fatal("claim URL does not carry the code and pin")
	}
	if _, err := Init(InitOptions{Dir: dir, PublicHost: "127.0.0.1"}); err == nil {
		t.Fatal("reinitialized an existing instance")
	}
}

func TestMultipleInstancesHaveDistinctKeysAndPorts(t *testing.T) {
	d1, r1 := initInstance(t)
	d2, r2 := initInstance(t)
	if r1.TLSPin == r2.TLSPin {
		t.Fatal("instances share a TLS key")
	}
	s1, _ := LoadState(Layout(d1).StatePath)
	s2, _ := LoadState(Layout(d2).StatePath)
	if s1.NebulaPrivPEM == s2.NebulaPrivPEM || s1.InstanceID == s2.InstanceID {
		t.Fatal("instances share Nebula keys or identity")
	}
}

func testConfig(t *testing.T) (*apiv1.LighthouseConfig, *Instance) {
	t.Helper()
	dir, _ := initInstance(t)
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	master, _ := pki.NewMasterKey()
	ca, err := pki.NewCA("family-ca", []netip.Prefix{
		netip.MustParsePrefix("fd12:3456:789a::/64"),
		netip.MustParsePrefix("10.73.14.0/24"),
	}, time.Now().Add(-time.Hour), time.Now().AddDate(1, 0, 0), master)
	if err != nil {
		t.Fatal(err)
	}
	nebPub, _, _ := pki.GenerateNebulaKey()
	hc, err := ca.Sign("lh1", []netip.Prefix{
		netip.MustParsePrefix("fd12:3456:789a::1/128"),
		netip.MustParsePrefix("10.73.14.1/32"),
	}, []string{"lighthouse"}, nebPub, time.Now().Add(-time.Hour), time.Now().AddDate(0, 0, 30))
	if err != nil {
		t.Fatal(err)
	}
	return &apiv1.LighthouseConfig{
		APIVersion: apiv1.Version, ProviderID: "pr_test", NetworkID: "nw_test",
		NetworkName: "family", GroupsCatalog: []string{"friends"}, Groups: []string{"lighthouse"},
		OverlayIPs: []string{"fd12:3456:789a::1/128", "10.73.14.1/32"},
		Underlay:   "lh.example:4242", ListenPort: 4242, CACertPEM: []string{ca.CertPEM},
		CertPEM:     hc.CertPEM,
		Lighthouses: []apiv1.Lighthouse{{ID: "lh_test", OverlayIPs: []string{"fd12:3456:789a::1/128"}, Underlay: "lh.example:4242"}},
	}, inst
}

func TestValidateConfig(t *testing.T) {
	cfg, inst := testConfig(t)
	if err := inst.validateConfig(cfg); err != nil {
		t.Fatal(err)
	}
	bad := *cfg
	bad.ListenPort = 0
	if err := inst.validateConfig(&bad); err == nil {
		t.Fatal("accepted port 0")
	}
	bad = *cfg
	bad.CertPEM = "not a cert"
	if err := inst.validateConfig(&bad); err == nil {
		t.Fatal("accepted an invalid certificate")
	}
	// A certificate from a different CA is rejected.
	master, _ := pki.NewMasterKey()
	other, _ := pki.NewCA("other", []netip.Prefix{netip.MustParsePrefix("fd12:3456:789a::/64")}, time.Now().Add(-time.Hour), time.Now().AddDate(1, 0, 0), master)
	nebPub, _, _ := pki.GenerateNebulaKey()
	hc, _ := other.Sign("lf", []netip.Prefix{netip.MustParsePrefix("fd12:3456:789a::9/128")}, nil, nebPub, time.Now(), time.Now().AddDate(0, 0, 1))
	bad = *cfg
	bad.CertPEM = hc.CertPEM
	if err := inst.validateConfig(&bad); err == nil {
		t.Fatal("accepted a certificate from another CA")
	}
	// Provider-supplied firewall rules are unknown fields and fail strict
	// decoding before validation.
	var raw apiv1.LighthouseConfig
	if err := apiv1.DecodeStrictBytes([]byte(`{"api_version":"1","firewall":{"inbound":[]}}`), &raw); err == nil {
		t.Fatal("accepted provider-supplied firewall")
	}
}

func TestRenderedFirewallIsDefaultDeny(t *testing.T) {
	cfg, _ := testConfig(t)
	out := RenderNebulaConfig(cfg, "/tmp/x", "/tmp/x/config.yml")
	if !strings.Contains(out, "inbound_action: drop") || !strings.Contains(out, "proto: icmp") {
		t.Fatalf("missing default deny:\n%s", out)
	}
	if strings.Contains(out, "group:") || strings.Contains(out, "host: \"") {
		t.Fatalf("lighthouse config includes an inbound service rule:\n%s", out)
	}
	if strings.Contains(out, "/128") || strings.Contains(out, "/32") {
		t.Fatalf("static host map contains a CIDR mask:\n%s", out)
	}
}

func TestTransferPortAllocationRefusesConflict(t *testing.T) {
	dir, _ := initInstance(t)
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	port, err := inst.allocateTransferPort()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := inst.allocateTransferPort(); err == nil {
		t.Fatal("allocated the same transfer port twice")
	}
	inst.Close()
	// A restarted instance restores the persisted mapping.
	inst2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := inst2.startTransfer(port); err != nil {
		t.Fatalf("could not restore transfer port: %v", err)
	}
	inst2.Close()
}

func TestConfigFileRoundTrip(t *testing.T) {
	dir, _ := initInstance(t)
	paths := Layout(dir)
	c, err := LoadConfig(paths.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if c.PublicHost != "127.0.0.1" || c.ClaimPort == 0 || c.TransferPortStart == 0 {
		t.Fatalf("bad config: %+v", c)
	}
	_ = filepath.Join
}

func TestTransferAndClaimLimits(t *testing.T) {
	dir, _ := initInstance(t)
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	inst.cfg.MaxTransferConnections = 1
	if !inst.acquireTransfer() {
		t.Fatal("first transfer slot refused")
	}
	if inst.acquireTransfer() {
		t.Fatal("second transfer slot accepted over the limit")
	}
	inst.releaseTransfer()
	if !inst.acquireTransfer() {
		t.Fatal("transfer slot not released")
	}
	inst.releaseTransfer()

	inst.cfg.ClaimRateLimit = 1
	inst.cfg.ClaimRateWindowSeconds = 60
	if !inst.limiter.allow("claim:test", inst.cfg.ClaimRateLimit, time.Minute) {
		t.Fatal("first claim attempt refused")
	}
	if inst.limiter.allow("claim:test", inst.cfg.ClaimRateLimit, time.Minute) {
		t.Fatal("second claim attempt allowed over the limit")
	}
}

func TestRevocationStopsNebula(t *testing.T) {
	dir, _ := initInstance(t)
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "stopped")
	inst.cfg.NebulaStopCommand = "touch " + marker
	inst.state.Provider = &ProviderBinding{ProviderID: "p", NetworkID: "n", TransferPort: 1}
	if _, err := inst.RevokeProvider(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("stop command was not run: %v", err)
	}
	if inst.Status().Provider != nil {
		t.Fatal("provider association was not removed")
	}
}

func TestRevocationStopsNebulaBeforeRemovingAssociation(t *testing.T) {
	dir, _ := initInstance(t)
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	inst.state.Provider = &ProviderBinding{ProviderID: "p", NetworkID: "n", TransferPort: 1}
	if err := SaveState(inst.paths.StatePath, inst.state); err != nil {
		t.Fatal(err)
	}
	before := filepath.Join(t.TempDir(), "state-at-stop.json")
	// The stop command snapshots the on-disk state while it runs; the binding
	// must still be present at that point.
	inst.cfg.NebulaStopCommand = `cp "$FNL_DIR/state.json" ` + before
	if _, err := inst.RevokeProvider(); err != nil {
		t.Fatal(err)
	}
	stopped, err := LoadState(before)
	if err != nil {
		t.Fatalf("stop command did not observe state: %v", err)
	}
	if stopped.Provider == nil {
		t.Fatal("association was removed before Nebula was stopped")
	}
	after, err := LoadState(inst.paths.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	if after.Provider != nil {
		t.Fatal("provider association was not removed")
	}
}

func TestInvalidConfigKeepsLastKnownGood(t *testing.T) {
	cfg, inst := testConfig(t)
	if err := os.MkdirAll(inst.paths.ConfigDir, 0o700); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(inst.paths.ConfigDir, "config.yml")
	if err := os.WriteFile(old, []byte("old-good-config"), 0o600); err != nil {
		t.Fatal(err)
	}
	inst.cfg.NebulaBin = "/bin/false"
	if err := inst.applyConfig(context.Background(), cfg); err == nil {
		t.Fatal("expected nebula test failure")
	}
	b, err := os.ReadFile(old)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "old-good-config" {
		t.Fatalf("old config replaced: %q", b)
	}
}

func TestRenderNebulaConfigDisablesTun(t *testing.T) {
	cfg, _ := testConfig(t)
	out := RenderNebulaConfig(cfg, "/tmp/x", "/tmp/x/config.yml")
	if !strings.Contains(out, "tun:\n  disabled: true\n") {
		t.Fatalf("rendered config does not disable the TUN device:\n%s", out)
	}
}

func TestRevocationClosesTransferListener(t *testing.T) {
	dir, _ := initInstance(t)
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	port, err := inst.allocateTransferPort()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := inst.startTransfer(port); err != nil {
		t.Fatal(err)
	}
	inst.state.Provider = &ProviderBinding{ProviderID: "p", NetworkID: "n", TransferPort: port}
	if _, err := inst.RevokeProvider(); err != nil {
		t.Fatal(err)
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	if c, derr := net.DialTimeout("tcp", addr, 200*time.Millisecond); derr == nil {
		c.Close()
		t.Fatalf("transfer port %s still accepts connections after revocation", addr)
	}
}
