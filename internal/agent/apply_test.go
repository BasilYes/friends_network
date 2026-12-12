package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/basilyes/friends_network/internal/agentconfig"
)

func TestApplyRefusesInvalidExposurePolicy(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st := testState("p", "n", true)
	key := agentconfig.MembershipKey("p", "n")
	if _, err := a.Keys.MembershipKey(key); err != nil {
		t.Fatal(err)
	}
	m := &agentconfig.Membership{Key: key, ProviderID: "p", NetworkID: "n", NetworkName: "family",
		TUN: "fn0", Service: "svc"}
	dir := a.MembershipDir(*m)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	oldConfig := filepath.Join(dir, "config.yml")
	if err := os.WriteFile(oldConfig, []byte("old-config"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The policy once named a host that the provider no longer lists.
	if err := AddExposure(agentconfig.ExposurePath(a.Dir), agentconfig.ExposeEntry{
		Network: "family", Service: "ssh", Port: 22, Proto: "tcp", Allow: []string{"host:ghost"},
	}); err != nil {
		t.Fatal(err)
	}
	var commands []string
	a.RunConfigTest = func(string) error { return nil }
	a.RunCommand = func(cmd string, _ ...string) error {
		commands = append(commands, cmd)
		return nil
	}
	a.RunStatus = func(string) (string, error) { return "active", nil }
	err = a.Apply(context.Background(), agentconfig.Provider{ID: "p", NetworkID: "n"}, m, st)
	if err == nil || !strings.Contains(err.Error(), "exposure policy") {
		t.Fatalf("invalid exposure policy accepted: %v", err)
	}
	if !strings.Contains(err.Error(), "ghost") {
		t.Fatalf("error does not name the stale host: %v", err)
	}
	got, _ := os.ReadFile(oldConfig)
	if string(got) != "old-config" {
		t.Fatalf("refused apply touched the previous config: %q", got)
	}
	if len(commands) != 0 {
		t.Fatalf("refused apply ran instance commands: %v", commands)
	}
	if m.Revision != 0 {
		t.Fatalf("refused apply advanced the revision: %d", m.Revision)
	}

	// An entry scoped to another network is out of scope and must not block
	// the apply.
	if err := os.Remove(agentconfig.ExposurePath(a.Dir)); err != nil {
		t.Fatal(err)
	}
	if err := AddExposure(agentconfig.ExposurePath(a.Dir), agentconfig.ExposeEntry{
		Network: "lab", Service: "grafana", Port: 3000, Proto: "tcp", Allow: []string{"host:ghost"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply(context.Background(), agentconfig.Provider{ID: "p", NetworkID: "n"}, m, st); err != nil {
		t.Fatalf("out-of-scope exposure blocked the apply: %v", err)
	}
	got, err = os.ReadFile(oldConfig)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "dev: fn0") {
		t.Fatalf("new config not applied:\n%s", got)
	}
}
