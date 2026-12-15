package lighthouse

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
)

func useCommandNebula(inst *Instance) { inst.cfg.NebulaStartCommand = "true" }

func TestClaimConcurrentExactlyOneBinds(t *testing.T) {
	dir, _ := initInstance(t)
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	code, _ := mintCode(t, inst)
	cert, _ := testClientCert(t)

	const claimants = 6
	reqs := make([]apiv1.ClaimRequest, claimants)
	for i := range reqs {
		reqs[i] = apiv1.ClaimRequest{APIVersion: apiv1.Version, Code: code,
			ProviderID: "pr_race", ProviderName: "Alice",
			NetworkID: fmt.Sprintf("nw_race_%d", i), NetworkName: fmt.Sprintf("race-%d", i)}
	}
	var wg sync.WaitGroup
	results := make(chan int, claimants)
	for i := range reqs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			w := doClaim(t, inst, cert, "", "", &reqs[i])
			results <- w.Code
		}(i)
	}
	wg.Wait()
	close(results)
	ok := 0
	for code := range results {
		if code == 200 {
			ok++
		} else if code != 403 {
			t.Fatalf("unexpected claim status %d", code)
		}
	}
	if ok != 1 {
		t.Fatalf("%d claims bound with one code", ok)
	}
	if got := len(inst.Bindings()); got != 1 {
		t.Fatalf("bindings = %d, want 1", got)
	}
	if inst.State().ClaimCodeHash != "" {
		t.Fatal("claim code survived the winning claim")
	}
}

func TestUDPPortAllocationAndExhaustion(t *testing.T) {
	dir := t.TempDir()
	p := freePort(t)
	base := contiguousFreePorts(t, 2)
	if _, err := initTestState(testInitOptions{Dir: dir, Name: "lh", PublicHost: "127.0.0.1", ClaimPort: p,
		ClaimAddr: fmt.Sprintf("127.0.0.1:%d", p), AdminAddr: fmt.Sprintf("127.0.0.1:%d", freePort(t)),
		TransferPortStart: base, TransferPortEnd: base + 1, UDPPortStart: 7001, UDPPortEnd: 7001}); err != nil {
		t.Fatal(err)
	}
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	cert, _ := testClientCert(t)
	claim := func(network string) int {
		code, _ := mintCode(t, inst)
		req := apiv1.ClaimRequest{APIVersion: apiv1.Version, Code: code, ProviderID: "pr_udp", NetworkID: network}
		return doClaim(t, inst, cert, "", "", &req).Code
	}
	if got := claim("nw_one"); got != 200 {
		t.Fatalf("first claim = %d", got)
	}
	if inst.Bindings()[0].UDPPort != 7001 {
		t.Fatalf("udp port = %d", inst.Bindings()[0].UDPPort)
	}
	if got := claim("nw_two"); got != 503 {
		t.Fatalf("exhausted range claim = %d, want 503", got)
	}
}

func TestStatusZeroOneAndManyBindings(t *testing.T) {
	dir, _ := initInstance(t)
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	if st := inst.Status(); len(st.Bindings) != 0 || st.Bindings == nil {
		t.Fatalf("empty status: %+v", st)
	}
	b1 := &ProviderBinding{ID: "bind_one", ProviderID: "pr1", ProviderName: "One",
		NetworkID: "nw1", NetworkName: "one", ControlPlaneFingerprint: "fp1",
		TransferPort: 20000, TransferAddress: "127.0.0.1:20000", UDPPort: 6001, Provisioned: true}
	b2 := &ProviderBinding{ID: "bind_two", ProviderID: "pr2", ProviderName: "Two",
		NetworkID: "nw2", NetworkName: "two", ControlPlaneFingerprint: "fp2",
		TransferPort: 20001, TransferAddress: "127.0.0.1:20001", UDPPort: 6002}
	inst.mu.Lock()
	inst.state.Bindings = []*ProviderBinding{b1}
	inst.tunnels[b1.ID] = &activeTunnel{stop: make(chan struct{}), done: make(chan struct{})}
	inst.mu.Unlock()
	st := inst.Status()
	if len(st.Bindings) != 1 {
		t.Fatalf("one binding: %+v", st.Bindings)
	}
	if got := st.Bindings[0]; got.ID != b1.ID || got.ProviderID != "pr1" || got.NetworkID != "nw1" ||
		got.ControlPlaneFingerprint != "fp1" || got.TransferPort != 20000 || got.UDPPort != 6001 ||
		!got.TunnelOnline || !got.Provisioned {
		t.Fatalf("binding status: %+v", got)
	}
	inst.mu.Lock()
	inst.state.Bindings = append(inst.state.Bindings, b2)
	inst.mu.Unlock()
	st = inst.Status()
	if len(st.Bindings) != 2 || st.Bindings[1].TunnelOnline {
		t.Fatalf("two bindings: %+v", st.Bindings)
	}
}

func TestPerBindingNebulaDirectories(t *testing.T) {
	cfg, inst := testConfig(t)
	useCommandNebula(inst)
	inst.cfg.NebulaBin = "/bin/true"
	b1 := &ProviderBinding{ID: "bind_one", ProviderID: cfg.ProviderID, NetworkID: cfg.NetworkID, UDPPort: cfg.ListenPort}
	b2 := &ProviderBinding{ID: "bind_two", ProviderID: cfg.ProviderID, NetworkID: cfg.NetworkID, UDPPort: cfg.ListenPort}
	for _, b := range []*ProviderBinding{b1, b2} {
		if err := inst.applyConfig(context.Background(), b, cfg); err != nil {
			t.Fatal(err)
		}
	}
	for _, b := range []*ProviderBinding{b1, b2} {
		dir := inst.bindingDir(b.ID)
		for _, name := range []string{"config.yml", "ca.crt", "host.crt", "host.key", "blocklist.txt"} {
			if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
				t.Fatalf("%s/%s: %v", b.ID, name, err)
			}
		}
	}
	if b1.ID == b2.ID || inst.bindingDir(b1.ID) == inst.bindingDir(b2.ID) {
		t.Fatal("bindings share a configuration directory")
	}
}

func TestRunRestoresEveryBinding(t *testing.T) {
	dir := t.TempDir()
	base := contiguousFreePorts(t, 2)
	p := freePort(t)
	if _, err := initTestState(testInitOptions{Dir: dir, Name: "lh", PublicHost: "127.0.0.1", ClaimPort: p,
		ClaimAddr: fmt.Sprintf("127.0.0.1:%d", p), AdminAddr: fmt.Sprintf("127.0.0.1:%d", freePort(t)),
		TransferPortStart: base, TransferPortEnd: base + 1, UDPPortStart: 7101, UDPPortEnd: 7102}); err != nil {
		t.Fatal(err)
	}
	st, err := LoadState(Layout(dir).StatePath)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		st.Bindings = append(st.Bindings, &ProviderBinding{
			ID: fmt.Sprintf("bind_%d", i), ProviderID: "pr", NetworkID: fmt.Sprintf("nw_%d", i),
			TransferPort: base + i, TransferAddress: fmt.Sprintf("127.0.0.1:%d", base+i), UDPPort: 7101 + i,
		})
	}
	if err := SaveState(Layout(dir).StatePath, st); err != nil {
		t.Fatal(err)
	}
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	startServing(t, inst)
	for _, b := range inst.Bindings() {
		c, err := net.DialTimeout("tcp", b.TransferAddress, time.Second)
		if err != nil {
			t.Fatalf("binding %s transfer port not restored: %v", b.ID, err)
		}
		c.Close()
	}
}

func TestOneBindingFailureDoesNotBlockTheRest(t *testing.T) {
	dir := t.TempDir()
	base := contiguousFreePorts(t, 2)
	p := freePort(t)
	if _, err := initTestState(testInitOptions{Dir: dir, Name: "lh", PublicHost: "127.0.0.1", ClaimPort: p,
		ClaimAddr: fmt.Sprintf("127.0.0.1:%d", p), AdminAddr: fmt.Sprintf("127.0.0.1:%d", freePort(t)),
		TransferPortStart: base, TransferPortEnd: base + 1, UDPPortStart: 7201, UDPPortEnd: 7202}); err != nil {
		t.Fatal(err)
	}
	// Hold the first binding's port so restoring it fails.
	blocked, err := net.Listen("tcp", fmt.Sprintf(":%d", base))
	if err != nil {
		t.Fatal(err)
	}
	defer blocked.Close()
	st, err := LoadState(Layout(dir).StatePath)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		st.Bindings = append(st.Bindings, &ProviderBinding{
			ID: fmt.Sprintf("bind_%d", i), ProviderID: "pr", NetworkID: fmt.Sprintf("nw_%d", i),
			TransferPort: base + i, TransferAddress: fmt.Sprintf("127.0.0.1:%d", base+i), UDPPort: 7201 + i,
		})
	}
	if err := SaveState(Layout(dir).StatePath, st); err != nil {
		t.Fatal(err)
	}
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	startServing(t, inst)
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", base+1), time.Second)
	if err != nil {
		t.Fatalf("second binding did not start: %v", err)
	}
	c.Close()
}

func TestRevokeOneBindingLeavesTheOther(t *testing.T) {
	dir := t.TempDir()
	base := contiguousFreePorts(t, 2)
	p := freePort(t)
	if _, err := initTestState(testInitOptions{Dir: dir, Name: "lh", PublicHost: "127.0.0.1", ClaimPort: p,
		ClaimAddr: fmt.Sprintf("127.0.0.1:%d", p), AdminAddr: fmt.Sprintf("127.0.0.1:%d", freePort(t)),
		TransferPortStart: base, TransferPortEnd: base + 1, UDPPortStart: 7301, UDPPortEnd: 7302}); err != nil {
		t.Fatal(err)
	}
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	b1 := &ProviderBinding{ID: "bind_one", ProviderID: "pr", NetworkName: "one", NetworkID: "nw1",
		TransferPort: base, TransferAddress: fmt.Sprintf("127.0.0.1:%d", base), UDPPort: 7301}
	b2 := &ProviderBinding{ID: "bind_two", ProviderID: "pr", NetworkName: "two", NetworkID: "nw2",
		TransferPort: base + 1, TransferAddress: fmt.Sprintf("127.0.0.1:%d", base+1), UDPPort: 7302}
	b1.ensureCache()
	b2.ensureCache()
	b2.Cache.Entries["keep"] = entryFor("pr", "nw2", "keep", 1, "ct")
	inst.mu.Lock()
	inst.state.Bindings = []*ProviderBinding{b1, b2}
	inst.mu.Unlock()
	for _, b := range []*ProviderBinding{b1, b2} {
		if _, err := inst.startTransfer(b); err != nil {
			t.Fatal(err)
		}
	}
	if err := inst.RevokeBinding(b1.ID); err != nil {
		t.Fatal(err)
	}
	if c, err := net.DialTimeout("tcp", b1.TransferAddress, 300*time.Millisecond); err == nil {
		c.Close()
		t.Fatal("revoked binding still accepts connections")
	}
	if c, err := net.DialTimeout("tcp", b2.TransferAddress, time.Second); err != nil {
		t.Fatalf("surviving binding port closed: %v", err)
	} else {
		c.Close()
	}
	bs := inst.Bindings()
	if len(bs) != 1 || bs[0].ID != b2.ID {
		t.Fatalf("bindings after revoke: %+v", bs)
	}
	if _, ok := inst.lookupState(b2.ID, "keep"); !ok {
		t.Fatal("surviving binding cache was disturbed")
	}
}

func TestAdminRevokeSelectors(t *testing.T) {
	dir, _ := initInstance(t)
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	admin := http.NewServeMux()
	inst.adminRoutes(admin)
	post := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		admin.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))
		return w
	}
	reset := func() {
		inst.mu.Lock()
		inst.state.Bindings = []*ProviderBinding{
			{ID: "bind_a", ProviderID: "pr", NetworkID: "nw_a", NetworkName: "alpha", TransferPort: 1001},
			{ID: "bind_b", ProviderID: "pr", NetworkID: "nw_b", NetworkName: "beta", TransferPort: 1002},
		}
		inst.mu.Unlock()
	}
	reset()
	// Ambiguous selector is refused.
	if w := post("/revoke"); w.Code != 409 || !strings.Contains(w.Body.String(), "multiple bindings") {
		t.Fatalf("ambiguous revoke: %d %s", w.Code, w.Body.String())
	}
	// Network selector removes only that binding.
	if w := post("/revoke?network=alpha"); w.Code != 200 {
		t.Fatalf("network revoke: %d %s", w.Code, w.Body.String())
	}
	if bs := inst.Bindings(); len(bs) != 1 || bs[0].ID != "bind_b" {
		t.Fatalf("bindings after network revoke: %+v", bs)
	}
	// ID selector.
	reset()
	if w := post("/revoke?id=bind_b"); w.Code != 200 {
		t.Fatalf("id revoke: %d %s", w.Code, w.Body.String())
	}
	if bs := inst.Bindings(); len(bs) != 1 || bs[0].ID != "bind_a" {
		t.Fatalf("bindings after id revoke: %+v", bs)
	}
	// Bare revoke works with one binding.
	if w := post("/revoke"); w.Code != 200 {
		t.Fatalf("bare revoke: %d %s", w.Code, w.Body.String())
	}
	if len(inst.Bindings()) != 0 {
		t.Fatal("bare revoke left a binding")
	}
	// --all removes every binding.
	reset()
	if w := post("/revoke?all=1"); w.Code != 200 {
		t.Fatalf("all revoke: %d %s", w.Code, w.Body.String())
	}
	if len(inst.Bindings()) != 0 {
		t.Fatal("--all left bindings")
	}
	// Revocation never mints a claim code.
	if st := inst.State(); st.ClaimCodeHash != "" {
		t.Fatal("revocation minted a claim code")
	}
}

func writeEnvNebula(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "nebula")
	script := "#!/bin/sh\n" +
		"printf '%s|%s|%s\\n' \"$FNL_BINDING\" \"$FNL_NETWORK\" \"$FNL_CONFIG\" >> \"" + filepath.Join(dir, "env") + "\"\n" +
		"trap 'printf \"term %s\\n\" \"$FNL_BINDING\" >> \"" + filepath.Join(dir, "events") + "\"; exit 0' TERM\n" +
		"while :; do sleep 0.02; done\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

func TestConfiguredCommandsReceiveBindingEnvironment(t *testing.T) {
	dir := t.TempDir()
	envFile := filepath.Join(dir, "cmd-env")
	inst, err := Open(initDir(t))
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	inst.cfg.NebulaStartCommand = `printf '%s=%s=%s\n' "$FNL_BINDING" "$FNL_NETWORK" "$FNL_CONFIG" >> ` + envFile
	b1 := &ProviderBinding{ID: "bind_a", NetworkID: "nw_a"}
	b2 := &ProviderBinding{ID: "bind_b", NetworkID: "nw_b"}
	for _, b := range []*ProviderBinding{b1, b2} {
		if err := inst.runNebulaCommands(context.Background(), b, false); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, b := range []*ProviderBinding{b1, b2} {
		want := b.ID + "=" + b.NetworkID + "=" + inst.bindingDir(b.ID) + "/config.yml"
		if !strings.Contains(text, want) {
			t.Fatalf("command environment misses %q:\n%s", want, text)
		}
	}
}

func TestPerBindingChildSupervision(t *testing.T) {
	inst, err := Open(initDir(t))
	if err != nil {
		t.Fatal(err)
	}
	inst.systemd = false
	bin := writeEnvNebula(t)
	inst.cfg.NebulaBin = bin
	b1 := &ProviderBinding{ID: "bind_a", NetworkID: "nw_a"}
	b2 := &ProviderBinding{ID: "bind_b", NetworkID: "nw_b"}
	inst.mu.Lock()
	inst.state.Bindings = []*ProviderBinding{b1, b2}
	inst.mu.Unlock()

	inst.ensureChild(b1).Start()
	inst.ensureChild(b2).Start()
	events := func() string {
		b, _ := os.ReadFile(filepath.Join(filepath.Dir(bin), "events"))
		return string(b)
	}
	waitFor(t, 3*time.Second, func() bool {
		b, _ := os.ReadFile(filepath.Join(filepath.Dir(bin), "env"))
		return strings.Count(string(b), "\n") == 2
	})

	if err := inst.RevokeBinding(b1.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 3*time.Second, func() bool { return strings.Contains(events(), "term bind_a") })
	if strings.Contains(events(), "term bind_b") {
		t.Fatal("revoking one binding stopped the other child")
	}
	inst.mu.Lock()
	childB := inst.children[b2.ID]
	inst.mu.Unlock()
	if childB == nil {
		t.Fatal("second child supervisor was removed")
	}
	inst.Close()
	waitFor(t, 3*time.Second, func() bool { return strings.Contains(events(), "term bind_b") })
}

func initDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	p := freePort(t)
	if _, err := initTestState(testInitOptions{Dir: dir, Name: "lh", PublicHost: "127.0.0.1", ClaimPort: p,
		ClaimAddr: fmt.Sprintf("127.0.0.1:%d", p), AdminAddr: fmt.Sprintf("127.0.0.1:%d", freePort(t)),
		UDPPortStart: 7401, UDPPortEnd: 7402}); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestClaimGuidanceLogging(t *testing.T) {
	inst, err := Open(initDir(t))
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	var logs []string
	inst.logf = func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) }
	inst.logClaimGuidance()
	inst.logClaimGuidance()
	if len(logs) != 1 || !strings.Contains(logs[0], "fnl claim code") {
		t.Fatalf("guidance logs: %v", logs)
	}
	inst.mu.Lock()
	inst.state.ClaimCodeHash = "hash"
	inst.state.ClaimCodeExpiry = time.Now().Add(-time.Minute)
	inst.mu.Unlock()
	inst.expireClaimCode()
	if len(logs) < 2 || !strings.Contains(strings.Join(logs, "\n"), "expired") {
		t.Fatalf("expiry logs: %v", logs)
	}
	if inst.State().ClaimCodeHash != "" {
		t.Fatal("expired claim code was not cleared")
	}
}

func TestStatusReportsClaimApproval(t *testing.T) {
	inst, err := Open(initDir(t))
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	inst.cfg.ClaimRequireApproval = true
	if !inst.Status().ClaimRequireApproval {
		t.Fatal("status does not report approval mode")
	}
	raw, _ := json.Marshal(inst.Status())
	if !strings.Contains(string(raw), `"bindings":[]`) {
		t.Fatalf("status bindings = %s", raw)
	}
}
