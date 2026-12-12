package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/basilyes/friends_network/internal/lighthouse"
	"github.com/basilyes/friends_network/internal/userservice"
)

// errReader fails if initialization ever reads from input.
type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("unexpected read") }

// writeLighthouseConfig creates a minimal instance directory whose admin
// endpoint points at addr.
func writeLighthouseConfig(t *testing.T, addr string) string {
	t.Helper()
	dir := t.TempDir()
	cfg := lighthouse.DefaultConfig("lh-test", "127.0.0.1")
	cfg.AdminAddr = addr
	cfg.ClaimAddr = "127.0.0.1:1"
	if err := cfg.Save(filepath.Join(dir, "config.json")); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestHealthHealthy(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/status" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"instance_id":"lh"}`))
	})}
	go srv.Serve(ln)
	defer srv.Close()

	dir := writeLighthouseConfig(t, ln.Addr().String())
	if err := cmdHealth([]string{"--dir", dir}); err != nil {
		t.Fatalf("healthy admin failed: %v", err)
	}
}

func TestHealthUnreachable(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()

	dir := writeLighthouseConfig(t, addr)
	// An initialized state file exists, but health must still fail instead of
	// falling back to local state.
	if err := lighthouse.SaveState(lighthouse.Layout(dir).StatePath, &lighthouse.State{InstanceID: "lh"}); err != nil {
		t.Fatal(err)
	}
	if err := cmdHealth([]string{"--dir", dir}); err == nil {
		t.Fatal("health succeeded with no admin endpoint")
	}
}

func TestHealthNon200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unhealthy", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	dir := writeLighthouseConfig(t, srv.Listener.Addr().String())
	if err := cmdHealth([]string{"--dir", dir}); err == nil {
		t.Fatal("health succeeded on a non-200 status")
	}
}

func TestDefaultDirHonorsEnv(t *testing.T) {
	t.Setenv("FNL_DIR", "/srv/lighthouse")
	if got := defaultDir(); got != "/srv/lighthouse" {
		t.Fatalf("defaultDir() = %q, want FNL_DIR", got)
	}
	t.Setenv("FNL_DIR", "")
	t.Setenv("XDG_DATA_HOME", "/xdg/data")
	if got, want := defaultDir(), filepath.Join("/xdg/data", "friendsnet", "lighthouse"); got != want {
		t.Fatalf("defaultDir() = %q, want %q", got, want)
	}
}

func TestInitInteractivePrompts(t *testing.T) {
	original := isTerminal
	t.Cleanup(func() { isTerminal = original })
	isTerminal = func(io.Reader, io.Writer) bool { return true }

	var out, errOut bytes.Buffer
	dir := t.TempDir()
	// name default, public host, then the four default ports.
	input := "\n127.0.0.1\n\n\n\n\n"
	if err := runInit([]string{"--dir", dir, "--no-service"}, strings.NewReader(input), &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if !lighthouse.Exists(dir) {
		t.Fatal("interactive init did not create the lighthouse")
	}
	cfg, err := lighthouse.LoadConfig(lighthouse.Layout(dir).ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PublicHost != "127.0.0.1" {
		t.Fatalf("public host = %q", cfg.PublicHost)
	}
}

func TestInitNonInteractiveDoesNotPrompt(t *testing.T) {
	var out, errOut bytes.Buffer
	dir := t.TempDir()
	err := runInit([]string{"--dir", dir, "--name", "lh1", "--public-host", "127.0.0.1", "--no-service"},
		errReader{}, &out, &errOut)
	if err != nil {
		t.Fatalf("init read from non-terminal input or failed: %v", err)
	}
	if !lighthouse.Exists(dir) {
		t.Fatal("lighthouse was not initialized")
	}
	if strings.Contains(out.String(), "[Y/n]") {
		t.Fatalf("non-terminal init prompted:\n%s", out.String())
	}
}

func TestInitNoServiceRunsNoCommands(t *testing.T) {
	original := newInstaller
	t.Cleanup(func() { newInstaller = original })
	newInstaller = func() (*userservice.Installer, error) {
		t.Fatal("service installer consulted with --no-service")
		return nil, nil
	}

	var out, errOut bytes.Buffer
	dir := t.TempDir()
	if err := runInit([]string{"--dir", dir, "--public-host", "127.0.0.1", "--yes", "--no-service"},
		strings.NewReader(""), &out, &errOut); err != nil {
		t.Fatal(err)
	}
}

func TestInitServiceInstallsChildNebulaUnit(t *testing.T) {
	original := newInstaller
	t.Cleanup(func() { newInstaller = original })
	unitDir := t.TempDir()
	var cmds [][]string
	newInstaller = func() (*userservice.Installer, error) {
		return &userservice.Installer{
			Dir:  unitDir,
			User: "tester",
			Run: func(_ context.Context, name string, args ...string) error {
				cmds = append(cmds, append([]string{name}, args...))
				return nil
			},
		}, nil
	}

	var out, errOut bytes.Buffer
	dir := t.TempDir()
	if err := runInit([]string{"--dir", dir, "--name", "lh1", "--public-host", "127.0.0.1", "--service"},
		strings.NewReader(""), &out, &errOut); err != nil {
		t.Fatal(err)
	}
	unit := filepath.Join(unitDir, "friendsnet-lighthouse-lh1.service")
	content, err := os.ReadFile(unit)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "--nebula-mode child") {
		t.Fatalf("user unit does not force child Nebula:\n%s", content)
	}
	cfg, err := lighthouse.LoadConfig(lighthouse.Layout(dir).ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.NebulaMode != lighthouse.NebulaModeChild {
		t.Fatalf("config mode = %q, want child", cfg.NebulaMode)
	}
	if len(cmds) < 2 {
		t.Fatalf("service commands missing: %v", cmds)
	}
}

func TestInitRejectsPrivilegedPortForUserService(t *testing.T) {
	var out, errOut bytes.Buffer
	err := runInit([]string{"--dir", t.TempDir(), "--public-host", "127.0.0.1", "--service", "--claim-port", "443"},
		strings.NewReader(""), &out, &errOut)
	if err == nil {
		t.Fatal("privileged claim port accepted for a user service")
	}
	if !strings.Contains(err.Error(), "requires root") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestInitServiceAndNoServiceConflict(t *testing.T) {
	var out, errOut bytes.Buffer
	if err := runInit([]string{"--dir", t.TempDir(), "--public-host", "127.0.0.1", "--service", "--no-service"},
		strings.NewReader(""), &out, &errOut); err == nil {
		t.Fatal("conflicting service flags accepted")
	}
}

func TestInitServiceRefusesUnitCollision(t *testing.T) {
	unitDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", unitDir)
	if err := os.MkdirAll(filepath.Join(unitDir, "systemd", "user"), 0o755); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	unit := filepath.Join(unitDir, "systemd", "user", "friendsnet-lighthouse-lh1.service")
	content := "[Unit]\nDescription=other\n\n[Service]\nExecStart=/usr/local/bin/fnl serve --dir " + other + " --nebula-mode child\n"
	if err := os.WriteFile(unit, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	dir := t.TempDir()
	err := runInit([]string{"--dir", dir, "--name", "lh1", "--public-host", "127.0.0.1", "--yes", "--service"},
		strings.NewReader(""), &out, &errOut)
	if err == nil {
		t.Fatal("service install overwrote a unit serving another directory")
	}
	if !strings.Contains(err.Error(), "already serves") {
		t.Fatalf("unexpected collision error: %v", err)
	}
	if lighthouse.Exists(dir) {
		t.Fatal("collision created lighthouse state before failing")
	}
}
