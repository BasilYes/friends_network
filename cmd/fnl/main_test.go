package main

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/basilyes/friends_network/internal/lighthouse"
)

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

func TestInitCommandRemoved(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FNL_DIR", dir)
	for _, args := range [][]string{
		{"init"},
		{"init", "--public-host", "127.0.0.1"},
	} {
		err := run(args)
		if err == nil {
			t.Fatalf("%v was accepted", args)
		}
		if !strings.Contains(err.Error(), "unknown command") {
			t.Fatalf("%v error = %v, want unknown command", args, err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("removed init command created files: %v", entries)
	}
}

func TestServeMissingConfigIsActionableAndCreatesNoState(t *testing.T) {
	dir := t.TempDir()
	err := run([]string{"serve", "--dir", dir})
	if err == nil {
		t.Fatal("serve succeeded without config.json")
	}
	configPath := lighthouse.Layout(dir).ConfigPath
	for _, want := range []string{configPath, lighthouse.MinimalConfigExample, "public_host"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("missing-config error %q does not mention %q", err, want)
		}
	}
	if lighthouse.Exists(dir) {
		t.Fatal("serve without config created state")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("serve without config created files: %v", entries)
	}
}

func TestServeInitializesStateOnFirstRunAndReusesIt(t *testing.T) {
	// Occupy the claim address so serve initializes state and then fails to
	// bind, letting the test inspect the first-run result without blocking.
	blocked, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer blocked.Close()

	dir := t.TempDir()
	cfg := lighthouse.DefaultConfig("lh-test", "127.0.0.1")
	cfg.ClaimAddr = blocked.Addr().String()
	cfg.AdminAddr = "127.0.0.1:0"
	if err := cfg.Save(lighthouse.Layout(dir).ConfigPath); err != nil {
		t.Fatal(err)
	}
	configBefore, err := os.ReadFile(lighthouse.Layout(dir).ConfigPath)
	if err != nil {
		t.Fatal(err)
	}

	if err := run([]string{"serve", "--dir", dir}); err == nil {
		t.Fatal("serve succeeded on an occupied claim address")
	}
	if !lighthouse.Exists(dir) {
		t.Fatal("first serve did not create state.json")
	}
	st, err := lighthouse.LoadState(lighthouse.Layout(dir).StatePath)
	if err != nil {
		t.Fatal(err)
	}
	if st.InstanceID == "" || st.TLSPin == "" || st.IdentityPrivPEM == "" || st.NebulaPrivPEM == "" {
		t.Fatalf("first serve wrote incomplete state: %+v", st)
	}
	if st.ClaimCodeHash != "" {
		t.Fatal("first serve generated a claim code")
	}
	stateBefore, err := os.ReadFile(lighthouse.Layout(dir).StatePath)
	if err != nil {
		t.Fatal(err)
	}
	configAfter, err := os.ReadFile(lighthouse.Layout(dir).ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(configBefore) != string(configAfter) {
		t.Fatal("serve rewrote config.json")
	}

	if err := run([]string{"serve", "--dir", dir}); err == nil {
		t.Fatal("repeat serve succeeded on an occupied claim address")
	}
	stateAfter, err := os.ReadFile(lighthouse.Layout(dir).StatePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(stateBefore) != string(stateAfter) {
		t.Fatal("repeat serve rewrote existing state")
	}
}

func TestStatusBeforeServeReportsNotInitialized(t *testing.T) {
	dir := t.TempDir()
	cfg := lighthouse.DefaultConfig("lh-test", "127.0.0.1")
	cfg.ClaimAddr = "127.0.0.1:1"
	cfg.AdminAddr = "127.0.0.1:1"
	if err := cfg.Save(lighthouse.Layout(dir).ConfigPath); err != nil {
		t.Fatal(err)
	}
	err := cmdStatus([]string{"--dir", dir})
	if err == nil {
		t.Fatal("status succeeded before serve")
	}
	for _, want := range []string{"not initialized", "fnl serve"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("status error %q does not mention %q", err, want)
		}
	}
	if lighthouse.Exists(dir) {
		t.Fatal("status before serve created state")
	}
}

func TestDirFlagOverridesEnvironment(t *testing.T) {
	envDir := t.TempDir()
	flagDir := t.TempDir()
	t.Setenv("FNL_DIR", envDir)
	t.Setenv("XDG_DATA_HOME", filepath.Join(envDir, "xdg"))

	err := run([]string{"serve", "--dir", flagDir})
	if err == nil {
		t.Fatal("serve succeeded without config.json")
	}
	if !strings.Contains(err.Error(), filepath.Join(flagDir, "config.json")) {
		t.Fatalf("--dir did not override FNL_DIR: %v", err)
	}
	if strings.Contains(err.Error(), envDir) {
		t.Fatalf("--dir error mentions environment directory: %v", err)
	}
}

// adminRecorder is a fake lighthouse admin endpoint that records requests.
type adminRecorder struct {
	paths []string
	query []string
}

func (a *adminRecorder) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.paths = append(a.paths, r.URL.Path)
		a.query = append(a.query, r.URL.RawQuery)
		switch r.URL.Path {
		case "/claims":
			_, _ = w.Write([]byte(`[]`))
		case "/claim-code":
			_, _ = w.Write([]byte(`{"claim_url":"fnl://claim","expires_at":"2026-12-12T22:00:00Z"}`))
		default:
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		}
	})
}

func newAdminRecorder(t *testing.T) (*adminRecorder, string) {
	t.Helper()
	rec := &adminRecorder{}
	srv := httptest.NewServer(rec.handler())
	t.Cleanup(srv.Close)
	return rec, writeLighthouseConfig(t, strings.TrimPrefix(srv.URL, "http://"))
}

func TestClaimCodeCommandUsesTTL(t *testing.T) {
	rec, dir := newAdminRecorder(t)
	if err := cmdClaim([]string{"code", "--dir", dir}); err != nil {
		t.Fatal(err)
	}
	if len(rec.paths) != 1 || rec.paths[0] != "/claim-code" {
		t.Fatalf("paths = %v", rec.paths)
	}
	if !strings.Contains(rec.query[0], "ttl=1h0m0s") {
		t.Fatalf("default ttl query = %q", rec.query[0])
	}
	if err := cmdClaim([]string{"code", "--dir", dir, "--ttl", "15m"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rec.query[1], "ttl=15m0s") {
		t.Fatalf("custom ttl query = %q", rec.query[1])
	}
	if err := cmdClaim([]string{"code", "--dir", dir, "--ttl", "bogus"}); err == nil {
		t.Fatal("invalid ttl accepted")
	}
	if err := run([]string{"claim-code"}); err == nil {
		t.Fatal("removed claim-code command is still dispatched")
	}
}

func TestRevokeTargetsBinding(t *testing.T) {
	rec, dir := newAdminRecorder(t)
	for _, args := range [][]string{
		{"--dir", dir, "--id", "bind_a"},
		{"--dir", dir, "--network", "family"},
		{"--dir", dir, "--all"},
		{"--dir", dir},
	} {
		if err := cmdRevoke(args); err != nil {
			t.Fatal(err)
		}
	}
	if len(rec.query) != 4 {
		t.Fatalf("queries = %v", rec.query)
	}
	if !strings.Contains(rec.query[0], "id=bind_a") {
		t.Fatalf("id query = %q", rec.query[0])
	}
	if !strings.Contains(rec.query[1], "network=family") {
		t.Fatalf("network query = %q", rec.query[1])
	}
	if !strings.Contains(rec.query[2], "all=1") {
		t.Fatalf("all query = %q", rec.query[2])
	}
	if rec.query[3] != "" {
		t.Fatalf("bare revoke query = %q", rec.query[3])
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

func TestStatusListsBindingsAndGuidance(t *testing.T) {
	status := `{"instance_id":"lh","name":"lh1","public_host":"127.0.0.1",` +
		`"udp_port_start":6000,"udp_port_end":6100,"claim_ready":false,` +
		`"claim_require_approval":true,"bindings":[],"pending_claims":[]}`
	var response string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(response))
	}))
	defer srv.Close()
	dir := writeLighthouseConfig(t, strings.TrimPrefix(srv.URL, "http://"))

	response = status
	out := captureStdout(t, func() error { return cmdStatus([]string{"--dir", dir}) })
	if !strings.Contains(out, "bindings: none; run `fnl claim code`") {
		t.Fatalf("missing no-provider guidance:\n%s", out)
	}
	if !strings.Contains(out, "udp range: 6000-6100") || !strings.Contains(out, "claim approval: required") {
		t.Fatalf("status output:\n%s", out)
	}

	response = `{"instance_id":"lh","name":"lh1","public_host":"127.0.0.1",` +
		`"udp_port_start":6000,"udp_port_end":6100,"claim_ready":true,` +
		`"claim_expiry":"2026-12-12T22:00:00Z","bindings":[` +
		`{"id":"bind_one","provider_id":"pr","provider_name":"Alice","network_id":"nw","network_name":"family",` +
		`"control_plane_fingerprint":"fp","transfer_port":20000,"transfer_address":"lh:20000","udp_port":6000,` +
		`"tunnel_online":true,"provisioned":true,"last_provision":"2026-12-12T21:00:00Z"}],"pending_claims":[]}`
	out = captureStdout(t, func() error { return cmdStatus([]string{"--dir", dir}) })
	for _, want := range []string{"binding: bind_one provider=Alice (pr) network=family", "udp: 6000", "tunnel online: true"} {
		if !strings.Contains(out, want) {
			t.Fatalf("status output misses %q:\n%s", want, out)
		}
	}
}
