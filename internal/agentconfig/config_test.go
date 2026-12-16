package agentconfig

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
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

func TestValidateRejectsDuplicateTUN(t *testing.T) {
	c := &Config{Memberships: []Membership{
		{Key: MembershipKey("p", "n1"), ProviderID: "p", NetworkID: "n1", TUN: "fn0"},
		{Key: MembershipKey("p", "n2"), ProviderID: "p", NetworkID: "n2", TUN: "fn0"},
	}}
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "duplicate tun") {
		t.Fatalf("duplicate TUN accepted: %v", err)
	}
	unassigned := &Config{Memberships: []Membership{
		{Key: MembershipKey("p", "n1"), ProviderID: "p", NetworkID: "n1"},
		{Key: MembershipKey("p", "n2"), ProviderID: "p", NetworkID: "n2"},
	}}
	if err := unassigned.Validate(); err != nil {
		t.Fatalf("memberships without assigned TUNs rejected: %v", err)
	}
}

func TestUpdatePreservesConcurrentStaleSnapshots(t *testing.T) {
	dir := t.TempDir()
	path := DefaultPath(dir)
	initial := &Config{Guardrails: Guardrails{AllowedPorts: []int{22}}}
	initial.UpsertProvider(Provider{ID: "p", NetworkID: "n", Name: "Alice"})
	initial.UpsertMembership(Membership{Key: MembershipKey("p", "n"), ProviderID: "p", NetworkID: "n", NetworkName: "family"})
	if err := initial.Save(path); err != nil {
		t.Fatal(err)
	}
	staleA, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	staleB, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	// Each stale snapshot derives a different change from the same base.
	staleA.Guardrails.DeniedPorts = []int{25}
	staleA.UpsertProvider(Provider{ID: "q", NetworkID: "m", Name: "Bob"})
	staleB.Guardrails.ExpiryWarnDays = 30
	staleB.UpsertMembership(Membership{Key: MembershipKey("q", "m"), ProviderID: "q", NetworkID: "m", NetworkName: "lab"})
	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make(chan error, 2)
	run := func(mutate func(*Config) error) {
		defer wg.Done()
		<-start
		_, err := Update(path, mutate)
		errs <- err
	}
	wg.Add(2)
	go run(func(c *Config) error {
		c.Guardrails.DeniedPorts = slices.Clone(staleA.Guardrails.DeniedPorts)
		p, ok := staleA.FindProvider("q", "m")
		if !ok {
			return errors.New("stale snapshot A lost provider q/m")
		}
		c.UpsertProvider(*p)
		return nil
	})
	go run(func(c *Config) error {
		c.Guardrails.ExpiryWarnDays = staleB.Guardrails.ExpiryWarnDays
		m, ok := staleB.FindMembership("q", "m")
		if !ok {
			return errors.New("stale snapshot B lost membership q/m")
		}
		c.UpsertMembership(*m)
		return nil
	})
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("update failed: %v", err)
		}
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Guardrails.AllowedPorts[0] != 22 {
		t.Fatalf("allowed ports = %v", got.Guardrails.AllowedPorts)
	}
	if len(got.Guardrails.DeniedPorts) != 1 || got.Guardrails.DeniedPorts[0] != 25 {
		t.Fatalf("denied ports = %v", got.Guardrails.DeniedPorts)
	}
	if got.Guardrails.ExpiryWarnDays != 30 {
		t.Fatalf("expiry warn days = %d", got.Guardrails.ExpiryWarnDays)
	}
	if _, ok := got.FindProvider("q", "m"); !ok {
		t.Fatal("provider from stale snapshot A was lost")
	}
	if _, ok := got.FindMembership("q", "m"); !ok {
		t.Fatal("membership from stale snapshot B was lost")
	}
	if _, ok := got.FindMembership("p", "n"); !ok {
		t.Fatal("initial membership was lost")
	}
	info, err := os.Stat(filepath.Join(dir, "config.lock"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("config.lock mode = %o", info.Mode().Perm())
	}
}
