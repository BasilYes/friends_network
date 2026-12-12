package userservice

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenderProvider(t *testing.T) {
	dir := t.TempDir()
	spec := Spec{Kind: Provider, Binary: filepath.Join(dir, "fnd"), Dir: filepath.Join(dir, "provider")}
	got, err := Render(spec)
	if err != nil {
		t.Fatal(err)
	}
	if spec.UnitName() != "friendsnet-provider.service" {
		t.Fatalf("UnitName = %q", spec.UnitName())
	}
	for _, want := range []string{
		"Description=friendsnet provider (fnd)",
		"ExecStart=" + spec.Binary + " serve --dir " + spec.Dir,
		"Restart=on-failure",
		"UMask=0077",
		"NoNewPrivileges=true",
		"WantedBy=default.target",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("unit missing %q:\n%s", want, got)
		}
	}
	for _, forbidden := range []string{"ProtectHome", "ProtectSystem", "StateDirectory=", "ReadWritePaths=", "--nebula-mode"} {
		if strings.Contains(got, forbidden) {
			t.Errorf("unit must not contain %q:\n%s", forbidden, got)
		}
	}
}

func TestRenderLighthouse(t *testing.T) {
	dir := t.TempDir()
	spec := Spec{Kind: Lighthouse, Instance: "LH One!", Binary: filepath.Join(dir, "fnl"), Dir: filepath.Join(dir, "lh1")}
	got, err := Render(spec)
	if err != nil {
		t.Fatal(err)
	}
	if want := "friendsnet-lighthouse-lh-one.service"; spec.UnitName() != want {
		t.Fatalf("UnitName = %q, want %q", spec.UnitName(), want)
	}
	if !strings.Contains(got, "--nebula-mode child") {
		t.Fatalf("lighthouse unit does not force child Nebula supervision:\n%s", got)
	}
	if strings.Contains(got, "ProtectHome") || strings.Contains(got, "StateDirectory=") {
		t.Fatalf("lighthouse unit must stay home-compatible:\n%s", got)
	}
}

func TestSanitizeInstance(t *testing.T) {
	tests := []struct {
		name string
		want string
	}{
		{name: "lh1", want: "lh1"},
		{name: "LH One!", want: "lh-one"},
		{name: "a--b", want: "a-b"},
		{name: "///", want: "default"},
		{name: "", want: "default"},
		{name: "my.lighthouse", want: "my.lighthouse"},
	}
	for _, tt := range tests {
		if got := sanitizeInstance(tt.name); got != tt.want {
			t.Errorf("sanitizeInstance(%q) = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestRenderRejectsRelativePaths(t *testing.T) {
	if _, err := Render(Spec{Kind: Provider, Binary: "fnd", Dir: "/tmp/x"}); err == nil {
		t.Fatal("relative binary accepted")
	}
	if _, err := Render(Spec{Kind: Provider, Binary: "/usr/bin/fnd", Dir: "data"}); err == nil {
		t.Fatal("relative directory accepted")
	}
}

func TestRenderQuotesSpaces(t *testing.T) {
	got, err := Render(Spec{Kind: Provider, Binary: "/opt/my tools/fnd", Dir: "/home/alice/my data"})
	if err != nil {
		t.Fatal(err)
	}
	want := `ExecStart="/opt/my tools/fnd" serve --dir "/home/alice/my data"`
	if !strings.Contains(got, want) {
		t.Fatalf("quoted ExecStart missing:\n%s", got)
	}
}

func TestExistingDir(t *testing.T) {
	dir := t.TempDir()
	spec := Spec{Kind: Provider, Binary: "/usr/local/bin/fnd", Dir: "/home/alice/.local/share/friendsnet/provider"}
	content, err := Render(spec)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, spec.UnitName())
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	got, found, err := ExistingDir(path)
	if err != nil {
		t.Fatal(err)
	}
	if !found || got != spec.Dir {
		t.Fatalf("ExistingDir = %q, %v; want %q, true", got, found, spec.Dir)
	}
	if _, found, err := ExistingDir(filepath.Join(dir, "missing.service")); err != nil || found {
		t.Fatalf("missing unit: found=%v err=%v", found, err)
	}
}

func TestRenderedUnitsVerify(t *testing.T) {
	if _, err := exec.LookPath("systemd-analyze"); err != nil {
		t.Skip("systemd-analyze is not installed")
	}
	dir := t.TempDir()
	specs := []Spec{
		{Kind: Provider, Binary: filepath.Join(dir, "fnd"), Dir: filepath.Join(dir, "provider")},
		{Kind: Lighthouse, Instance: "lh1", Binary: filepath.Join(dir, "fnl"), Dir: filepath.Join(dir, "lighthouse")},
	}
	for _, spec := range specs {
		if err := os.WriteFile(spec.Binary, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Run(spec.UnitName(), func(t *testing.T) {
			content, err := Render(spec)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, spec.UnitName())
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("systemd-analyze", "--user", "verify", path)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("systemd-analyze verify failed: %v\n%s\n%s", err, out, content)
			}
		})
	}
}

type recordedCommand struct {
	name string
	args []string
}

func recorder(failOn string) (CommandRunner, *[]recordedCommand) {
	var cmds []recordedCommand
	run := func(_ context.Context, name string, args ...string) error {
		cmds = append(cmds, recordedCommand{name: name, args: args})
		if failOn != "" && name == failOn {
			return errors.New("user manager unavailable")
		}
		return nil
	}
	return run, &cmds
}

func TestInstallerInstallsAndStarts(t *testing.T) {
	run, cmds := recorder("")
	in := &Installer{Dir: t.TempDir(), User: "alice", Run: run}
	res, err := in.Install(t.Context(), "friendsnet-provider.service", "unit")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Started || !res.LingerEnabled {
		t.Fatalf("service not started/linger: %+v", res)
	}
	if res.Warning != nil {
		t.Fatalf("unexpected warning: %v", res.Warning)
	}
	if got, err := os.ReadFile(res.UnitPath); err != nil || string(got) != "unit" {
		t.Fatalf("unit not written: %v %q", err, got)
	}
	want := []recordedCommand{
		{name: "systemctl", args: []string{"--user", "daemon-reload"}},
		{name: "systemctl", args: []string{"--user", "enable", "--now", "friendsnet-provider.service"}},
		{name: "loginctl", args: []string{"enable-linger", "alice"}},
	}
	if len(*cmds) != len(want) {
		t.Fatalf("commands = %+v, want %+v", *cmds, want)
	}
	for i := range want {
		if (*cmds)[i].name != want[i].name || strings.Join((*cmds)[i].args, " ") != strings.Join(want[i].args, " ") {
			t.Fatalf("command %d = %+v, want %+v", i, (*cmds)[i], want[i])
		}
	}
}

func TestInstallerUserManagerUnavailable(t *testing.T) {
	run, _ := recorder("systemctl")
	in := &Installer{Dir: t.TempDir(), User: "alice", Run: run}
	res, err := in.Install(t.Context(), "friendsnet-provider.service", "unit")
	if err != nil {
		t.Fatalf("unavailable user manager must not fail installation: %v", err)
	}
	if res.Started || res.LingerEnabled {
		t.Fatalf("service reported started: %+v", res)
	}
	if res.Warning == nil {
		t.Fatal("missing warning")
	}
	if len(res.Manual) == 0 {
		t.Fatal("manual commands missing")
	}
	if _, err := os.Stat(res.UnitPath); err != nil {
		t.Fatalf("unit file was not kept: %v", err)
	}
}

func TestInstallerLingerFailureKeepsService(t *testing.T) {
	run, _ := recorder("loginctl")
	in := &Installer{Dir: t.TempDir(), User: "alice", Run: run}
	res, err := in.Install(t.Context(), "friendsnet-provider.service", "unit")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Started {
		t.Fatal("service should have started")
	}
	if res.LingerEnabled {
		t.Fatal("linger reported enabled")
	}
	if res.Warning == nil {
		t.Fatal("missing linger warning")
	}
}
