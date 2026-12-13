package lighthouse

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeFakeNebula(t *testing.T, dir string, hold bool) (bin string, events func() []string) {
	t.Helper()
	bin = filepath.Join(dir, "nebula")
	eventsPath := filepath.Join(dir, "events")
	script := "#!/bin/sh\n" +
		"printf 'start %s\\n' \"$$\" >> \"" + eventsPath + "\"\n" +
		"trap 'printf \"hup\\n\" >> \"" + eventsPath + "\"' HUP\n" +
		"trap 'printf \"term\\n\" >> \"" + eventsPath + "\"; exit 0' TERM\n"
	if hold {
		script += "while :; do sleep 0.02; done\n"
	} else {
		script += "exit 1\n"
	}
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, func() []string {
		b, err := os.ReadFile(eventsPath)
		if err != nil {
			return nil
		}
		return strings.Fields(string(b))
	}
}

func eventCount(events []string, name string) int {
	n := 0
	for _, e := range events {
		if e == name {
			n++
		}
	}
	return n
}

func waitFor(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("condition not met within %s", timeout)
}

func TestSupervisionSelection(t *testing.T) {
	dir, _ := initInstance(t)
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	inst.systemd = false
	if got := inst.supervisionMode(); got != supervisionChild {
		t.Fatalf("no commands, no systemd: got %v want child", got)
	}
	inst.systemd = true
	if got := inst.supervisionMode(); got != supervisionSystemd {
		t.Fatalf("no commands, systemd: got %v want systemd", got)
	}
	inst.cfg.NebulaStartCommand = "systemctl restart nebula"
	if got := inst.supervisionMode(); got != supervisionCommands {
		t.Fatalf("configured commands: got %v want commands", got)
	}
}

func TestSystemdProbeIsReplaceable(t *testing.T) {
	original := systemdAvailable
	systemdAvailable = func() bool { return true }
	t.Cleanup(func() { systemdAvailable = original })

	dir, _ := initInstance(t)
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !inst.systemd {
		t.Fatal("Open did not record the systemd probe")
	}
}

func TestSupervisionExplicitModeOverridesDetection(t *testing.T) {
	dir, _ := initInstance(t)
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	inst.cfg.NebulaStartCommand = "systemctl restart nebula"
	inst.systemd = true

	for _, tt := range []struct {
		mode string
		want supervisionMode
	}{
		{mode: NebulaModeAuto, want: supervisionCommands},
		{mode: NebulaModeChild, want: supervisionChild},
		{mode: NebulaModeSystemd, want: supervisionSystemd},
	} {
		t.Run(tt.mode, func(t *testing.T) {
			if err := inst.SetNebulaMode(tt.mode); err != nil {
				t.Fatal(err)
			}
			if got := inst.supervisionMode(); got != tt.want {
				t.Fatalf("mode %q resolved to %v, want %v", tt.mode, got, tt.want)
			}
		})
	}
	if err := inst.SetNebulaMode("bogus"); err == nil {
		t.Fatal("invalid mode accepted")
	}
}

func TestNebulaModeConfigRoundTrip(t *testing.T) {
	for _, mode := range []string{NebulaModeAuto, NebulaModeChild, NebulaModeSystemd} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			cfg := DefaultConfig("lh1", "127.0.0.1")
			cfg.NebulaMode = mode
			if err := cfg.Save(filepath.Join(dir, "config.json")); err != nil {
				t.Fatal(err)
			}
			got, err := LoadConfig(filepath.Join(dir, "config.json"))
			if err != nil {
				t.Fatal(err)
			}
			if got.NebulaMode != mode {
				t.Fatalf("NebulaMode = %q, want %q", got.NebulaMode, mode)
			}
		})
	}
	bad := DefaultConfig("lh1", "127.0.0.1")
	bad.NebulaMode = "never"
	if err := bad.Validate(); err == nil {
		t.Fatal("invalid mode passed validation")
	}
}

func TestChildSupervisorStartsReloadsAndStops(t *testing.T) {
	dir := t.TempDir()
	bin, events := writeFakeNebula(t, dir, true)
	configPath := filepath.Join(dir, "config.yml")
	if err := os.WriteFile(configPath, []byte("test"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := newChildSupervisor(bin, configPath, dir, "lh_test", "bind_one", "nw_one", func(string, ...any) {})
	s.stableAfter = time.Hour

	s.Start()
	waitFor(t, 3*time.Second, func() bool { return eventCount(events(), "start") == 1 })

	s.Reload()
	waitFor(t, 3*time.Second, func() bool { return eventCount(events(), "hup") == 1 })

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := s.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if eventCount(events(), "term") != 1 {
		t.Fatalf("child did not receive SIGTERM: %v", events())
	}
}

func TestChildSupervisorReloadStartsWhenNotRunning(t *testing.T) {
	dir := t.TempDir()
	bin, events := writeFakeNebula(t, dir, true)
	configPath := filepath.Join(dir, "config.yml")
	if err := os.WriteFile(configPath, []byte("test"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := newChildSupervisor(bin, configPath, dir, "lh_test", "bind_one", "nw_one", func(string, ...any) {})
	s.stableAfter = time.Hour

	s.Reload()
	waitFor(t, 3*time.Second, func() bool { return eventCount(events(), "start") == 1 })

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := s.Close(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestChildSupervisorRestartsAfterUnexpectedExit(t *testing.T) {
	dir := t.TempDir()
	bin, events := writeFakeNebula(t, dir, false)
	configPath := filepath.Join(dir, "config.yml")
	if err := os.WriteFile(configPath, []byte("test"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := newChildSupervisor(bin, configPath, dir, "lh_test", "bind_one", "nw_one", func(string, ...any) {})
	s.stableAfter = time.Hour

	s.Start()
	waitFor(t, 5*time.Second, func() bool { return eventCount(events(), "start") >= 3 })

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := s.Close(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestNextRestartDelay(t *testing.T) {
	tests := []struct {
		name     string
		prev     time.Duration
		min, max time.Duration
		want     time.Duration
	}{
		{name: "first failure", prev: 0, min: time.Second, max: 30 * time.Second, want: time.Second},
		{name: "doubles", prev: time.Second, min: time.Second, max: 30 * time.Second, want: 2 * time.Second},
		{name: "caps at max", prev: 20 * time.Second, min: time.Second, max: 30 * time.Second, want: 30 * time.Second},
		{name: "stays at max", prev: 30 * time.Second, min: time.Second, max: 30 * time.Second, want: 30 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := nextRestartDelay(tt.prev, tt.min, tt.max); got != tt.want {
				t.Fatalf("nextRestartDelay(%s) = %s, want %s", tt.prev, got, tt.want)
			}
		})
	}
}

func TestRevokeStopsSupervisedNebula(t *testing.T) {
	dir, _ := initInstance(t)
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	inst.systemd = false
	bin, events := writeFakeNebula(t, t.TempDir(), true)
	inst.cfg.NebulaBin = bin
	b := &ProviderBinding{ID: "bind_one", ProviderID: "p", NetworkID: "n", TransferPort: freePort(t)}
	inst.mu.Lock()
	inst.state.Bindings = []*ProviderBinding{b}
	inst.mu.Unlock()

	inst.ensureChild(b).Start()
	waitFor(t, 3*time.Second, func() bool { return eventCount(events(), "start") == 1 })

	if err := inst.RevokeBinding(b.ID); err != nil {
		t.Fatal(err)
	}
	if eventCount(events(), "term") != 1 {
		t.Fatalf("supervised child was not stopped by revocation: %v", events())
	}
	if len(inst.Status().Bindings) != 0 {
		t.Fatal("binding was not removed")
	}
}

func TestCancelStopsSupervisedNebula(t *testing.T) {
	dir, _ := initInstance(t)
	bin, events := writeFakeNebula(t, t.TempDir(), true)
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	inst.systemd = false
	inst.cfg.NebulaBin = bin
	b := &ProviderBinding{ID: "bind_one", ProviderID: "p", NetworkID: "n", TransferPort: freePort(t), Provisioned: true}
	inst.mu.Lock()
	inst.state.Bindings = []*ProviderBinding{b}
	inst.mu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- inst.Run(ctx) }()

	waitFor(t, 3*time.Second, func() bool { return eventCount(events(), "start") == 1 })
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after cancellation")
	}
	if eventCount(events(), "term") != 1 {
		t.Fatalf("supervised child was not stopped before Run returned: %v", events())
	}
}
