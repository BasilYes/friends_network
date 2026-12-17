package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/provider"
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
	if err := runInit([]string{"--dir", dir}, strings.NewReader(input), &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if !provider.Exists(dir) {
		t.Fatal("interactive init did not create the provider")
	}
	if !strings.Contains(out.String(), "Provider initialized") {
		t.Fatalf("missing success output:\n%s", out.String())
	}
	for _, unexpected := range []string{"systemd", "service"} {
		if strings.Contains(strings.ToLower(out.String()), unexpected) {
			t.Fatalf("init offered service management %q:\n%s", unexpected, out.String())
		}
	}
}

func TestInitYesSuppressesPromptsOnTerminal(t *testing.T) {
	original := isTerminal
	t.Cleanup(func() { isTerminal = original })
	isTerminal = func(io.Reader, io.Writer) bool { return true }

	var out, errOut bytes.Buffer
	dir := t.TempDir()
	if err := runInit([]string{"--dir", dir, "--password", "password123", "--yes"},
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
	err := runInit([]string{"--dir", dir, "--name", "Alice", "--password", "password123"},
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

func TestInitRejectsRemovedServiceFlags(t *testing.T) {
	for _, flag := range []string{"--" + "service", "--no-" + "service"} {
		dir := t.TempDir()
		var out, errOut bytes.Buffer
		err := runInit([]string{"--dir", dir, "--password", "password123", "--yes", flag},
			strings.NewReader(""), &out, &errOut)
		if err == nil {
			t.Fatalf("%s was accepted", flag)
		}
		if provider.Exists(dir) {
			t.Fatalf("%s initialized a provider before failing", flag)
		}
	}
}

func TestInitDoesNotTouchUserUnits(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	dir := t.TempDir()
	var out, errOut bytes.Buffer
	if err := runInit([]string{"--dir", dir, "--password", "password123", "--yes"},
		strings.NewReader(""), &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(xdg, "systemd")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("fnd init touched the user unit directory: %v", err)
	}
}

func TestInitKeepsExistingProviderIdentity(t *testing.T) {
	dir := t.TempDir()
	var out, errOut bytes.Buffer
	if err := runInit([]string{"--dir", dir, "--password", "password123", "--yes"}, strings.NewReader(""), &out, &errOut); err != nil {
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
	if err := runInit([]string{"--dir", dir, "--password", "other", "--yes"}, strings.NewReader(""), &out, &errOut); err != nil {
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

func TestInitInteractiveReInitSkipsSetupPrompts(t *testing.T) {
	original := isTerminal
	t.Cleanup(func() { isTerminal = original })
	isTerminal = func(io.Reader, io.Writer) bool { return true }

	dir := t.TempDir()
	var out, errOut bytes.Buffer
	if err := runInit([]string{"--dir", dir, "--password", "password123", "--yes"}, strings.NewReader(""), &out, &errOut); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	errOut.Reset()
	// Accept the name and directory defaults; no setup or service prompts may
	// follow. Reading past the provided lines fails, so an unexpected prompt
	// errors.
	if err := runInit([]string{"--dir", dir}, strings.NewReader("\n\n"), &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "keeping its identity") {
		t.Fatalf("re-init did not announce identity preservation:\n%s", out.String())
	}
	for _, unexpected := range []string{"Admin address", "Generate a strong admin password", "systemd user service"} {
		if strings.Contains(out.String(), unexpected) {
			t.Fatalf("re-init prompted for %q:\n%s", unexpected, out.String())
		}
	}
}

func TestInitPrintsAgentGuidance(t *testing.T) {
	var out, errOut bytes.Buffer
	dir := t.TempDir()
	if err := runInit([]string{"--dir", dir, "--password", "password123", "--yes"}, strings.NewReader(""), &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "sudo fn join") {
		t.Fatalf("init output missing agent guidance %q:\n%s", "sudo fn join", out.String())
	}
	if strings.Contains(out.String(), "systemctl start friendsnet-agent") {
		t.Fatalf("init output still asks to start the agent manually:\n%s", out.String())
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

func TestPrintAdminEndpointHTTPS(t *testing.T) {
	var out bytes.Buffer
	printAdminEndpoint(&out, provider.AdminTransportInfo{
		Addr:        "127.0.0.1:8444",
		HTTPS:       true,
		Fingerprint: "sha256:abc123",
		SANs:        []string{"127.0.0.1", "localhost"},
		Generated:   true,
	})
	got := out.String()
	for _, want := range []string{
		"admin  https://127.0.0.1:8444 (self-signed, sha256:abc123)",
		"admin certificate SANs: 127.0.0.1, localhost",
		"admin certificate generated (self-signed)",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("https admin output missing %q:\n%s", want, got)
		}
	}

	out.Reset()
	printAdminEndpoint(&out, provider.AdminTransportInfo{
		Addr:        "127.0.0.1:8444",
		HTTPS:       true,
		Fingerprint: "sha256:def456",
		SANs:        []string{"localhost"},
		Generated:   true,
		Regenerated: true,
	})
	got = out.String()
	if !strings.Contains(got, "admin certificate regenerated (self-signed)") {
		t.Fatalf("regenerated output lacks regeneration message:\n%s", got)
	}
	if strings.Contains(got, "admin certificate generated (self-signed)") {
		t.Fatalf("regenerated output printed the first-generation message:\n%s", got)
	}
}

func TestPrintAdminEndpointPlainHTTPWarning(t *testing.T) {
	var out bytes.Buffer
	printAdminEndpoint(&out, provider.AdminTransportInfo{Addr: "127.0.0.1:8444", HTTPS: false})
	got := out.String()
	for _, want := range []string{
		"admin  http://127.0.0.1:8444 (plain HTTP)",
		"warning:",
		"admin_public_url",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("plain HTTP admin output missing %q:\n%s", want, got)
		}
	}
}

func TestInitHelpDescribesAdminListener(t *testing.T) {
	var out, errOut bytes.Buffer
	err := runInit([]string{"--help"}, strings.NewReader(""), &out, &errOut)
	if !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("runInit --help error = %v, want flag.ErrHelp", err)
	}
	help := errOut.String()
	if strings.Contains(help, "loopback admin address") {
		t.Fatalf("init help still claims loopback-only admin address:\n%s", help)
	}
	if !strings.Contains(help, "admin listener address") {
		t.Fatalf("init help lacks admin listener description:\n%s", help)
	}
}
