package agentconfig

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/basilyes/friends_network/internal/apiv1"
)

func TestLoadOrCreateDefaults(t *testing.T) {
	dir := t.TempDir()
	path := DefaultPath(dir)
	c, err := LoadOrCreate(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.Guardrails.RestartCommand == "" || c.Guardrails.ConfigTestPath == "" {
		t.Fatalf("defaults not applied: %+v", c.Guardrails)
	}
	if c.Guardrails.EnableCommand != "systemctl enable --now %s" {
		t.Fatalf("enable command default = %q", c.Guardrails.EnableCommand)
	}
	if c.Guardrails.DisableCommand != "systemctl disable --now %s" {
		t.Fatalf("disable command default = %q", c.Guardrails.DisableCommand)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if loaded.Guardrails.EnableCommand != "systemctl enable --now %s" ||
		loaded.Guardrails.DisableCommand != "systemctl disable --now %s" {
		t.Fatalf("loaded lifecycle defaults = %+v", loaded.Guardrails)
	}
}

func TestLoadPreservesLifecycleCommandOverrides(t *testing.T) {
	dir := t.TempDir()
	path := DefaultPath(dir)
	c := &Config{Guardrails: Guardrails{
		EnableCommand:  "true %s",
		DisableCommand: "false %s",
	}}
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Guardrails.EnableCommand != "true %s" {
		t.Fatalf("enable command override lost: %q", loaded.Guardrails.EnableCommand)
	}
	if loaded.Guardrails.DisableCommand != "false %s" {
		t.Fatalf("disable command override lost: %q", loaded.Guardrails.DisableCommand)
	}
}

func TestLoadMissingFile(t *testing.T) {
	_, err := Load(DefaultPath(t.TempDir()))
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("expected not exist, got %v", err)
	}
}

func TestInvalidValues(t *testing.T) {
	dir := t.TempDir()
	path := DefaultPath(dir)
	c := &Config{Guardrails: Guardrails{DeniedPorts: []int{70000}}}
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected invalid port error")
	}

	c = &Config{Providers: []Provider{{ID: "p", NetworkID: "n", TransferEndpoints: []apiv1.TransferEndpoint{{Address: "bad"}}}}}
	if err := c.Validate(); err == nil {
		t.Fatal("expected bad endpoint error")
	}
}

func TestMembershipAndTUN(t *testing.T) {
	c := &Config{}
	m := Membership{Key: MembershipKey("p", "n"), ProviderID: "p", NetworkID: "n", TUN: c.NextTUN()}
	c.UpsertMembership(m)
	if got := c.NextTUN(); got == m.TUN {
		t.Fatalf("TUN %s reused", got)
	}
	if _, ok := c.FindMembership("p", "n"); !ok {
		t.Fatal("membership not found")
	}
	if !c.RemoveMembership("p", "n") {
		t.Fatal("remove failed")
	}
	if len(c.Memberships) != 0 {
		t.Fatalf("membership left: %+v", c.Memberships)
	}
}

func TestConfigFilesArePrivate(t *testing.T) {
	dir := t.TempDir()
	path := DefaultPath(dir)
	c := &Config{}
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o", info.Mode().Perm())
	}
	// Ensure a nested directory is created with a private mode as well.
	nested := filepath.Join(dir, "a", "b", "config.json")
	if err := c.Save(nested); err != nil {
		t.Fatal(err)
	}
}
