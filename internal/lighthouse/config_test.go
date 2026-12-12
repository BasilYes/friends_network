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
	if _, err := Init(InitOptions{Dir: dir, PublicHost: "lh.example", Now: time.Now()}); err != nil {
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
