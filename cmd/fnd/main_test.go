package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/provider"
	"github.com/basilyes/friends_network/internal/userservice"
)

// errReader fails if initialization ever reads from input.
type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("unexpected read") }

func TestDefaultDirHonorsEnv(t *testing.T) {
	t.Setenv("FND_DIR", "/srv/provider")
	if got := defaultDir(); got != "/srv/provider" {
		t.Fatalf("defaultDir() = %q, want FND_DIR", got)
	}
	t.Setenv("FND_DIR", "")
	t.Setenv("XDG_DATA_HOME", "/xdg/data")
	if got, want := defaultDir(), filepath.Join("/xdg/data", "friendsnet", "provider"); got != want {
		t.Fatalf("defaultDir() = %q, want %q", got, want)
	}
}

func TestInitInteractiveUsesDefaults(t *testing.T) {
	original := isTerminal
	t.Cleanup(func() { isTerminal = original })
	isTerminal = func(io.Reader, io.Writer) bool { return true }

	var out, errOut bytes.Buffer
	dir := t.TempDir()
	// Accept the name, directory, and admin-address defaults, decline a
	// generated password, and enter one explicitly.
	input := "\n\n\nn\npassword123\n"
	if err := runInit([]string{"--dir", dir, "--no-service"}, strings.NewReader(input), &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if !provider.Exists(dir) {
		t.Fatal("interactive init did not create the provider")
	}
	if !strings.Contains(out.String(), "Provider initialized") {
		t.Fatalf("missing success output:\n%s", out.String())
	}
}

func TestInitYesSuppressesPromptsOnTerminal(t *testing.T) {
	original := isTerminal
	t.Cleanup(func() { isTerminal = original })
	isTerminal = func(io.Reader, io.Writer) bool { return true }

	var out, errOut bytes.Buffer
	dir := t.TempDir()
	if err := runInit([]string{"--dir", dir, "--password", "password123", "--yes", "--no-service"},
		errReader{}, &out, &errOut); err != nil {
		t.Fatalf("--yes read from input: %v", err)
	}
	if !provider.Exists(dir) {
		t.Fatal("provider was not initialized")
	}
}

func TestInitNonInteractiveDoesNotPrompt(t *testing.T) {
	var out, errOut bytes.Buffer
	dir := t.TempDir()
	err := runInit([]string{"--dir", dir, "--name", "Alice", "--password", "password123", "--no-service"},
		errReader{}, &out, &errOut)
	if err != nil {
		t.Fatalf("init read from non-terminal input or failed: %v", err)
	}
	if !provider.Exists(dir) {
		t.Fatal("provider was not initialized")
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
	if err := runInit([]string{"--dir", dir, "--password", "password123", "--yes", "--no-service"}, strings.NewReader(""), &out, &errOut); err != nil {
		t.Fatal(err)
	}
}

func TestInitServiceFlagRunsInstall(t *testing.T) {
	original := newInstaller
	t.Cleanup(func() { newInstaller = original })
	var calls [][]string
	newInstaller = func() (*userservice.Installer, error) {
		return &userservice.Installer{
			Dir:  t.TempDir(),
			User: "tester",
			Run: func(_ context.Context, name string, args ...string) error {
				calls = append(calls, append([]string{name}, args...))
				return nil
			},
		}, nil
	}

	var out, errOut bytes.Buffer
	dir := t.TempDir()
	if err := runInit([]string{"--dir", dir, "--password", "password123", "--yes", "--service"}, strings.NewReader(""), &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if len(calls) < 2 {
		t.Fatalf("--service did not run the expected commands: %v", calls)
	}
	if got := strings.Join(calls[1], " "); !strings.Contains(got, "enable --now friendsnet-provider.service") {
		t.Fatalf("service was not enabled: %v", calls)
	}
}

func TestInitKeepsExistingProviderIdentity(t *testing.T) {
	dir := t.TempDir()
	var out, errOut bytes.Buffer
	if err := runInit([]string{"--dir", dir, "--password", "password123", "--yes", "--no-service"}, strings.NewReader(""), &out, &errOut); err != nil {
		t.Fatal(err)
	}
	svc, err := provider.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	firstID := svc.Provider().ID
	svc.Close()

	out.Reset()
	errOut.Reset()
	if err := runInit([]string{"--dir", dir, "--password", "other", "--yes", "--no-service"}, strings.NewReader(""), &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "keeping its identity") {
		t.Fatalf("re-init did not announce identity preservation:\n%s", out.String())
	}
	svc, err = provider.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	if svc.Provider().ID != firstID {
		t.Fatalf("provider identity changed: %s -> %s", firstID, svc.Provider().ID)
	}
}

func TestInitServiceAndNoServiceConflict(t *testing.T) {
	var out, errOut bytes.Buffer
	if err := runInit([]string{"--dir", t.TempDir(), "--service", "--no-service"}, strings.NewReader(""), &out, &errOut); err == nil {
		t.Fatal("conflicting service flags accepted")
	}
}

func TestInitInteractiveServiceConfirmInstalls(t *testing.T) {
	originalIsTerminal, originalInstaller := isTerminal, newInstaller
	t.Cleanup(func() { isTerminal, newInstaller = originalIsTerminal, originalInstaller })
	isTerminal = func(io.Reader, io.Writer) bool { return true }
	var calls [][]string
	newInstaller = func() (*userservice.Installer, error) {
		return &userservice.Installer{
			Dir:  t.TempDir(),
			User: "tester",
			Run: func(_ context.Context, name string, args ...string) error {
				calls = append(calls, append([]string{name}, args...))
				return nil
			},
		}, nil
	}

	var out, errOut bytes.Buffer
	dir := t.TempDir()
	// Accept the name, directory, and admin-address defaults, take the
	// generated password, and confirm the service install prompt.
	input := "\n\n\ny\ny\n"
	if err := runInit([]string{"--dir", dir}, strings.NewReader(input), &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if len(calls) < 2 {
		t.Fatalf("service confirm did not install the service: %v", calls)
	}
	if got := strings.Join(calls[1], " "); !strings.Contains(got, "enable --now friendsnet-provider.service") {
		t.Fatalf("service was not enabled: %v", calls)
	}
}

func TestInitInteractiveReInitSkipsSetupPrompts(t *testing.T) {
	original := isTerminal
	t.Cleanup(func() { isTerminal = original })
	isTerminal = func(io.Reader, io.Writer) bool { return true }

	dir := t.TempDir()
	var out, errOut bytes.Buffer
	if err := runInit([]string{"--dir", dir, "--password", "password123", "--yes", "--no-service"}, strings.NewReader(""), &out, &errOut); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	errOut.Reset()
	// Accept the name and directory defaults; no setup prompts may follow.
	// Reading past the provided lines fails, so an unexpected prompt errors.
	if err := runInit([]string{"--dir", dir, "--no-service"}, strings.NewReader("\n\n"), &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "keeping its identity") {
		t.Fatalf("re-init did not announce identity preservation:\n%s", out.String())
	}
	for _, unexpected := range []string{"Admin address", "Generate a strong admin password"} {
		if strings.Contains(out.String(), unexpected) {
			t.Fatalf("re-init prompted for %q:\n%s", unexpected, out.String())
		}
	}
}

func TestInitPrintsAgentGuidance(t *testing.T) {
	var out, errOut bytes.Buffer
	dir := t.TempDir()
	if err := runInit([]string{"--dir", dir, "--password", "password123", "--yes", "--no-service"}, strings.NewReader(""), &out, &errOut); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"fn join", "sudo systemctl enable --now friendsnet-agent"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("init output missing agent guidance %q:\n%s", want, out.String())
		}
	}
}

func TestInitServiceRefusesUnitCollision(t *testing.T) {
	unitDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", unitDir)
	if err := os.MkdirAll(filepath.Join(unitDir, "systemd", "user"), 0o755); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	unit := filepath.Join(unitDir, "systemd", "user", "friendsnet-provider.service")
	content := "[Unit]\nDescription=other\n\n[Service]\nExecStart=/usr/local/bin/fnd serve --dir " + other + "\n"
	if err := os.WriteFile(unit, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	dir := t.TempDir()
	err := runInit([]string{"--dir", dir, "--password", "password123", "--yes", "--service"}, strings.NewReader(""), &out, &errOut)
	if err == nil {
		t.Fatal("service install overwrote a unit serving another directory")
	}
	if !strings.Contains(err.Error(), "already serves") {
		t.Fatalf("unexpected collision error: %v", err)
	}
	if provider.Exists(dir) {
		t.Fatal("collision created provider state before failing")
	}
}

func captureStdout(t *testing.T, fn func() error) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	ferr := fn()
	w.Close()
	os.Stdout = old
	b, _ := io.ReadAll(r)
	if ferr != nil {
		t.Fatal(ferr)
	}
	return string(b)
}

func TestLighthouseListShowsRegistrationAndInstanceIDs(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if _, err := provider.Init(ctx, provider.InitOptions{Dir: dir, ProviderName: "Alice",
		AdminPassword: "password123", AdminAddr: "127.0.0.1:0"}); err != nil {
		t.Fatal(err)
	}
	svc, err := provider.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	n, err := svc.CreateNetwork(ctx, "family", nil)
	if err != nil {
		t.Fatal(err)
	}
	rec := provider.LighthouseRecord{
		ID: "lh_local", InstanceID: "lh_instance", NetworkID: n.ID, ProviderID: svc.Provider().ID,
		IdentityPubKey: "identity", TransferAddress: "lh.example:20000", TransferPort: 20000,
		UnderlayAddress: "lh.example:6001", UDPPort: 6001, NebulaPubKey: "neb",
		Status: "ready", CreatedAt: time.Now(),
	}
	if err := svc.Store().CreateLighthouse(ctx, rec); err != nil {
		t.Fatal(err)
	}
	svc.Close()

	out := captureStdout(t, func() error {
		return cmdLighthouse([]string{"ls", "--dir", dir})
	})
	if !strings.Contains(out, "lh_local") || !strings.Contains(out, "instance=lh_instance") {
		t.Fatalf("lighthouse listing does not show both identifiers:\n%s", out)
	}
}
