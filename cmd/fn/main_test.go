package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/agent"
	"github.com/basilyes/friends_network/internal/agentconfig"
	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/hostwire"
	"github.com/basilyes/friends_network/internal/ids"
	"github.com/basilyes/friends_network/internal/invite"
	"github.com/basilyes/friends_network/internal/pki"
)

// deadLoopbackAddr returns a loopback address with nothing listening on it.
func deadLoopbackAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return addr
}

// captureStdout runs fn with os.Stdout replaced by a pipe and returns what it
// printed.
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	return captureWriter(t, &os.Stdout, fn)
}

// captureStderr runs fn with os.Stderr replaced by a pipe and returns what it
// printed.
func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	return captureWriter(t, &os.Stderr, fn)
}

func captureWriter(t *testing.T, target **os.File, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := *target
	*target = w
	defer func() {
		*target = old
		w.Close()
	}()
	done := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(r)
		r.Close()
		done <- string(b)
	}()
	fn()
	w.Close()
	return <-done
}

// runCaptured runs one fn command and captures its standard output.
func runCaptured(t *testing.T, args []string) (string, error) {
	t.Helper()
	var out string
	var err error
	out = captureStdout(t, func() { err = run(args) })
	return out, err
}

// withStdin replaces os.Stdin with input for the duration of fn.
func withStdin(t *testing.T, input string, fn func()) {
	t.Helper()
	old := os.Stdin
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdin = r
	defer func() {
		os.Stdin = old
		r.Close()
	}()
	if _, err := w.WriteString(input); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	fn()
}

// cliInviteLink encodes a structurally valid invite for Alice/family whose
// transfer endpoint is endpoint.
func cliInviteLink(t *testing.T, endpoint string) string {
	t.Helper()
	inv := apiv1.Invite{APIVersion: apiv1.Version, Token: "t", ProviderID: "p", ProviderName: "Alice",
		NetworkID: "n", NetworkName: "family", ControlPlaneFingerprint: "sha256:cp",
		ControlPlanePublicKey: "cp-key", InviteEncryptionPublicKey: "enc-key", CAFingerprint: "sha256:ca",
		TransferEndpoints: []apiv1.TransferEndpoint{{LighthouseID: "lh", Address: endpoint}},
		ExpiresAt:         time.Now().Add(time.Hour)}
	link, err := invite.Encode(inv)
	if err != nil {
		t.Fatal(err)
	}
	return link
}

// cliState is a provider state that passes agent.ValidateState.
func cliState() *apiv1.State {
	return &apiv1.State{
		APIVersion: apiv1.Version, ProviderID: "p", ProviderName: "Alice",
		NetworkID: "n", NetworkName: "family", ControlPlaneFingerprint: "sha256:cp",
		AllowedCIDRs:  []string{"fd12:3456:789a::/64"},
		GroupsCatalog: []string{"friends"}, Hosts: []string{"laptop", "desktop"},
		Membership: apiv1.Membership{HostID: "host_1", HostName: "laptop",
			OverlayIPs: []string{"fd12:3456:789a::5/128"}, Groups: []string{"friends"},
			CertPEM: "cert", CABundlePEM: []string{"ca"}, CertFingerprint: "fp",
			NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour)},
		Lighthouses:       []apiv1.Lighthouse{{ID: "lh1", OverlayIPs: []string{"fd12:3456:789a::1/128"}, Underlay: "lh.example:4242"}},
		TransferEndpoints: []apiv1.TransferEndpoint{{LighthouseID: "lh1", Address: "lh.example:20001"}},
		Revision:          2,
	}
}

// seedAgent opens an agent directory holding one Alice/family membership with
// applied state, its provider record, and membership key material. mutate may
// adjust records or guardrails before the config is saved.
func seedAgent(t *testing.T, mutate func(a *agent.Agent)) string {
	t.Helper()
	dir := t.TempDir()
	a, err := agent.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	st := cliState()
	if _, err := a.Keys.MembershipKey("p-n"); err != nil {
		t.Fatal(err)
	}
	a.Cfg.Memberships = append(a.Cfg.Memberships, agentconfig.Membership{
		Key: "p-n", ProviderID: "p", NetworkID: "n", NetworkName: "family",
		HostName: "laptop", TUN: "fn0", Service: "friendsnet-nebula@p-n.service",
		Revision: st.Revision, OverlayIPs: st.Membership.OverlayIPs, Groups: st.Membership.Groups,
		State: st,
	})
	a.Cfg.Providers = append(a.Cfg.Providers, agentconfig.Provider{
		ID: "p", Name: "Alice", NetworkID: "n", NetworkName: "family",
		ControlPlaneFingerprint: "sha256:cp", CAFingerprint: "sha256:ca",
		TransferEndpoints: st.TransferEndpoints,
	})
	if mutate != nil {
		mutate(a)
	}
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	return dir
}

// setDefaultDirBase points the built-in default directory at dir with FN_DIR
// unset, restoring the production value when the test ends.
func setDefaultDirBase(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("FN_DIR", "")
	old := defaultDirBase
	defaultDirBase = dir
	t.Cleanup(func() { defaultDirBase = old })
}

func TestDefaultDirHonorsEnv(t *testing.T) {
	old := defaultDirBase
	t.Cleanup(func() { defaultDirBase = old })
	if old != defaultAgentDir {
		t.Fatalf("defaultDirBase initialized to %q, want %q", old, defaultAgentDir)
	}

	t.Setenv("FN_DIR", "")
	if got := defaultDir(); got != defaultAgentDir {
		t.Fatalf("defaultDir() = %q, want %q", got, defaultAgentDir)
	}
	t.Setenv("FN_DIR", "/srv/fn")
	if got := defaultDir(); got != "/srv/fn" {
		t.Fatalf("defaultDir() = %q, want FN_DIR", got)
	}
}

func TestDefaultDirMatchesInstalledUnitDataDir(t *testing.T) {
	old := defaultDirBase
	t.Cleanup(func() { defaultDirBase = old })
	if old != defaultAgentDir {
		t.Fatalf("defaultDirBase initialized to %q, want %q", old, defaultAgentDir)
	}
	t.Setenv("FN_DIR", "")

	tmpl, err := os.ReadFile(filepath.Join("..", "..", "deploy", "systemd", "friendsnet-agent.service.in"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(tmpl), "ExecStart=@BINARY@ daemon --dir @DATA_DIR@") {
		t.Fatalf("agent unit template does not run daemon with --dir @DATA_DIR@:\n%s", tmpl)
	}

	install, err := os.ReadFile(filepath.Join("..", "..", "deploy", "install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	matches := regexp.MustCompile(`"@DATA_DIR@"\s+(/\S+)`).FindAllStringSubmatch(string(install), -1)
	if len(matches) == 0 {
		t.Fatal("deploy/install.sh does not render @DATA_DIR@")
	}
	for _, m := range matches {
		if m[1] != defaultAgentDir {
			t.Fatalf("deploy/install.sh renders @DATA_DIR@ as %q, want %q", m[1], defaultAgentDir)
		}
	}
	if got := defaultDir(); got != defaultAgentDir {
		t.Fatalf("defaultDir() = %q, installer renders @DATA_DIR@ as %q", got, defaultAgentDir)
	}

	usageText := captureStderr(t, func() { usage() })
	if !strings.Contains(usageText, defaultAgentDir) || !strings.Contains(usageText, "$FN_DIR") {
		t.Fatalf("usage() does not document the default directory %q with $FN_DIR:\n%s", defaultAgentDir, usageText)
	}

	for _, rel := range []string{
		filepath.Join("..", "..", "docs", "units", "fn", "calls", "cli.md"),
		filepath.Join("..", "..", "docs", "units", "fn", "setup.md"),
	} {
		doc, err := os.ReadFile(rel)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(doc), defaultAgentDir) {
			t.Fatalf("%s does not document the default directory %q", rel, defaultAgentDir)
		}
	}
}

// startTransferFake serves every connection with handle, mimicking a
// lighthouse transfer endpoint.
func startTransferFake(t *testing.T, handle func(conn net.Conn)) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go handle(conn)
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return ln.Addr().String()
}

// sealStateEntry signs and encrypts st the way the provider does, so the
// agent's enrollment client can open it.
func sealStateEntry(t *testing.T, cp *pki.ControlPlane, nebPub []byte, devKey string, st *apiv1.State, revision int64) *apiv1.HostEntry {
	t.Helper()
	plain, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	hostID := st.Membership.HostID
	aad := pki.StateEnvelopeAAD(st.ProviderID, st.NetworkID, hostID, devKey, revision)
	box, err := pki.SealTo(nebPub, plain, aad)
	if err != nil {
		t.Fatal(err)
	}
	env := apiv1.StateEnvelope{ProviderID: st.ProviderID, NetworkID: st.NetworkID, HostID: hostID,
		DeviceKey: devKey, Revision: revision, StateID: pki.StateID(box.Ciphertext),
		EphemeralPublicKey: box.EphemeralPublicKey, Nonce: box.Nonce, Ciphertext: box.Ciphertext}
	sig, err := cp.Sign([]byte(pki.StateEnvelopeCanonical(env)))
	if err != nil {
		t.Fatal(err)
	}
	env.Signature = base64.StdEncoding.EncodeToString(sig)
	return &apiv1.HostEntry{DeviceKey: devKey, HostID: hostID, Revision: revision, StateID: env.StateID,
		IssuedAt: time.Now(), Envelope: env}
}

// startEnrollFake starts a minimal fake lighthouse that answers an enrollment
// with st and returns the matching invite and encoded link.
func startEnrollFake(t *testing.T, st *apiv1.State) (*apiv1.Invite, string) {
	t.Helper()
	master, err := pki.NewMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	cp, err := pki.NewControlPlane("alice", master, time.Now().Add(-time.Minute), time.Now().AddDate(1, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	invPub, invPriv, err := pki.GenerateNebulaKey()
	if err != nil {
		t.Fatal(err)
	}
	st.ControlPlaneFingerprint = "sha256:cp"
	st.ControlPlanePublicKey = cp.SigningPublicKey()
	inv := &apiv1.Invite{
		APIVersion: apiv1.Version, Token: "tok-join", ProviderID: st.ProviderID, ProviderName: st.ProviderName,
		NetworkID: st.NetworkID, NetworkName: st.NetworkName,
		ControlPlaneFingerprint: "sha256:cp", ControlPlanePublicKey: cp.SigningPublicKey(),
		InviteEncryptionPublicKey: base64.StdEncoding.EncodeToString(invPub),
		CAFingerprint:             "sha256:ca",
		TransferEndpoints:         []apiv1.TransferEndpoint{{LighthouseID: "lh", Address: "127.0.0.1:1"}},
		ExpiresAt:                 time.Now().Add(time.Hour),
	}
	addr := startTransferFake(t, func(conn net.Conn) {
		defer conn.Close()
		var auth apiv1.HostAuth
		if err := hostwire.ReadJSON(conn, &auth); err != nil {
			return
		}
		blob, err := hostwire.ReadBlob(conn)
		if err != nil {
			return
		}
		var box apiv1.SealedBox
		if err := json.Unmarshal(blob, &box); err != nil {
			return
		}
		plain, err := pki.OpenBox(invPriv, box, pki.InviteAcceptanceAAD(inv.ProviderID, inv.NetworkID, ids.HashToken(inv.Token)))
		if err != nil {
			return
		}
		var acc apiv1.InviteAcceptance
		if err := apiv1.DecodeStrictBytes(plain, &acc); err != nil {
			return
		}
		nebPub, err := pki.ParseNebulaPublicPEM([]byte(acc.NebulaPublicKey))
		if err != nil {
			return
		}
		entry := sealStateEntry(t, cp, nebPub, acc.DevicePublicKey, st, st.Revision)
		resultPlain, err := json.Marshal(apiv1.EnrollmentResult{OK: true, Entry: entry})
		if err != nil {
			return
		}
		sealed, err := pki.SealTo(nebPub, resultPlain, pki.EnrollmentResultAAD(acc.DevicePublicKey))
		if err != nil {
			return
		}
		_ = hostwire.WriteJSON(conn, apiv1.EnrollmentReply{Sealed: &sealed})
	})
	inv.TransferEndpoints[0].Address = addr
	link, err := invite.Encode(*inv)
	if err != nil {
		t.Fatal(err)
	}
	return inv, link
}

// prepareCLIJoinDir configures an agent directory with hermetic service
// commands so a successful join does not touch systemd or Nebula.
func prepareCLIJoinDir(t *testing.T, dir string) {
	t.Helper()
	a, err := agent.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	a.Cfg.Guardrails.ConfigTestPath = "no-such-nebula-configtest-binary"
	a.Cfg.Guardrails.EnableCommand = "true %s"
	a.Cfg.Guardrails.DisableCommand = "true %s"
	a.Cfg.Guardrails.ReloadCommand = "true %s"
	a.Cfg.Guardrails.RestartCommand = "true %s"
	a.Cfg.Guardrails.StatusCommand = "echo active"
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
}

func TestJoinUsesDefaultDir(t *testing.T) {
	dir := t.TempDir()
	prepareCLIJoinDir(t, dir)
	setDefaultDirBase(t, dir)
	inv, link := startEnrollFake(t, cliState())

	out, err := runCaptured(t, []string{"join", "--yes",
		"--expected-cp", inv.ControlPlaneFingerprint,
		"--expected-ca", inv.CAFingerprint, link})
	if err != nil {
		t.Fatalf("join failed: %v", err)
	}
	if !strings.Contains(out, "joined Alice/family") {
		t.Fatalf("join output:\n%s", out)
	}
	cfg, err := agentconfig.Load(agentconfig.DefaultPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cfg.FindMembership("p", "n"); !ok {
		t.Fatalf("membership was not persisted under the default directory: %+v", cfg.Memberships)
	}
	if _, ok := cfg.FindProvider("p", "n"); !ok {
		t.Fatalf("provider was not persisted under the default directory: %+v", cfg.Providers)
	}
	for _, rel := range []string{
		filepath.Join("memberships", "p-n", "nebula.key"),
		filepath.Join("memberships", "p-n", "config.yml"),
		filepath.Join("memberships", "p-n", "host.crt"),
		filepath.Join("memberships", "p-n", "ca.crt"),
	} {
		if _, statErr := os.Stat(filepath.Join(dir, rel)); statErr != nil {
			t.Fatalf("default-directory join state %s missing: %v", rel, statErr)
		}
	}
}

func TestCommandsUseDefaultDirWhenDirUnset(t *testing.T) {
	t.Run("status", func(t *testing.T) {
		dir := seedAgent(t, nil)
		setDefaultDirBase(t, dir)
		out, err := runCaptured(t, []string{"status"})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "Alice/family") {
			t.Fatalf("status did not read the default directory:\n%s", out)
		}
	})
	t.Run("provider ls", func(t *testing.T) {
		dir := seedAgent(t, nil)
		setDefaultDirBase(t, dir)
		out, err := runCaptured(t, []string{"provider", "ls"})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "Alice") {
			t.Fatalf("provider ls did not read the default directory:\n%s", out)
		}
	})
	t.Run("sync", func(t *testing.T) {
		dead := deadLoopbackAddr(t)
		dir := seedAgent(t, func(a *agent.Agent) {
			a.Cfg.Providers[0].TransferEndpoints = []apiv1.TransferEndpoint{{LighthouseID: "lh", Address: dead}}
		})
		setDefaultDirBase(t, dir)
		out, err := runCaptured(t, []string{"sync"})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "p-n\tprovider unreachable") {
			t.Fatalf("sync did not read the default directory:\n%s", out)
		}
	})
	t.Run("leave", func(t *testing.T) {
		dir := seedAgent(t, func(a *agent.Agent) {
			a.Cfg.Guardrails.DisableCommand = "true %s"
		})
		setDefaultDirBase(t, dir)
		out, err := runCaptured(t, []string{"leave", "Alice/family"})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "left Alice/family") {
			t.Fatalf("leave did not read the default directory:\n%s", out)
		}
	})
	t.Run("expose", func(t *testing.T) {
		dir := seedAgent(t, func(a *agent.Agent) {
			a.Cfg.Guardrails.ConfigTestPath = "no-such-nebula-configtest-binary"
			a.Cfg.Guardrails.ReloadCommand = "true %s"
			a.Cfg.Guardrails.RestartCommand = "true %s"
			a.Cfg.Guardrails.EnableCommand = "true %s"
			a.Cfg.Guardrails.DisableCommand = "true %s"
			a.Cfg.Guardrails.StatusCommand = "echo active"
		})
		setDefaultDirBase(t, dir)
		out, err := runCaptured(t, []string{"expose", "add", "--network", "family",
			"--service", "ssh", "--port", "22", "--allow", "friends"})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "exposure added and applied") {
			t.Fatalf("expose did not read the default directory:\n%s", out)
		}
	})
}

func TestDirFlagOverridesEnv(t *testing.T) {
	flagDir := seedAgent(t, nil)
	envDir := t.TempDir()
	t.Setenv("FN_DIR", envDir)
	old := defaultDirBase
	defaultDirBase = t.TempDir()
	t.Cleanup(func() { defaultDirBase = old })

	out, err := runCaptured(t, []string{"status", "--dir", flagDir})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Alice/family") {
		t.Fatalf("--dir did not override FN_DIR:\n%s", out)
	}
	if _, statErr := os.Stat(filepath.Join(envDir, "config.json")); !os.IsNotExist(statErr) {
		t.Fatalf("FN_DIR directory was touched despite --dir: %v", statErr)
	}
}

func TestUnusableDefaultDirFailsWithoutCwdFallback(t *testing.T) {
	cwd := t.TempDir()
	isRoot := os.Geteuid() == 0
	var target string
	if isRoot {
		// Root bypasses permission bits, so block directory creation with a
		// regular-file parent instead of a read-only directory.
		block := filepath.Join(t.TempDir(), "not-a-directory")
		if err := os.WriteFile(block, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		target = filepath.Join(block, "agent")
	} else {
		parent := t.TempDir()
		if err := os.Chmod(parent, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(parent, 0o700) })
		target = filepath.Join(parent, "agent")
	}
	setDefaultDirBase(t, target)
	t.Chdir(cwd)

	err := run([]string{"status"})
	if err == nil {
		t.Fatal("status succeeded with an unusable default agent directory")
	}
	if !isRoot && !errors.Is(err, os.ErrPermission) {
		t.Fatalf("status error = %v, want a permission error", err)
	}
	if _, statErr := os.Stat(filepath.Join(cwd, "data", "fn")); !os.IsNotExist(statErr) {
		t.Fatalf("status created a CWD-relative ./data/fn directory: %v", statErr)
	}
}

func TestVersionCommand(t *testing.T) {
	out, err := runCaptured(t, []string{"version"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "fn ") {
		t.Fatalf("version output: %q", out)
	}
}

func TestRunDispatch(t *testing.T) {
	if err := run(nil); err == nil || !strings.Contains(err.Error(), "missing command") {
		t.Fatalf("empty invocation: %v", err)
	}
	for _, cmd := range []string{"help", "-h", "--help"} {
		if err := run([]string{cmd}); err != nil {
			t.Fatalf("%s: %v", cmd, err)
		}
	}
	if err := run([]string{"wat"}); err == nil || !strings.Contains(err.Error(), `unknown command "wat"`) {
		t.Fatalf("unknown command: %v", err)
	}
}

func TestJoinNonInteractiveRequiresBothPins(t *testing.T) {
	link := cliInviteLink(t, deadLoopbackAddr(t))
	cases := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{name: "no pins", args: []string{"--yes"}, wantErr: "requires both --expected-cp and --expected-ca"},
		{name: "only control plane", args: []string{"--yes", "--expected-cp", "sha256:cp"}, wantErr: "requires both --expected-cp and --expected-ca"},
		{name: "only CA", args: []string{"--yes", "--expected-ca", "sha256:ca"}, wantErr: "requires both --expected-cp and --expected-ca"},
		{name: "both pins proceed past validation", args: []string{"--yes", "--expected-cp", "sha256:cp", "--expected-ca", "sha256:ca"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			args := append([]string{"join", "--dir", dir}, tc.args...)
			args = append(args, link)
			err := run(args)
			if tc.wantErr != "" {
				// The gate must fire before any network dialing.
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("pin gate: %v", err)
				}
				return
			}
			// With both pins the flow continues until enrollment, which
			// fails on this synthetic invite's unusable encryption key.
			if err == nil {
				t.Fatal("synthetic enrollment succeeded")
			}
			if strings.Contains(err.Error(), "expected-cp") {
				t.Fatalf("stopped at the pin gate: %v", err)
			}
			if _, statErr := os.Stat(filepath.Join(dir, "memberships", "p-n", "nebula.key")); statErr != nil {
				t.Fatalf("membership keys were not prepared: %v", statErr)
			}
		})
	}
}

func TestJoinFingerprintMismatchStopsBeforeDialing(t *testing.T) {
	link := cliInviteLink(t, deadLoopbackAddr(t))
	cases := []struct {
		name    string
		flag    string
		value   string
		wantErr string
	}{
		{name: "CA pin", flag: "--expected-ca", value: "sha256:evil-ca", wantErr: "CA fingerprint mismatch"},
		{name: "control-plane pin", flag: "--expected-cp", value: "sha256:evil-cp", wantErr: "control-plane fingerprint mismatch"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"join", "--dir", t.TempDir(), "--yes"}
			if tc.flag == "--expected-ca" {
				args = append(args, "--expected-cp", "sha256:cp")
			} else {
				args = append(args, "--expected-ca", "sha256:ca")
			}
			args = append(args, tc.flag, tc.value, link)
			err := run(args)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("mismatched pin accepted: %v", err)
			}
		})
	}
}

func TestJoinRejectsMalformedInvite(t *testing.T) {
	cases := []struct {
		name    string
		url     string
		wantErr string
	}{
		{name: "no URL", url: "", wantErr: "usage: fn join URL"},
		{name: "not an invite payload", url: "hello", wantErr: "invite"},
		{name: "invalid base64 fragment", url: "friendsnet://join#!!!", wantErr: "invite"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"join", "--dir", t.TempDir(),
				"--yes", "--expected-cp", "sha256:cp", "--expected-ca", "sha256:ca"}
			if tc.url != "" {
				args = append(args, tc.url)
			}
			err := run(args)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("malformed invite accepted: %v", err)
			}
		})
	}
}

func TestJoinInteractivePreviewPrintsTrustAnchors(t *testing.T) {
	endpoint := deadLoopbackAddr(t)
	link := cliInviteLink(t, endpoint)
	dir := t.TempDir()
	var out string
	var err error
	withStdin(t, "n\n", func() {
		out = captureStdout(t, func() {
			err = run([]string{"join", "--dir", dir, link})
		})
	})
	if err == nil || !strings.Contains(err.Error(), "enrollment cancelled") {
		t.Fatalf("declined prompt: %v", err)
	}
	// The owner must see both trust anchors before anything is enrolled.
	for _, want := range []string{
		"Provider:            Alice",
		"Network:             family",
		"Control-plane pin:   sha256:cp",
		"CA fingerprint:      sha256:ca",
		"Transfer endpoints:  " + endpoint,
		"Enroll this device? [y/N]",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("preview output missing %q:\n%s", want, out)
		}
	}
	// Answering yes moves past the prompt; this synthetic invite then fails at
	// its unusable encryption key, still without touching the network.
	withStdin(t, "y\n", func() {
		out = captureStdout(t, func() {
			err = run([]string{"join", "--dir", dir, link})
		})
	})
	if err == nil {
		t.Fatal("synthetic enrollment succeeded")
	}
	if strings.Contains(err.Error(), "enrollment cancelled") {
		t.Fatalf("the yes answer did not move past the prompt: %v", err)
	}
}

func TestStatusCommand(t *testing.T) {
	out, err := runCaptured(t, []string{"status", "--dir", t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "no memberships") {
		t.Fatalf("empty status output:\n%s", out)
	}

	dir := seedAgent(t, nil)
	out, err = runCaptured(t, []string{"status", "--dir", dir})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Alice/family", "host: laptop", "tun: fn0",
		"service: friendsnet-nebula@p-n.service", "control-plane: sha256:cp", "ca: sha256:ca"} {
		if !strings.Contains(out, want) {
			t.Fatalf("status missing %q:\n%s", want, out)
		}
	}

	out, err = runCaptured(t, []string{"status", "--json", "--dir", dir})
	if err != nil {
		t.Fatal(err)
	}
	var st agent.Status
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		t.Fatalf("status JSON: %v\n%s", err, out)
	}
	if len(st.Providers) != 1 || st.Providers[0].Name != "Alice" {
		t.Fatalf("providers = %+v", st.Providers)
	}
	if len(st.Memberships) != 1 || st.Memberships[0].HostName != "laptop" {
		t.Fatalf("memberships = %+v", st.Memberships)
	}
}

func TestProviderLS(t *testing.T) {
	for _, bad := range [][]string{{"provider"}, {"provider", "bogus"}} {
		if err := run(bad); err == nil || !strings.Contains(err.Error(), "usage: fn provider ls") {
			t.Fatalf("provider args %v accepted: %v", bad, err)
		}
	}
	out, err := runCaptured(t, []string{"provider", "ls", "--dir", t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if out != "" {
		t.Fatalf("empty listing printed %q", out)
	}

	dir := seedAgent(t, nil)
	out, err = runCaptured(t, []string{"provider", "ls", "--dir", dir})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Alice", "family", "provider=p",
		"control-plane: sha256:cp", "ca: sha256:ca", "endpoints: lh.example:20001"} {
		if !strings.Contains(out, want) {
			t.Fatalf("provider ls missing %q:\n%s", want, out)
		}
	}
}

func TestSyncReportsUnreachableProvider(t *testing.T) {
	dead := deadLoopbackAddr(t)
	dir := t.TempDir()
	a, err := agent.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Keys.MembershipKey("p-n"); err != nil {
		t.Fatal(err)
	}
	a.Cfg.Memberships = append(a.Cfg.Memberships, agentconfig.Membership{
		Key: "p-n", ProviderID: "p", NetworkID: "n", NetworkName: "family",
	})
	a.Cfg.Providers = append(a.Cfg.Providers, agentconfig.Provider{
		ID: "p", Name: "Alice", NetworkID: "n",
		TransferEndpoints: []apiv1.TransferEndpoint{{LighthouseID: "lh", Address: dead}},
	})
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	out, err := runCaptured(t, []string{"sync", "--dir", dir})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "p-n\tprovider unreachable\trev=0") {
		t.Fatalf("unreachable membership not reported:\n%s", out)
	}
	out, err = runCaptured(t, []string{"sync", "--membership", "p-n", "--dir", dir})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "p-n\tprovider unreachable\trev=0") {
		t.Fatalf("membership filter lost the report:\n%s", out)
	}
	out, err = runCaptured(t, []string{"sync", "--membership", "other", "--dir", dir})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "p-n") {
		t.Fatalf("unknown membership filter still synced:\n%s", out)
	}
}

func TestLeaveCommand(t *testing.T) {
	dir := seedAgent(t, func(a *agent.Agent) {
		a.Cfg.Guardrails.DisableCommand = "true %s"
	})
	out, err := runCaptured(t, []string{"leave", "--dir", dir, "Alice/family"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "left Alice/family") {
		t.Fatalf("leave output: %q", out)
	}
	// A later invocation sees no membership at all.
	out, err = runCaptured(t, []string{"status", "--dir", dir})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "no memberships") {
		t.Fatalf("membership survived leave:\n%s", out)
	}
	if err := run([]string{"leave", "--dir", dir, "Bob/other"}); err == nil ||
		!strings.Contains(err.Error(), "membership Bob/other not found") {
		t.Fatalf("unknown membership left: %v", err)
	}
	if err := run([]string{"leave", "--dir", dir, "Alice"}); err == nil ||
		!strings.Contains(err.Error(), "usage: fn leave") {
		t.Fatalf("missing network accepted: %v", err)
	}
}

func TestExposeLifecycle(t *testing.T) {
	dir := seedAgent(t, func(a *agent.Agent) {
		// Keep the apply path hermetic: no nebula binary is looked up, and
		// reload and health commands succeed without systemd.
		a.Cfg.Guardrails.ConfigTestPath = "no-such-nebula-configtest-binary"
		a.Cfg.Guardrails.ReloadCommand = "true %s"
		a.Cfg.Guardrails.RestartCommand = "true %s"
		a.Cfg.Guardrails.EnableCommand = "true %s"
		a.Cfg.Guardrails.DisableCommand = "true %s"
		a.Cfg.Guardrails.StatusCommand = "echo active"
	})
	out, err := runCaptured(t, []string{"expose", "ls", "--dir", dir})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "ssh") {
		t.Fatalf("empty listing printed %q", out)
	}

	out, err = runCaptured(t, []string{"expose", "add", "--network", "family", "--service", "ssh",
		"--port", "22", "--allow", "friends", "--dir", dir})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "exposure added and applied") {
		t.Fatalf("add output: %q", out)
	}
	out, err = runCaptured(t, []string{"expose", "ls", "--dir", dir})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "family\tssh\t22/tcp\tallow=friends") {
		t.Fatalf("listing missing the new entry:\n%s", out)
	}
	cfgPath := filepath.Join(dir, "memberships", "p-n", "config.yml")
	cfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cfg), "port: 22") || !strings.Contains(string(cfg), `group: "friends"`) {
		t.Fatalf("exposure not rendered into the instance config:\n%s", cfg)
	}
	out, err = runCaptured(t, []string{"status", "--dir", dir})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "expose ssh 22/tcp to [friends]") {
		t.Fatalf("status does not report the effective exposure:\n%s", out)
	}

	// A group outside the provider catalog is refused and nothing is saved.
	err = run([]string{"expose", "add", "--network", "family", "--service", "web",
		"--port", "80", "--allow", "nope", "--dir", dir})
	if err == nil || !strings.Contains(err.Error(), "unknown group") {
		t.Fatalf("unknown group accepted: %v", err)
	}
	out, _ = runCaptured(t, []string{"expose", "ls", "--dir", dir})
	if strings.Contains(out, "web") {
		t.Fatalf("refused entry was saved:\n%s", out)
	}

	out, err = runCaptured(t, []string{"expose", "rm", "--network", "family", "--service", "ssh", "--dir", dir})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "removed 1 exposure(s)") {
		t.Fatalf("rm output: %q", out)
	}
	out, err = runCaptured(t, []string{"expose", "ls", "--dir", dir})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "ssh") {
		t.Fatalf("entry survived removal:\n%s", out)
	}
	cfg, err = os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(cfg), "port: 22") {
		t.Fatalf("instance config still carries the removed exposure:\n%s", cfg)
	}

	out, err = runCaptured(t, []string{"expose", "rm", "--network", "ghost", "--service", "ssh", "--dir", dir})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "removed 0 exposure(s)") {
		t.Fatalf("rm on an unknown network: %q", out)
	}

	if err := run([]string{"expose"}); err == nil || !strings.Contains(err.Error(), "expose subcommand required") {
		t.Fatalf("bare expose accepted: %v", err)
	}
	if err := run([]string{"expose", "bogus", "--dir", dir}); err == nil || !strings.Contains(err.Error(), "unknown expose subcommand") {
		t.Fatalf("unknown subcommand accepted: %v", err)
	}
}

func writeSwapConfigScript(t *testing.T, script, from, to string) {
	t.Helper()
	body := "#!/bin/sh\ncp '" + from + "' '" + to + "'\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
}

func TestExposeCommandsMergeWithConcurrentConfigChanges(t *testing.T) {
	scriptDir := t.TempDir()
	scriptPath := filepath.Join(scriptDir, "swap-config.sh")
	concurrentPath := filepath.Join(scriptDir, "concurrent.json")
	dir := seedAgent(t, func(a *agent.Agent) {
		a.Cfg.Guardrails.ConfigTestPath = "no-such-nebula-configtest-binary"
		a.Cfg.Guardrails.ReloadCommand = scriptPath
		a.Cfg.Guardrails.RestartCommand = "true %s"
		a.Cfg.Guardrails.EnableCommand = "true %s"
		a.Cfg.Guardrails.DisableCommand = "true %s"
		a.Cfg.Guardrails.StatusCommand = "echo active"
	})
	concurrent, err := agentconfig.Load(agentconfig.DefaultPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	concurrent.Guardrails.AllowedPorts = []int{80, 443}
	concurrent.UpsertProvider(agentconfig.Provider{ID: "q", Name: "Bob", NetworkID: "m", NetworkName: "lab"})
	concurrent.UpsertMembership(agentconfig.Membership{
		Key: agentconfig.MembershipKey("q", "m"), ProviderID: "q", NetworkID: "m",
		NetworkName: "lab", TUN: "fn2", Service: "svc-q",
	})
	if err := concurrent.Save(concurrentPath); err != nil {
		t.Fatal(err)
	}
	writeSwapConfigScript(t, scriptPath, concurrentPath, agentconfig.DefaultPath(dir))

	out, err := runCaptured(t, []string{"expose", "add", "--network", "family", "--service", "ssh",
		"--port", "22", "--allow", "friends", "--dir", dir})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "exposure added and applied") {
		t.Fatalf("expose add output: %q", out)
	}
	loaded, err := agentconfig.Load(agentconfig.DefaultPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := loaded.FindMembership("p", "n"); !ok {
		t.Fatal("target membership was lost by expose add")
	}
	if _, ok := loaded.FindMembership("q", "m"); !ok {
		t.Fatal("membership added concurrently was overwritten by expose add")
	}
	if _, ok := loaded.FindProvider("q", "m"); !ok {
		t.Fatal("provider added concurrently was overwritten by expose add")
	}
	if len(loaded.Guardrails.AllowedPorts) != 2 || loaded.Guardrails.AllowedPorts[0] != 80 {
		t.Fatalf("concurrent guardrail change lost by expose add: %v", loaded.Guardrails.AllowedPorts)
	}

	// Prepare a second concurrent change for rm, triggering it during Apply.
	concurrent, err = agentconfig.Load(agentconfig.DefaultPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	concurrent.Guardrails.DeniedPorts = []int{25}
	concurrent.UpsertProvider(agentconfig.Provider{ID: "z", Name: "Carol", NetworkID: "k", NetworkName: "ops"})
	concurrent.UpsertMembership(agentconfig.Membership{
		Key: agentconfig.MembershipKey("z", "k"), ProviderID: "z", NetworkID: "k",
		NetworkName: "ops", TUN: "fn3", Service: "svc-z",
	})
	if err := concurrent.Save(concurrentPath); err != nil {
		t.Fatal(err)
	}
	writeSwapConfigScript(t, scriptPath, concurrentPath, agentconfig.DefaultPath(dir))

	out, err = runCaptured(t, []string{"expose", "rm", "--network", "family", "--service", "ssh", "--dir", dir})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "removed 1 exposure(s)") {
		t.Fatalf("expose rm output: %q", out)
	}
	loaded, err = agentconfig.Load(agentconfig.DefaultPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := loaded.FindMembership("p", "n"); !ok {
		t.Fatal("target membership was lost by expose rm")
	}
	if _, ok := loaded.FindMembership("z", "k"); !ok {
		t.Fatal("membership added concurrently was overwritten by expose rm")
	}
	if _, ok := loaded.FindProvider("z", "k"); !ok {
		t.Fatal("provider added concurrently was overwritten by expose rm")
	}
	if len(loaded.Guardrails.DeniedPorts) != 1 || loaded.Guardrails.DeniedPorts[0] != 25 {
		t.Fatalf("concurrent guardrail change lost by expose rm: %v", loaded.Guardrails.DeniedPorts)
	}
}

func TestConcurrentExposeAddsPreserveBothMemberships(t *testing.T) {
	dir := seedAgent(t, func(a *agent.Agent) {
		a.Cfg.Guardrails.ConfigTestPath = "no-such-nebula-configtest-binary"
		a.Cfg.Guardrails.ReloadCommand = "true %s"
		a.Cfg.Guardrails.RestartCommand = "true %s"
		a.Cfg.Guardrails.EnableCommand = "true %s"
		a.Cfg.Guardrails.DisableCommand = "true %s"
		a.Cfg.Guardrails.StatusCommand = "echo active"
		lab := cliState()
		lab.NetworkID = "n2"
		lab.NetworkName = "lab"
		lab.AllowedCIDRs = []string{"fd12:3456:789b::/64"}
		lab.Membership.OverlayIPs = []string{"fd12:3456:789b::5/128"}
		lab.Lighthouses = []apiv1.Lighthouse{{ID: "lh2", OverlayIPs: []string{"fd12:3456:789b::1/128"}, Underlay: "lh.example:4242"}}
		lab.TransferEndpoints = []apiv1.TransferEndpoint{{LighthouseID: "lh2", Address: "lh.example:20002"}}
		if _, err := a.Keys.MembershipKey("p-n2"); err != nil {
			t.Fatal(err)
		}
		a.Cfg.Memberships = append(a.Cfg.Memberships, agentconfig.Membership{
			Key: "p-n2", ProviderID: "p", NetworkID: "n2", NetworkName: "lab",
			HostName: "desktop", TUN: "fn1", Service: "friendsnet-nebula@p-n2.service",
			Revision: lab.Revision, OverlayIPs: lab.Membership.OverlayIPs, Groups: lab.Membership.Groups,
			State: lab,
		})
		a.Cfg.Providers = append(a.Cfg.Providers, agentconfig.Provider{
			ID: "p", Name: "Alice", NetworkID: "n2", NetworkName: "lab",
			ControlPlaneFingerprint: "sha256:cp", CAFingerprint: "sha256:ca",
			TransferEndpoints: lab.TransferEndpoints,
		})
	})
	start := make(chan struct{})
	errs := make(chan error, 2)
	go func() {
		<-start
		errs <- run([]string{"expose", "add", "--network", "family", "--service", "ssh",
			"--port", "22", "--allow", "friends", "--dir", dir})
	}()
	go func() {
		<-start
		errs <- run([]string{"expose", "add", "--network", "lab", "--service", "web",
			"--port", "80", "--allow", "friends", "--dir", dir})
	}()
	close(start)
	for i := 0; i < 2; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("concurrent expose add failed: %v", err)
		}
	}
	e, err := agent.LoadExposure(agentconfig.ExposurePath(dir))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, x := range e.Expose {
		seen[x.Network+"/"+x.Service] = true
	}
	for _, want := range []string{"family/ssh", "lab/web"} {
		if !seen[want] {
			t.Fatalf("concurrent addition %s was lost: %+v", want, e.Expose)
		}
	}
	loaded, err := agentconfig.Load(agentconfig.DefaultPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Memberships) != 2 {
		t.Fatalf("memberships after concurrent expose = %+v", loaded.Memberships)
	}
	if _, ok := loaded.FindProvider("p", "n2"); !ok {
		t.Fatal("concurrent expose lost the second provider record")
	}
}

func TestNextDaemonWait(t *testing.T) {
	interval := 60 * time.Second
	cases := []struct {
		name        string
		allDown     bool
		backoff     time.Duration
		wantWait    time.Duration
		wantBackoff time.Duration
	}{
		{name: "first unreachable pass waits the interval", allDown: true, backoff: interval,
			wantWait: interval, wantBackoff: 2 * interval},
		{name: "backoff doubles", allDown: true, backoff: 2 * interval,
			wantWait: 2 * interval, wantBackoff: 4 * interval},
		{name: "backoff doubles from eight minutes", allDown: true, backoff: 8 * time.Minute,
			wantWait: 8 * time.Minute, wantBackoff: 16 * time.Minute},
		{name: "backoff stops growing at the cap", allDown: true, backoff: 16 * time.Minute,
			wantWait: 16 * time.Minute, wantBackoff: 16 * time.Minute},
		{name: "backoff at exactly the cap stays", allDown: true, backoff: daemonBackoffCap,
			wantWait: daemonBackoffCap, wantBackoff: daemonBackoffCap},
		{name: "a reachable membership resets the backoff", allDown: false, backoff: 16 * time.Minute,
			wantWait: interval, wantBackoff: interval},
		{name: "no memberships polls at the interval", allDown: false, backoff: interval,
			wantWait: interval, wantBackoff: interval},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wait, next := nextDaemonWait(tc.allDown, interval, tc.backoff)
			if wait != tc.wantWait {
				t.Fatalf("wait = %v, want %v", wait, tc.wantWait)
			}
			if next != tc.wantBackoff {
				t.Fatalf("backoff = %v, want %v", next, tc.wantBackoff)
			}
		})
	}
}

func TestDaemonArgumentValidation(t *testing.T) {
	if err := run([]string{"daemon", "--interval", "x", "--dir", t.TempDir()}); err == nil {
		t.Fatal("invalid interval accepted")
	}
	// An agent directory occupied by a regular file must fail before the
	// daemon loop starts.
	occupied := filepath.Join(t.TempDir(), "occupied")
	if err := os.WriteFile(occupied, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"daemon", "--dir", occupied}); err == nil {
		t.Fatal("unusable agent directory accepted")
	}
}

func TestCLIStringHelpers(t *testing.T) {
	if got := firstNonEmpty("", "unreachable"); got != "unreachable" {
		t.Fatalf("firstNonEmpty = %q", got)
	}
	if got := firstNonEmpty("provider refused", "unreachable"); got != "provider refused" {
		t.Fatalf("firstNonEmpty = %q", got)
	}
	if got := ifStr(true, " applied"); got != " applied" {
		t.Fatalf("ifStr = %q", got)
	}
	if got := ifStr(false, " applied"); got != "" {
		t.Fatalf("ifStr = %q", got)
	}
}
