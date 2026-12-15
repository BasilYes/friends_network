package lighthouse

import (
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAdminAddrDefaultsToLoopback(t *testing.T) {
	// The lighthouse admin listener must stay loopback-only by default
	// (AGENTS.md invariant).
	host, _, err := net.SplitHostPort(DefaultConfig("lh", "lh.example").AdminAddr)
	if err != nil || host != "127.0.0.1" {
		t.Fatalf("default admin addr is not loopback: host %q err %v", host, err)
	}

	// Init without an explicit admin address applies the same default.
	dir := t.TempDir()
	if _, err := initTestState(testInitOptions{Dir: dir, PublicHost: "lh.example", Now: time.Now()}); err != nil {
		t.Fatal(err)
	}
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	host, port, err := net.SplitHostPort(inst.Config().AdminAddr)
	if err != nil || host != "127.0.0.1" || port != "9444" {
		t.Fatalf("admin addr = %q (host %q port %q err %v)", inst.Config().AdminAddr, host, port, err)
	}

	// A config file without admin_addr loads with the loopback default.
	dir2 := t.TempDir()
	raw := `{"name":"lh2","public_host":"lh.example","claim_port":9443,` +
		`"transfer_port_start":20000,"transfer_port_end":20100,"udp_port":4242}`
	if err := os.WriteFile(filepath.Join(dir2, "config.json"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(filepath.Join(dir2, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if c.AdminAddr != "127.0.0.1:9444" {
		t.Fatalf("loaded admin addr = %q, want the loopback default", c.AdminAddr)
	}
}

func TestUDPPortRangeDefaultsMigrationAndValidation(t *testing.T) {
	if c := DefaultConfig("lh", "lh.example"); c.UDPPortStart != 6000 || c.UDPPortEnd != 6100 {
		t.Fatalf("default UDP range = %d-%d", c.UDPPortStart, c.UDPPortEnd)
	}
	// An empty config applies the default range.
	c := Config{PublicHost: "lh.example"}
	c.ApplyDefaults()
	if c.UDPPortStart != 6000 || c.UDPPortEnd != 6100 {
		t.Fatalf("applied defaults = %d-%d", c.UDPPortStart, c.UDPPortEnd)
	}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	// A legacy single udp_port becomes a one-port range.
	legacy := Config{PublicHost: "lh.example", UDPPort: 4242}
	legacy.ApplyDefaults()
	if legacy.UDPPortStart != 4242 || legacy.UDPPortEnd != 4242 {
		t.Fatalf("legacy range = %d-%d", legacy.UDPPortStart, legacy.UDPPortEnd)
	}
	// A custom range round-trips.
	custom := DefaultConfig("lh", "lh.example")
	custom.UDPPortStart, custom.UDPPortEnd = 7000, 7010
	if err := custom.Validate(); err != nil {
		t.Fatal(err)
	}
	bad := custom
	bad.UDPPortStart = 7011
	if err := bad.Validate(); err == nil {
		t.Fatal("inverted UDP range accepted")
	}
	bad.UDPPortEnd = 70000
	if err := bad.Validate(); err == nil {
		t.Fatal("out-of-range UDP port accepted")
	}
}

func TestInitUDPRangeOptions(t *testing.T) {
	dir := t.TempDir()
	if _, err := initTestState(testInitOptions{Dir: dir, PublicHost: "lh.example", UDPPortStart: 6100, UDPPortEnd: 6110, Now: time.Now()}); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(Layout(dir).ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.UDPPortStart != 6100 || cfg.UDPPortEnd != 6110 {
		t.Fatalf("range = %d-%d", cfg.UDPPortStart, cfg.UDPPortEnd)
	}

	legacyDir := t.TempDir()
	if _, err := initTestState(testInitOptions{Dir: legacyDir, PublicHost: "lh.example", UDPPort: 4242, Now: time.Now()}); err != nil {
		t.Fatal(err)
	}
	legacyCfg, err := LoadConfig(Layout(legacyDir).ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if legacyCfg.UDPPortStart != 4242 || legacyCfg.UDPPortEnd != 4242 {
		t.Fatalf("legacy range = %d-%d", legacyCfg.UDPPortStart, legacyCfg.UDPPortEnd)
	}
}

func TestClaimRequireApprovalRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cfg := DefaultConfig("lh", "lh.example")
	cfg.ClaimRequireApproval = true
	if err := cfg.Save(filepath.Join(dir, "config.json")); err != nil {
		t.Fatal(err)
	}
	got, err := LoadConfig(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !got.ClaimRequireApproval {
		t.Fatal("approval mode did not round-trip")
	}
}
