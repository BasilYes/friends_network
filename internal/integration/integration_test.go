package integration

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/agent"
	"github.com/basilyes/friends_network/internal/agentconfig"
	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/claimurl"
	"github.com/basilyes/friends_network/internal/invite"
	"github.com/basilyes/friends_network/internal/lighthouse"
	"github.com/basilyes/friends_network/internal/pki"
	"github.com/basilyes/friends_network/internal/provider"
)

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

type stack struct {
	provider       *provider.Service
	agent          *agent.Agent
	light          *lighthouse.Instance
	cancel         context.CancelFunc
	providerCancel context.CancelFunc
	lightDir       string
	claimURL       string
}

func newStack(t *testing.T) *stack {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	pctx, pcancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	t.Cleanup(pcancel)

	pdir := t.TempDir()
	devPort := freePort(t)
	adminPort := freePort(t)
	if _, err := provider.Init(context.Background(), provider.InitOptions{
		Dir: pdir, ProviderName: "Alice", AdminPassword: "password123",
		AdminAddr: fmt.Sprintf("127.0.0.1:%d", adminPort), DeviceAddr: fmt.Sprintf("127.0.0.1:%d", devPort),
	}); err != nil {
		t.Fatal(err)
	}
	psvc, err := provider.Open(context.Background(), pdir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { psvc.Close() })
	go provider.NewServer(psvc).Run(pctx)

	claimPort := freePort(t)
	transferPort := freePort(t)
	ladminPort := freePort(t)
	ldir := t.TempDir()
	res, err := lighthouse.Init(lighthouse.InitOptions{
		Dir: ldir, Name: "lh1", PublicHost: "127.0.0.1", ClaimPort: claimPort,
		ClaimAddr:         fmt.Sprintf("127.0.0.1:%d", claimPort),
		AdminAddr:         fmt.Sprintf("127.0.0.1:%d", ladminPort),
		TransferPortStart: transferPort, TransferPortEnd: transferPort, UDPPort: 4242,
	})
	if err != nil {
		t.Fatal(err)
	}
	inst, err := lighthouse.Open(ldir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(inst.Close)
	go inst.Run(ctx)
	waitPort(t, claimPort)
	waitPort(t, devPort)

	adir := t.TempDir()
	ag, err := agent.Open(adir)
	if err != nil {
		t.Fatal(err)
	}
	ag.RunConfigTest = func(string) error { return nil }
	ag.RunCommand = func(string, ...string) error { return nil }
	ag.RunStatus = func(string) (string, error) { return "active", nil }
	return &stack{provider: psvc, agent: ag, light: inst, cancel: cancel, providerCancel: pcancel, lightDir: ldir, claimURL: res.ClaimURL}
}

func waitPort(t *testing.T, port int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 100*time.Millisecond)
		if err == nil {
			c.Close()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("port %d did not open", port)
}

func waitPortClosed(t *testing.T, port int) {
	t.Helper()
	waitAddrClosed(t, fmt.Sprintf("127.0.0.1:%d", port))
}

func waitAddrClosed(t *testing.T, addr string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		c, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err != nil {
			return
		}
		c.Close()
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("address %s did not close", addr)
}

func (s *stack) claim(t *testing.T, network string) *provider.LighthouseRecord {
	t.Helper()
	type result struct {
		lh  *provider.LighthouseRecord
		err error
	}
	ch := make(chan result, 1)
	go func() {
		lh, err := s.provider.ClaimLighthouse(context.Background(), network, s.claimURL)
		ch <- result{lh, err}
	}()
	var claimID string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		st := s.light.Status()
		if len(st.PendingClaims) > 0 {
			claimID = st.PendingClaims[0].ID
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if claimID == "" {
		t.Fatal("claim never became pending")
	}
	admin := s.light.Config().AdminAddr
	resp, err := http.Post("http://"+admin+"/claims/accept?id="+claimID, "application/json", strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("accept returned %d", resp.StatusCode)
	}
	select {
	case r := <-ch:
		if r.err != nil {
			t.Fatal(r.err)
		}
		return r.lh
	case <-time.After(10 * time.Second):
		t.Fatal("claim did not complete")
	}
	return nil
}

func (s *stack) invite(t *testing.T, network string) *apiv1.Invite {
	t.Helper()
	res, err := s.provider.CreateInvite(context.Background(), network, time.Hour, "laptop", []string{"friends"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	inv := res.Payload
	return &inv
}

func TestReverseClaimProvisionAndEnrollThroughTransfer(t *testing.T) {
	s := newStack(t)
	n, err := s.provider.CreateNetwork(context.Background(), "family", []string{"admin", "friends"})
	if err != nil {
		t.Fatal(err)
	}
	lh := s.claim(t, "family")
	if lh.Status != "ready" && lh.Status != "claimed" {
		t.Fatalf("lighthouse status %s", lh.Status)
	}
	if !s.light.State().Provisioned {
		t.Fatal("lighthouse was not provisioned")
	}
	st := s.light.Status()
	if st.Provider == nil || st.Provider.ProviderID != s.provider.Provider().ID {
		t.Fatalf("provider binding missing: %+v", st.Provider)
	}
	if !st.TunnelOnline {
		t.Fatal("tunnel is not online")
	}
	if len(st.TransferPorts) != 1 {
		t.Fatalf("transfer ports: %v", st.TransferPorts)
	}
	inv := s.invite(t, "family")
	result, err := s.agent.Join(context.Background(), mustLink(t, inv), joinOptions(inv))
	if err != nil {
		t.Fatal(err)
	}
	if result.State.NetworkID != n.ID {
		t.Fatalf("wrong network: %+v", result.State)
	}
	if len(result.Membership.OverlayIPs) != 2 {
		t.Fatalf("addresses: %v", result.Membership.OverlayIPs)
	}
	if len(result.State.Lighthouses) != 1 || len(result.State.Lighthouses[0].OverlayIPs) != 2 {
		t.Fatalf("lighthouse overlay addresses: %+v", result.State.Lighthouses)
	}
	if !strings.HasPrefix(result.Endpoint, "127.0.0.1:") {
		t.Fatalf("endpoint %s", result.Endpoint)
	}
	// State polling through the same transfer tunnel.
	results := s.agent.Sync(context.Background(), "")
	if len(results) != 1 || results[0].Unreachable || results[0].Error != "" {
		t.Fatalf("sync: %+v", results)
	}
	// Provider recorded health.
	hosts, _ := s.provider.HostStatuses(context.Background(), "family")
	if len(hosts) != 1 || hosts[0].LastSeen.IsZero() {
		t.Fatalf("host health missing: %+v", hosts)
	}
}

func mustLink(t *testing.T, inv *apiv1.Invite) string {
	t.Helper()
	link, err := invite.Encode(*inv)
	if err != nil {
		t.Fatal(err)
	}
	return link
}

func joinOptions(inv *apiv1.Invite) agent.JoinOptions {
	return agent.JoinOptions{
		Yes: true, ExpectedControlPlane: inv.ControlPlaneFingerprint, ExpectedCA: inv.CAFingerprint,
	}
}

func TestWrongPinIsRejectedBeforeEnrollment(t *testing.T) {
	s := newStack(t)
	if _, err := s.provider.CreateNetwork(context.Background(), "family", nil); err != nil {
		t.Fatal(err)
	}
	s.claim(t, "family")
	inv := s.invite(t, "family")
	inv.ControlPlaneFingerprint = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
	if _, err := s.agent.Join(context.Background(), mustLink(t, inv), joinOptions(inv)); err == nil {
		t.Fatal("wrong pin accepted")
	}
	// The invite token must not have been consumed.
	invites, _ := s.provider.ListInvites(context.Background(), "family")
	if len(invites) != 1 || invites[0].UsedAt != nil {
		t.Fatal("token was consumed by a failed pin check")
	}
}

func TestClaimCodeCannotBeReused(t *testing.T) {
	s := newStack(t)
	if _, err := s.provider.CreateNetwork(context.Background(), "family", nil); err != nil {
		t.Fatal(err)
	}
	s.claim(t, "family")
	// A different provider instance attempts to reuse the same claim URL.
	pdir := t.TempDir()
	d := freePort(t)
	a := freePort(t)
	if _, err := provider.Init(context.Background(), provider.InitOptions{Dir: pdir, ProviderName: "Bob",
		AdminPassword: "password123", AdminAddr: fmt.Sprintf("127.0.0.1:%d", a), DeviceAddr: fmt.Sprintf("127.0.0.1:%d", d)}); err != nil {
		t.Fatal(err)
	}
	svc, err := provider.Open(context.Background(), pdir)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	if _, err := svc.CreateNetwork(context.Background(), "family", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ClaimLighthouse(context.Background(), "family", s.claimURL); err == nil {
		t.Fatal("reused claim code accepted")
	}
}

func TestExpiredClaimCodeRejected(t *testing.T) {
	dir := t.TempDir()
	port := freePort(t)
	tport := freePort(t)
	initRes, err := lighthouse.Init(lighthouse.InitOptions{Dir: dir, Name: "lh", PublicHost: "127.0.0.1",
		ClaimAddr: fmt.Sprintf("127.0.0.1:%d", port), AdminAddr: fmt.Sprintf("127.0.0.1:%d", freePort(t)),
		ClaimPort: port, TransferPortStart: tport, TransferPortEnd: tport, UDPPort: 4242})
	if err != nil {
		t.Fatal(err)
	}
	statePath := lighthouse.Layout(dir).StatePath
	st, err := lighthouse.LoadState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	st.ClaimCodeExpiry = time.Now().Add(-time.Hour)
	if err := lighthouse.SaveState(statePath, st); err != nil {
		t.Fatal(err)
	}
	inst, err := lighthouse.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go inst.Run(ctx)
	waitPort(t, port)

	pdir := t.TempDir()
	if _, err := provider.Init(context.Background(), provider.InitOptions{Dir: pdir, ProviderName: "Alice",
		AdminPassword: "password123", AdminAddr: fmt.Sprintf("127.0.0.1:%d", freePort(t)), DeviceAddr: fmt.Sprintf("127.0.0.1:%d", freePort(t))}); err != nil {
		t.Fatal(err)
	}
	svc, err := provider.Open(context.Background(), pdir)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	if _, err := svc.CreateNetwork(context.Background(), "family", nil); err != nil {
		t.Fatal(err)
	}
	link := claimurl.Encode("127.0.0.1", port, st.TLSPin, initRes.ClaimCode)
	if _, err := svc.ClaimLighthouse(context.Background(), "family", link); err == nil {
		t.Fatal("expired claim code accepted")
	}
}

func TestOperatorRejection(t *testing.T) {
	s := newStack(t)
	if _, err := s.provider.CreateNetwork(context.Background(), "family", nil); err != nil {
		t.Fatal(err)
	}
	ch := make(chan error, 1)
	go func() {
		_, err := s.provider.ClaimLighthouse(context.Background(), "family", s.claimURL)
		ch <- err
	}()
	var id string
	for i := 0; i < 200; i++ {
		if p := s.light.Status().PendingClaims; len(p) > 0 {
			id = p[0].ID
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if id == "" {
		t.Fatal("no pending claim")
	}
	resp, err := http.Post("http://"+s.light.Config().AdminAddr+"/claims/reject?id="+id, "application/json", strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	select {
	case err := <-ch:
		if err == nil {
			t.Fatal("rejected claim succeeded")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("claim did not finish")
	}
	if s.light.Status().Provider != nil {
		t.Fatal("rejected provider was bound")
	}
}

func TestEndpointFailover(t *testing.T) {
	s := newStack(t)
	if _, err := s.provider.CreateNetwork(context.Background(), "family", nil); err != nil {
		t.Fatal(err)
	}
	s.claim(t, "family")
	inv := s.invite(t, "family")
	dead := freePort(t)
	inv.TransferEndpoints = append([]apiv1.TransferEndpoint{{LighthouseID: "dead", Address: fmt.Sprintf("127.0.0.1:%d", dead)}}, inv.TransferEndpoints...)
	if _, err := s.agent.Join(context.Background(), mustLink(t, inv), joinOptions(inv)); err != nil {
		t.Fatalf("failover failed: %v", err)
	}
}

func TestTwoProvidersAreIsolated(t *testing.T) {
	s1 := newStack(t)
	s2 := newStack(t)
	for _, s := range []*stack{s1, s2} {
		if _, err := s.provider.CreateNetwork(context.Background(), "family", nil); err != nil {
			t.Fatal(err)
		}
		s.claim(t, "family")
	}
	inv1 := s1.invite(t, "family")
	inv2 := s2.invite(t, "family")
	var commands []string
	s1.agent.RunCommand = func(cmd string, args ...string) error {
		commands = append(commands, cmd)
		return nil
	}
	// One agent joins both providers.
	if _, err := s1.agent.Join(context.Background(), mustLink(t, inv1), joinOptions(inv1)); err != nil {
		t.Fatal(err)
	}
	if _, err := s1.agent.Join(context.Background(), mustLink(t, inv2), joinOptions(inv2)); err != nil {
		t.Fatal(err)
	}
	if got := len(s1.agent.BuildStatus().Memberships); got != 2 {
		t.Fatalf("memberships = %d", got)
	}
	// Each membership has its own TUN device and systemd unit.
	ms := s1.agent.Cfg.Memberships
	if ms[0].TUN == ms[1].TUN || ms[0].Service == ms[1].Service {
		t.Fatalf("memberships share local resources: %+v", ms)
	}
	found := map[string]bool{}
	for _, c := range commands {
		for _, m := range ms {
			if strings.Contains(c, m.Service) {
				found[m.Service] = true
			}
		}
	}
	if len(found) != 2 {
		t.Fatalf("not both units were started: commands=%v", commands)
	}
	// Revoking one membership leaves the other provider's configuration.
	hosts1, _ := s1.provider.HostStatuses(context.Background(), "family")
	if len(hosts1) != 1 {
		t.Fatalf("provider 1 hosts: %d", len(hosts1))
	}
	if err := s1.provider.RevokeHost(context.Background(), hosts1[0].HostID); err != nil {
		t.Fatal(err)
	}
	hosts2, _ := s2.provider.HostStatuses(context.Background(), "family")
	if len(hosts2) != 1 || hosts2[0].RevokedAt != nil {
		t.Fatal("provider 2 membership affected")
	}
}

func TestMain(m *testing.M) {
	os.Exit(m.Run())
}

var _ = filepath.Join

func TestRenewalThroughTransferOfflineToleranceAndTokenPrivacy(t *testing.T) {
	s := newStack(t)
	if _, err := s.provider.CreateNetwork(context.Background(), "family", nil); err != nil {
		t.Fatal(err)
	}
	s.claim(t, "family")
	inv := s.invite(t, "family")
	if _, err := s.agent.Join(context.Background(), mustLink(t, inv), joinOptions(inv)); err != nil {
		t.Fatal(err)
	}
	// The invite token never appears in the lighthouse's on-disk state.
	_ = filepath.Walk(s.lightDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		b, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(b), inv.Token) {
			t.Fatalf("lighthouse state at %s contains the enrollment token", path)
		}
		return nil
	})
	// Move the agent clock past the renewal threshold and sync again.
	before := s.agent.Cfg.Memberships[0].CertFingerprint
	s.provider.Now = func() time.Time { return time.Now().Add(24 * time.Hour) }
	s.agent.Now = func() time.Time { return time.Now().Add(80 * 24 * time.Hour) }
	res := s.agent.Sync(context.Background(), "")
	if len(res) != 1 || !res[0].Renewed || res[0].Error != "" {
		t.Fatalf("renewal through transfer failed: %+v", res)
	}
	after := s.agent.Cfg.Memberships[0].CertFingerprint
	if after == before {
		t.Fatal("certificate fingerprint did not change")
	}
	// An expired certificate is reissued with the same device API key.
	s.provider.Now = func() time.Time { return time.Now().Add(100 * 24 * time.Hour) }
	s.agent.Now = func() time.Time { return time.Now().Add(120 * 24 * time.Hour) }
	res = s.agent.Sync(context.Background(), "")
	if len(res) != 1 || !res[0].Renewed || res[0].Error != "" {
		t.Fatalf("expired certificate was not reissued: %+v", res)
	}
	// Stop the provider: the agent keeps last-known-good state.
	s.providerCancel()
	time.Sleep(100 * time.Millisecond)
	res = s.agent.Sync(context.Background(), "")
	if len(res) != 1 || !res[0].Unreachable {
		t.Fatalf("expected unreachable provider, got %+v", res)
	}
	if len(s.agent.Cfg.Memberships) != 1 || s.agent.Cfg.Memberships[0].State == nil {
		t.Fatal("agent deleted last-known-good state while offline")
	}
}

func TestLighthouseRenewalWithoutNewClaim(t *testing.T) {
	s := newStack(t)
	if _, err := s.provider.CreateNetwork(context.Background(), "family", nil); err != nil {
		t.Fatal(err)
	}
	lh := s.claim(t, "family")
	oldFP := certFingerprint(t, lh.CertPEM)
	s.provider.Now = func() time.Time { return time.Now().Add(80 * 24 * time.Hour) }
	renewed, err := s.provider.RenewLighthouseCertificate(context.Background(), lh.ID)
	if err != nil {
		t.Fatal(err)
	}
	if certFingerprint(t, renewed.CertPEM) == oldFP {
		t.Fatal("certificate unchanged")
	}
	// The same claimed provider continues to use the same transfer endpoint.
	if renewed.TransferAddress != lh.TransferAddress {
		t.Fatal("transfer endpoint changed during renewal")
	}
}

func certFingerprint(t *testing.T, pemText string) string {
	t.Helper()
	c, err := pki.ParseCertificate([]byte(pemText))
	if err != nil {
		t.Fatal(err)
	}
	fp, err := c.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	return fp
}

func TestMissingNetworkClaimFailsBeforeConnecting(t *testing.T) {
	s := newStack(t)
	if _, err := s.provider.ClaimLighthouse(context.Background(), "does-not-exist", s.claimURL); err == nil {
		t.Fatal("claim for a missing network succeeded")
	}
}

func TestLighthouseRevocationClosesEndpoint(t *testing.T) {
	s := newStack(t)
	if _, err := s.provider.CreateNetwork(context.Background(), "family", nil); err != nil {
		t.Fatal(err)
	}
	s.claim(t, "family")
	if s.light.Status().Provider == nil {
		t.Fatal("not claimed")
	}
	link, err := s.light.RevokeProvider()
	if err != nil {
		t.Fatal(err)
	}
	st := s.light.Status()
	if st.Provider != nil || len(st.TransferPorts) != 0 || st.TunnelOnline {
		t.Fatalf("revocation left state: %+v", st)
	}
	if link == "" {
		t.Fatal("no new claim code issued")
	}
}

func TestLighthouseRestartPreservesEndpoint(t *testing.T) {
	s := newStack(t)
	if _, err := s.provider.CreateNetwork(context.Background(), "family", nil); err != nil {
		t.Fatal(err)
	}
	lh := s.claim(t, "family")
	before := s.light.Status()
	if before.Provider == nil || len(before.TransferPorts) != 1 {
		t.Fatalf("not claimed: %+v", before)
	}
	port := before.TransferPorts[0]
	// Change the lighthouse's public underlay before restart. The provider
	// should learn the new value over the re-established tunnel.
	cfg, err := lighthouse.LoadConfig(lighthouse.Layout(s.lightDir).ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	cfg.PublicHost = "127.0.0.2"
	if err := cfg.Save(lighthouse.Layout(s.lightDir).ConfigPath); err != nil {
		t.Fatal(err)
	}
	// Stop the lighthouse and start a new process from the same state.
	s.cancel()
	waitPortClosed(t, s.light.Config().ClaimPort)
	waitAddrClosed(t, s.light.Config().AdminAddr)
	s.light.Close()
	inst2, err := lighthouse.Open(s.lightDir)
	if err != nil {
		t.Fatal(err)
	}
	lctx, lcancel := context.WithCancel(context.Background())
	t.Cleanup(lcancel)
	t.Cleanup(inst2.Close)
	s.light = inst2
	errCh := make(chan error, 1)
	go func() { errCh <- inst2.Run(lctx) }()
	select {
	case err := <-errCh:
		t.Fatalf("restarted lighthouse failed: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	waitPort(t, s.light.Config().ClaimPort)
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		st := s.light.Status()
		if st.Provider != nil && st.TunnelOnline && st.Provisioned {
			if len(st.TransferPorts) != 1 || st.TransferPorts[0] != port {
				t.Fatalf("transfer port changed: %v want %d", st.TransferPorts, port)
			}
			if st.Provider.TransferAddress != lh.TransferAddress {
				t.Fatalf("endpoint changed: %s want %s", st.Provider.TransferAddress, lh.TransferAddress)
			}
			fresh, err := s.provider.Store().GetLighthouse(context.Background(), lh.ID)
			if err != nil {
				t.Fatal(err)
			}
			if fresh.UnderlayAddress == "127.0.0.2:4242" {
				return
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("provider did not reconnect after lighthouse restart: %+v", s.light.Status())
}

func TestProviderRevocationClosesLighthouseEndpoint(t *testing.T) {
	s := newStack(t)
	if _, err := s.provider.CreateNetwork(context.Background(), "family", nil); err != nil {
		t.Fatal(err)
	}
	lh := s.claim(t, "family")
	if err := s.provider.RemoveLighthouse(context.Background(), lh.ID); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		st := s.light.Status()
		if st.Provider == nil && len(st.TransferPorts) == 0 && !st.TunnelOnline {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("lighthouse retained provider after provider revocation: %+v", s.light.Status())
}

func TestEffectiveExposureIsScopedPerProvider(t *testing.T) {
	s1 := newStack(t)
	s2 := newStack(t)
	if _, err := s1.provider.CreateNetwork(context.Background(), "family", []string{"admin", "friends"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s2.provider.CreateNetwork(context.Background(), "lab", []string{"friends"}); err != nil {
		t.Fatal(err)
	}
	s1.claim(t, "family")
	s2.claim(t, "lab")
	inv1 := s1.invite(t, "family")
	inv2 := s2.invite(t, "lab")
	if _, err := s1.agent.Join(context.Background(), mustLink(t, inv1), joinOptions(inv1)); err != nil {
		t.Fatal(err)
	}
	if _, err := s1.agent.Join(context.Background(), mustLink(t, inv2), joinOptions(inv2)); err != nil {
		t.Fatal(err)
	}
	ex := &agentconfig.Exposure{Expose: []agentconfig.ExposeEntry{
		{Network: "family", Service: "ssh", Port: 22, Proto: "tcp", Allow: []string{"friends"}},
		{Network: "lab", Service: "grafana", Port: 3000, Proto: "tcp", Allow: []string{"friends"}},
	}}
	if err := agent.SaveExposure(agentconfig.ExposurePath(s1.agent.Dir), ex); err != nil {
		t.Fatal(err)
	}
	res := s1.agent.Sync(context.Background(), "")
	for _, r := range res {
		if r.Error != "" || r.Unreachable {
			t.Fatalf("sync: %+v", r)
		}
	}
	h1, _ := s1.provider.HostStatuses(context.Background(), "family")
	if len(h1) != 1 {
		t.Fatalf("provider1 hosts: %d", len(h1))
	}
	if len(h1[0].Health.EffectiveExposure) != 1 || h1[0].Health.EffectiveExposure[0].Service != "ssh" {
		t.Fatalf("provider1 exposure: %+v", h1[0].Health.EffectiveExposure)
	}
	h2, _ := s2.provider.HostStatuses(context.Background(), "lab")
	if len(h2) != 1 {
		t.Fatalf("provider2 hosts: %d", len(h2))
	}
	if len(h2[0].Health.EffectiveExposure) != 1 || h2[0].Health.EffectiveExposure[0].Service != "grafana" {
		t.Fatalf("provider2 exposure: %+v", h2[0].Health.EffectiveExposure)
	}
}
