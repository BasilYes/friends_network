package integration

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"go.uber.org/goleak"

	"github.com/basilyes/friends_network/internal/agent"
	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/hostwire"
	"github.com/basilyes/friends_network/internal/ids"
	"github.com/basilyes/friends_network/internal/invite"
	"github.com/basilyes/friends_network/internal/lighthouse"
	"github.com/basilyes/friends_network/internal/provider"
	"github.com/basilyes/friends_network/internal/signing"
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
	lights         []*lighthouse.Instance
	providerCtx    context.Context
	providerCancel context.CancelFunc
	adminAddr      string
	claimURLs      []string
	// runs tracks every background Run goroutine so cleanup can stop and
	// await each one before the test returns.
	runs []backgroundRun
}

type backgroundRun struct {
	cancel context.CancelFunc
	done   <-chan struct{}
}

// startTracked runs fn in a goroutine whose exit the stack's cleanup waits
// for, so no server goroutine outlives the test.
func (s *stack) startTracked(fn func(ctx context.Context)) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	s.runs = append(s.runs, backgroundRun{cancel: cancel, done: done})
	go func() {
		defer close(done)
		fn(ctx)
	}()
	return ctx, cancel
}

// stop cancels and awaits every tracked background goroutine.
func (s *stack) stop() {
	for _, r := range s.runs {
		r.cancel()
	}
	for _, r := range s.runs {
		select {
		case <-r.done:
		case <-time.After(10 * time.Second):
			// Leave the goroutine running; goleak reports it.
			return
		}
	}
}

func newStack(t *testing.T) *stack {
	t.Helper()
	s := &stack{}

	pdir := t.TempDir()
	adminPort := freePort(t)
	adminAddr := fmt.Sprintf("127.0.0.1:%d", adminPort)
	if _, err := provider.Init(context.Background(), provider.InitOptions{
		Dir: pdir, ProviderName: "Alice", AdminPassword: "password123", AdminAddr: adminAddr,
	}); err != nil {
		t.Fatal(err)
	}
	// This harness and its console walk are not about TLS; configure the
	// explicit loopback plaintext opt-out so the existing HTTP client keeps
	// exercising the console. Transport tests use their own provider setup.
	cfgPath := provider.Layout(pdir).ConfigPath
	pcfg, err := provider.LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	tlsOff := false
	pcfg.AdminTLS = &tlsOff
	if err := pcfg.Save(cfgPath); err != nil {
		t.Fatal(err)
	}
	psvc, err := provider.Open(context.Background(), pdir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { psvc.Close() })
	s.providerCtx, s.providerCancel = s.startTracked(func(ctx context.Context) {
		if srv, err := provider.NewServer(psvc); err != nil {
			t.Errorf("provider server: %v", err)
		} else {
			srv.Run(ctx)
		}
	})
	// Registered last so LIFO teardown stops and awaits the servers before
	// the service itself is closed.
	t.Cleanup(s.stop)
	waitPort(t, adminPort)

	adir := t.TempDir()
	ag, err := agent.Open(adir)
	if err != nil {
		t.Fatal(err)
	}
	ag.RunConfigTest = func(string) error { return nil }
	ag.RunCommand = func(string, ...string) error { return nil }
	ag.RunStatus = func(string) (string, error) { return "active", nil }
	s.provider = psvc
	s.agent = ag

	s.adminAddr = adminAddr
	return s
}

// freePortBlock returns the first port of a contiguous block of n free ports.
func freePortBlock(t *testing.T, n int) int {
	t.Helper()
	for tries := 0; tries < 200; tries++ {
		base := freePort(t)
		var lns []net.Listener
		ok := true
		for p := base; p < base+n; p++ {
			ln, err := net.Listen("tcp", fmt.Sprintf(":%d", p))
			if err != nil {
				ok = false
				break
			}
			lns = append(lns, ln)
		}
		for _, ln := range lns {
			ln.Close()
		}
		if ok {
			return base
		}
	}
	t.Fatal("no contiguous free port block")
	return 0
}

func (s *stack) addLighthouse(t *testing.T) *lighthouse.Instance {
	t.Helper()
	claimPort := freePort(t)
	transferPort := freePortBlock(t, 4)
	ladminPort := freePort(t)
	ldir := t.TempDir()
	cfg := lighthouse.DefaultConfig(fmt.Sprintf("lh%d", len(s.lights)+1), "127.0.0.1")
	cfg.ClaimPort = claimPort
	cfg.ClaimAddr = fmt.Sprintf("127.0.0.1:%d", claimPort)
	cfg.AdminAddr = fmt.Sprintf("127.0.0.1:%d", ladminPort)
	cfg.TransferPortStart, cfg.TransferPortEnd = transferPort, transferPort+3
	cfg.UDPPortStart, cfg.UDPPortEnd = 4242, 4245
	if err := cfg.Save(lighthouse.Layout(ldir).ConfigPath); err != nil {
		t.Fatal(err)
	}
	inst, err := lighthouse.OpenOrInitialize(ldir)
	if err != nil {
		t.Fatal(err)
	}
	// These end-to-end tests exercise the opt-in approval flow; the default
	// auto-accept path is covered by the lighthouse package tests.
	inst.Config().ClaimRequireApproval = true
	link, _, err := inst.MintClaimCode(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(inst.Close)
	s.startTracked(func(ctx context.Context) { inst.Run(ctx) })
	waitPort(t, claimPort)
	s.lights = append(s.lights, inst)
	s.claimURLs = append(s.claimURLs, link)
	return inst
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

func waitFor(t *testing.T, what string, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("%s did not happen", what)
}

func (s *stack) claim(t *testing.T, network string, light *lighthouse.Instance, claimURL string) *provider.LighthouseRecord {
	t.Helper()
	type result struct {
		lh  *provider.LighthouseRecord
		err error
	}
	ch := make(chan result, 1)
	go func() {
		lh, err := s.provider.ClaimLighthouse(context.Background(), network, claimURL)
		ch <- result{lh, err}
	}()
	var claimID string
	waitFor(t, "pending claim", func() bool {
		st := light.Status()
		if len(st.PendingClaims) > 0 {
			claimID = st.PendingClaims[0].ID
			return true
		}
		return false
	})
	resp, err := http.Post("http://"+light.Config().AdminAddr+"/claims/accept?id="+claimID, "application/json", strings.NewReader(""))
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

func newAgent(t *testing.T) *agent.Agent {
	t.Helper()
	ag, err := agent.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ag.RunConfigTest = func(string) error { return nil }
	ag.RunCommand = func(string, ...string) error { return nil }
	ag.RunStatus = func(string) (string, error) { return "active", nil }
	return ag
}

// stBinding returns the first binding of a status, or nil.
func stBinding(st lighthouse.Status) *lighthouse.BindingStatus {
	if len(st.Bindings) == 0 {
		return nil
	}
	return &st.Bindings[0]
}

// stOnline reports whether any binding's tunnel is connected.
func stOnline(st lighthouse.Status) bool {
	for _, b := range st.Bindings {
		if b.TunnelOnline {
			return true
		}
	}
	return false
}

// stCache returns the first binding's cache, or nil.
func stCache(st lighthouse.State) *lighthouse.Cache {
	if len(st.Bindings) == 0 {
		return nil
	}
	return st.Bindings[0].Cache
}

func TestLighthouseOnlyEnrollmentAndObservedActivity(t *testing.T) {
	s := newStack(t)
	if _, err := s.provider.CreateNetwork(context.Background(), "family", []string{"admin", "friends"}); err != nil {
		t.Fatal(err)
	}
	light := s.addLighthouse(t)
	s.claim(t, "family", light, s.claimURLs[0])
	waitFor(t, "tunnel online", func() bool { return stOnline(light.Status()) })
	inv := s.invite(t, "family")
	if len(inv.TransferEndpoints) != 1 {
		t.Fatalf("invite endpoints = %d", len(inv.TransferEndpoints))
	}
	if inv.ControlPlanePublicKey == "" || inv.InviteEncryptionPublicKey == "" {
		t.Fatal("invite is missing trust or encryption keys")
	}
	result, err := s.agent.Join(context.Background(), mustLink(t, inv), joinOptions(inv))
	if err != nil {
		t.Fatal(err)
	}
	if result.State.NetworkID == "" || len(result.Membership.OverlayIPs) != 2 {
		t.Fatalf("bad join result: %+v", result)
	}
	// The lighthouse stores the entry by device key, not the raw token.
	devicePriv, err := s.agent.Keys.DeviceKey()
	if err != nil {
		t.Fatal(err)
	}
	deviceKey := signing.PublicKeyHeader(devicePriv.Public().(ed25519.PublicKey))
	cache := stCache(light.State())
	if cache == nil || len(cache.Entries) != 1 {
		t.Fatalf("cache entries: %+v", cache)
	}
	if _, ok := cache.Entries[deviceKey]; !ok {
		t.Fatalf("cache is not keyed by the device key: %+v", cache.Entries)
	}
	if _, ok := cache.Entries[ids.HashToken(inv.Token)]; ok {
		t.Fatal("cache is keyed by the raw invite token hash")
	}
	if len(cache.Invites) != 0 {
		t.Fatalf("invite was not deleted after enrollment: %+v", cache.Invites)
	}
	// Sync reads only the cache.
	res := s.agent.Sync(context.Background(), "")
	if len(res) != 1 || res[0].Unreachable || res[0].Error != "" {
		t.Fatalf("sync: %+v", res)
	}
	// The provider learns observed activity, not health details.
	waitFor(t, "observed activity", func() bool {
		hosts, _ := s.provider.HostStatuses(context.Background(), "family")
		return len(hosts) == 1 && !hosts[0].LastSeen.IsZero() && hosts[0].AppliedRevision > 0
	})
}

func TestOfflineCacheAndEnrollmentRefusal(t *testing.T) {
	s := newStack(t)
	if _, err := s.provider.CreateNetwork(context.Background(), "family", nil); err != nil {
		t.Fatal(err)
	}
	light := s.addLighthouse(t)
	s.claim(t, "family", light, s.claimURLs[0])
	waitFor(t, "tunnel online", func() bool { return stOnline(light.Status()) })
	inv := s.invite(t, "family")
	joined, err := s.agent.Join(context.Background(), mustLink(t, inv), joinOptions(inv))
	if err != nil {
		t.Fatal(err)
	}
	pending := s.invite(t, "family")
	// Stop the provider's outbound tunnel and its server.
	s.providerCancel()
	s.provider.StopTunnels()
	waitFor(t, "tunnel offline", func() bool { return !stOnline(light.Status()) })

	// Cache reads still work.
	res := s.agent.Sync(context.Background(), "")
	if len(res) != 1 || res[0].Unreachable || res[0].Error != "" {
		t.Fatalf("offline sync: %+v", res)
	}
	// Enrollment is refused without consuming the invite.
	ag2 := newAgent(t)
	if _, err := ag2.Join(context.Background(), mustLink(t, pending), joinOptions(pending)); err == nil {
		t.Fatal("enrollment succeeded while the provider was offline")
	}
	invs, err := s.provider.ListInvites(context.Background(), "family")
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range invs {
		if i.TokenHash == ids.HashToken(pending.Token) && i.UsedAt != nil {
			t.Fatal("offline enrollment consumed the invite")
		}
	}
	// Restart the provider; the same invite can now be used.
	s.providerCtx, s.providerCancel = s.startTracked(func(ctx context.Context) {
		if srv, err := provider.NewServer(s.provider); err != nil {
			t.Errorf("provider server: %v", err)
		} else {
			srv.Run(ctx)
		}
	})
	waitFor(t, "tunnel online again", func() bool { return stOnline(light.Status()) })
	// The observation recorded during the offline sync is batched at the
	// lighthouse and delivered once the provider reconnects.
	waitFor(t, "offline observation delivered", func() bool {
		hosts, _ := s.provider.HostStatuses(context.Background(), "family")
		for _, h := range hosts {
			if h.HostID == joined.State.Membership.HostID && !h.LastSeen.IsZero() && h.AppliedRevision > 0 {
				return true
			}
		}
		return false
	})
	if _, err := ag2.Join(context.Background(), mustLink(t, pending), joinOptions(pending)); err != nil {
		t.Fatalf("enrollment after reconnect: %v", err)
	}
}

func TestInviteScopedToDesignatedLighthouse(t *testing.T) {
	s := newStack(t)
	if _, err := s.provider.CreateNetwork(context.Background(), "family", nil); err != nil {
		t.Fatal(err)
	}
	light1 := s.addLighthouse(t)
	light2 := s.addLighthouse(t)
	s.claim(t, "family", light1, s.claimURLs[0])
	s.claim(t, "family", light2, s.claimURLs[1])
	waitFor(t, "tunnels online", func() bool { return stOnline(light1.Status()) && stOnline(light2.Status()) })
	inv := s.invite(t, "family")
	ep := inv.TransferEndpoints[0]
	var designated, other *lighthouse.Instance
	if ep.LighthouseID == light1.State().InstanceID {
		designated, other = light1, light2
	} else {
		designated, other = light2, light1
	}
	hash := ids.HashToken(inv.Token)
	waitFor(t, "designated invite", func() bool {
		c := stCache(designated.State())
		if c == nil {
			return false
		}
		_, ok := c.Invites[hash]
		return ok
	})
	if c := stCache(other.State()); c != nil {
		if _, ok := c.Invites[hash]; ok {
			t.Fatal("non-designated lighthouse received the invite hash")
		}
	}
	// Enrollment through the other lighthouse must fail and must not publish a
	// host entry or consume the invite.
	alt := *inv
	alt.TransferEndpoints = []apiv1.TransferEndpoint{{
		LighthouseID: other.State().InstanceID,
		Address:      stBinding(other.Status()).TransferAddress,
	}}
	if _, err := s.agent.Join(context.Background(), mustLink(t, &alt), joinOptions(&alt)); err == nil {
		t.Fatal("enrollment succeeded through a non-designated lighthouse")
	}
	hosts, _ := s.provider.HostStatuses(context.Background(), "family")
	if len(hosts) != 0 {
		t.Fatalf("rejected enrollment published host state: %+v", hosts)
	}
	// The designated endpoint still works.
	if _, err := s.agent.Join(context.Background(), mustLink(t, inv), joinOptions(inv)); err != nil {
		t.Fatalf("designated enrollment failed: %v", err)
	}
}

func TestHostPreambleRequired(t *testing.T) {
	s := newStack(t)
	if _, err := s.provider.CreateNetwork(context.Background(), "family", nil); err != nil {
		t.Fatal(err)
	}
	light := s.addLighthouse(t)
	s.claim(t, "family", light, s.claimURLs[0])
	waitFor(t, "tunnel online", func() bool { return stOnline(light.Status()) })
	b := stBinding(light.Status())
	addr := b.TransferAddress
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	auth := apiv1.HostAuth{
		APIVersion: apiv1.Version, ProviderID: b.ProviderID, NetworkID: b.NetworkID,
		LighthouseID: light.State().InstanceID, DeviceKey: base64.StdEncoding.EncodeToString(pub),
		Purpose: apiv1.PurposeState, Timestamp: time.Now().Unix(), Nonce: "n", Signature: "bad",
	}
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	if err := hostwire.WriteJSON(conn, auth); err != nil {
		t.Fatal(err)
	}
	var res apiv1.StateResult
	if err := hostwire.ReadJSON(conn, &res); err != nil {
		t.Fatal(err)
	}
	if res.OK || res.Error == nil || res.Error.Code != apiv1.CodeUnauthorized {
		t.Fatalf("bad preamble accepted: %+v", res)
	}
	// A connection with no preamble receives no state.
	conn2, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn2.Close()
	_ = conn2.SetDeadline(time.Now().Add(200 * time.Millisecond))
	buf := make([]byte, 4)
	if n, err := conn2.Read(buf); err == nil || n > 0 {
		t.Fatalf("lighthouse answered without a preamble: n=%d err=%v", n, err)
	}
}

func TestUnknownDeviceAndReplayRejected(t *testing.T) {
	s := newStack(t)
	if _, err := s.provider.CreateNetwork(context.Background(), "family", nil); err != nil {
		t.Fatal(err)
	}
	light := s.addLighthouse(t)
	s.claim(t, "family", light, s.claimURLs[0])
	waitFor(t, "tunnel online", func() bool { return stOnline(light.Status()) })
	b := stBinding(light.Status())
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	deviceKey := signing.PublicKeyHeader(pub)
	nonce := "replay-nonce"
	now := time.Now().Unix()
	sig := signing.SignHost(priv, b.ProviderID, b.NetworkID, light.State().InstanceID,
		apiv1.PurposeState, deviceKey, "", now, nonce)
	auth := apiv1.HostAuth{
		APIVersion: apiv1.Version, ProviderID: b.ProviderID, NetworkID: b.NetworkID,
		LighthouseID: light.State().InstanceID, DeviceKey: deviceKey,
		Purpose: apiv1.PurposeState, Timestamp: now, Nonce: nonce, Signature: sig,
	}
	send := func() apiv1.StateResult {
		t.Helper()
		conn, err := net.DialTimeout("tcp", b.TransferAddress, 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
		if err := hostwire.WriteJSON(conn, auth); err != nil {
			t.Fatal(err)
		}
		var res apiv1.StateResult
		if err := hostwire.ReadJSON(conn, &res); err != nil {
			t.Fatal(err)
		}
		return res
	}
	// A valid signature for a device with no published entry is refused.
	first := send()
	if first.OK || first.Error == nil || first.Error.Code != apiv1.CodeNotFound {
		t.Fatalf("unknown device response: %+v", first)
	}
	// Reusing the same nonce is rejected before any cache access.
	second := send()
	if second.OK || second.Error == nil || second.Error.Code != apiv1.CodeConflict {
		t.Fatalf("replayed preamble response: %+v", second)
	}
}

func TestConcurrentEnrollments(t *testing.T) {
	s := newStack(t)
	if _, err := s.provider.CreateNetwork(context.Background(), "family", nil); err != nil {
		t.Fatal(err)
	}
	light := s.addLighthouse(t)
	s.claim(t, "family", light, s.claimURLs[0])
	waitFor(t, "tunnel online", func() bool { return stOnline(light.Status()) })
	inv1 := s.invite(t, "family")
	inv2 := s.invite(t, "family")
	link1, link2 := mustLink(t, inv1), mustLink(t, inv2)
	ag1, ag2 := newAgent(t), newAgent(t)
	ch := make(chan error, 2)
	go func() {
		_, err := ag1.Join(context.Background(), link1, joinOptions(inv1))
		ch <- err
	}()
	go func() {
		_, err := ag2.Join(context.Background(), link2, joinOptions(inv2))
		ch <- err
	}()
	for i := 0; i < 2; i++ {
		select {
		case err := <-ch:
			if err != nil {
				t.Fatalf("concurrent enrollment: %v", err)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("concurrent enrollment timed out")
		}
	}
	waitFor(t, "both host entries", func() bool {
		c := stCache(light.State())
		return c != nil && len(c.Entries) == 2
	})
}

func TestProviderPushRenewalAndRevocation(t *testing.T) {
	s := newStack(t)
	if _, err := s.provider.CreateNetwork(context.Background(), "family", nil); err != nil {
		t.Fatal(err)
	}
	light := s.addLighthouse(t)
	s.claim(t, "family", light, s.claimURLs[0])
	waitFor(t, "tunnel online", func() bool { return stOnline(light.Status()) })
	inv := s.invite(t, "family")
	result, err := s.agent.Join(context.Background(), mustLink(t, inv), joinOptions(inv))
	if err != nil {
		t.Fatal(err)
	}
	before := result.State.Membership.CertFingerprint
	s.provider.Now = func() time.Time { return time.Now().Add(80 * 24 * time.Hour) }
	if err := s.provider.RunMaintenance(context.Background()); err != nil {
		t.Fatal(err)
	}
	s.agent.Now = func() time.Time { return time.Now().Add(80 * 24 * time.Hour) }
	res := s.agent.Sync(context.Background(), "")
	if len(res) != 1 || !res[0].Applied || res[0].Error != "" {
		t.Fatalf("renewal was not applied from cache: %+v", res)
	}
	if got := s.agent.Cfg.Memberships[0].CertFingerprint; got == before {
		t.Fatal("agent did not apply the pushed renewal")
	}
	// Revocation deletes the cached entry and updates the blocklist.
	if err := s.provider.RevokeHost(context.Background(), result.State.Membership.HostID); err != nil {
		t.Fatal(err)
	}
	bl, _ := s.provider.Store().ListBlocklist(context.Background(), result.State.NetworkID)
	if len(bl) != 1 {
		t.Fatalf("blocklist = %v", bl)
	}
	waitFor(t, "revoked entry removed", func() bool {
		c := stCache(light.State())
		return c == nil || len(c.Entries) == 0
	})
	res = s.agent.Sync(context.Background(), "")
	if len(res) != 1 || res[0].Error == "" {
		t.Fatalf("revoked host still received cache: %+v", res)
	}
}

func TestWrongPinRejectedBeforeEnrollment(t *testing.T) {
	s := newStack(t)
	if _, err := s.provider.CreateNetwork(context.Background(), "family", nil); err != nil {
		t.Fatal(err)
	}
	light := s.addLighthouse(t)
	s.claim(t, "family", light, s.claimURLs[0])
	inv := s.invite(t, "family")
	expected := inv.ControlPlaneFingerprint
	inv.ControlPlaneFingerprint = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
	opts := joinOptions(inv)
	opts.ExpectedControlPlane = expected
	if _, err := s.agent.Join(context.Background(), mustLink(t, inv), opts); err == nil {
		t.Fatal("wrong pin accepted")
	}
	invs, _ := s.provider.ListInvites(context.Background(), "family")
	if len(invs) != 1 || invs[0].UsedAt != nil {
		t.Fatal("token was consumed by a failed pin check")
	}
}

func TestClaimCodeRotationInvalidatesPreviousCode(t *testing.T) {
	s := newStack(t)
	if _, err := s.provider.CreateNetwork(context.Background(), "family", nil); err != nil {
		t.Fatal(err)
	}
	light := s.addLighthouse(t)
	oldURL := s.claimURLs[0]

	// Rotate the claim code through the admin endpoint.
	resp, err := http.Post("http://"+light.Config().AdminAddr+"/claim-code", "application/json", strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 {
		t.Fatalf("claim-code rotation returned %d: %s", resp.StatusCode, body)
	}
	var rotated struct {
		ClaimURL string `json:"claim_url"`
	}
	if err := json.Unmarshal(body, &rotated); err != nil {
		t.Fatal(err)
	}
	if rotated.ClaimURL == "" || rotated.ClaimURL == oldURL {
		t.Fatalf("rotation did not issue a fresh claim URL: %q", rotated.ClaimURL)
	}

	// A provider presenting the previous code is rejected.
	_, err = s.provider.ClaimLighthouse(context.Background(), "family", oldURL)
	if err == nil {
		t.Fatal("claim with the rotated-out code succeeded")
	}
	if !strings.Contains(err.Error(), "invalid claim code") {
		t.Fatalf("old code was not rejected as invalid: %v", err)
	}
	if st := light.Status(); len(st.PendingClaims) != 0 {
		t.Fatalf("rejected code left a pending claim: %+v", st.PendingClaims)
	}

	// The fresh code enrolls the lighthouse end to end.
	s.claim(t, "family", light, rotated.ClaimURL)
	waitFor(t, "tunnel online", func() bool { return stOnline(light.Status()) })
}

// rotateClaimCode rotates a lighthouse's claim code through the admin
// endpoint and returns the fresh claim URL.
func rotateClaimCode(t *testing.T, light *lighthouse.Instance) string {
	t.Helper()
	resp, err := http.Post("http://"+light.Config().AdminAddr+"/claim-code", "application/json", strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 {
		t.Fatalf("claim-code rotation returned %d: %s", resp.StatusCode, body)
	}
	var rotated struct {
		ClaimURL string `json:"claim_url"`
	}
	if err := json.Unmarshal(body, &rotated); err != nil {
		t.Fatal(err)
	}
	if rotated.ClaimURL == "" {
		t.Fatal("rotation did not return a claim URL")
	}
	return rotated.ClaimURL
}

func TestOperatorRejectsClaim(t *testing.T) {
	s := newStack(t)
	net, err := s.provider.CreateNetwork(context.Background(), "family", nil)
	if err != nil {
		t.Fatal(err)
	}
	light := s.addLighthouse(t)

	type claimResult struct {
		err error
	}
	ch := make(chan claimResult, 1)
	go func() {
		_, err := s.provider.ClaimLighthouse(context.Background(), "family", s.claimURLs[0])
		ch <- claimResult{err}
	}()
	var claimID string
	waitFor(t, "pending claim", func() bool {
		st := light.Status()
		if len(st.PendingClaims) > 0 {
			claimID = st.PendingClaims[0].ID
			return true
		}
		return false
	})
	resp, err := http.Post("http://"+light.Config().AdminAddr+"/claims/reject?id="+claimID, "application/json", strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("reject returned %d", resp.StatusCode)
	}
	select {
	case r := <-ch:
		if r.err == nil {
			t.Fatal("claim succeeded after operator rejection")
		}
		if !strings.Contains(r.err.Error(), "claim rejected by lighthouse operator") {
			t.Fatalf("unexpected claim error: %v", r.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("claim did not return after rejection")
	}
	if st := light.Status(); len(st.Bindings) != 0 {
		t.Fatalf("rejected lighthouse is bound: %+v", st.Bindings)
	}
	// No lighthouse record may exist on the provider side.
	lhs, err := s.provider.Store().ListLighthouses(context.Background(), net.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(lhs) != 0 {
		t.Fatalf("rejected claim left a lighthouse record: %+v", lhs)
	}
	// Rejection invalidates the claim code, so the same URL cannot retry.
	if _, err := s.provider.ClaimLighthouse(context.Background(), "family", s.claimURLs[0]); err == nil {
		t.Fatal("claim with the invalidated code succeeded")
	} else if !strings.Contains(err.Error(), "no claim code is active") {
		t.Fatalf("unexpected re-claim error: %v", err)
	}
	// A fresh claim code re-enables claiming end to end.
	rotated := rotateClaimCode(t, light)
	s.claim(t, "family", light, rotated)
	waitFor(t, "tunnel online", func() bool { return stOnline(light.Status()) })
}

func TestProviderRemoveLighthouseRevokesEndpoint(t *testing.T) {
	s := newStack(t)
	if _, err := s.provider.CreateNetwork(context.Background(), "family", nil); err != nil {
		t.Fatal(err)
	}
	light := s.addLighthouse(t)
	rec := s.claim(t, "family", light, s.claimURLs[0])
	waitFor(t, "tunnel online", func() bool { return stOnline(light.Status()) })

	inv := s.invite(t, "family")
	if _, err := s.agent.Join(context.Background(), mustLink(t, inv), joinOptions(inv)); err != nil {
		t.Fatal(err)
	}
	transfer := stBinding(light.Status()).TransferAddress

	// Removing the lighthouse revokes it over the live tunnel.
	if err := s.provider.RemoveLighthouse(context.Background(), rec.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "lighthouse unbound", func() bool { return stBinding(light.Status()) == nil })
	waitFor(t, "transfer port closed", func() bool {
		c, err := net.DialTimeout("tcp", transfer, 200*time.Millisecond)
		if err == nil {
			c.Close()
			return false
		}
		return true
	})
	// The provider forgot the lighthouse and stops issuing invites.
	lhs, err := s.provider.Store().ListLighthouses(context.Background(), rec.NetworkID)
	if err != nil {
		t.Fatal(err)
	}
	if len(lhs) != 0 {
		t.Fatalf("removed lighthouse still has a record: %+v", lhs)
	}
	if _, err := s.provider.CreateInvite(context.Background(), "family", time.Hour, "laptop-x", nil, nil); err == nil {
		t.Fatal("invite creation succeeded without a lighthouse")
	} else if !strings.Contains(err.Error(), "no registered lighthouse") {
		t.Fatalf("unexpected invite error: %v", err)
	}
	// The agent loses its only endpoint and reports the membership unreachable.
	res := s.agent.Sync(context.Background(), "")
	if len(res) != 1 || !res[0].Unreachable || res[0].Applied {
		t.Fatalf("sync after endpoint loss: %+v", res)
	}

	// Re-claim with a fresh code, then remove without any live tunnel: the
	// provider must fall back to the one-shot remote revoke dial.
	rotated := rotateClaimCode(t, light)
	rec2 := s.claim(t, "family", light, rotated)
	waitFor(t, "tunnel online again", func() bool { return stOnline(light.Status()) })
	transfer2 := stBinding(light.Status()).TransferAddress
	s.providerCancel()
	s.provider.StopTunnels()
	waitFor(t, "tunnel offline", func() bool { return !stOnline(light.Status()) })
	if err := s.provider.RemoveLighthouse(context.Background(), rec2.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "lighthouse unbound after remote revoke", func() bool { return stBinding(light.Status()) == nil })
	waitFor(t, "transfer port closed after remote revoke", func() bool {
		c, err := net.DialTimeout("tcp", transfer2, 200*time.Millisecond)
		if err == nil {
			c.Close()
			return false
		}
		return true
	})
}

func TestRevokedInviteStopsEnrollment(t *testing.T) {
	s := newStack(t)
	if _, err := s.provider.CreateNetwork(context.Background(), "family", nil); err != nil {
		t.Fatal(err)
	}
	light := s.addLighthouse(t)
	s.claim(t, "family", light, s.claimURLs[0])
	waitFor(t, "tunnel online", func() bool { return stOnline(light.Status()) })

	res, err := s.provider.CreateInvite(context.Background(), "family", time.Hour, "laptop-x", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	hash := ids.HashToken(res.Token)
	waitFor(t, "invite published", func() bool {
		c := stCache(light.State())
		if c == nil {
			return false
		}
		_, ok := c.Invites[hash]
		return ok
	})
	if err := s.provider.RevokeInvite(context.Background(), res.Invite.ID); err != nil {
		t.Fatal(err)
	}
	// The lighthouse must drop the published hash.
	waitFor(t, "invite deleted from lighthouse", func() bool {
		c := stCache(light.State())
		if c == nil {
			return false
		}
		_, ok := c.Invites[hash]
		return !ok
	})
	// A device joining with the revoked invite is refused.
	ag := newAgent(t)
	if _, err := ag.Join(context.Background(), mustLink(t, &res.Payload), joinOptions(&res.Payload)); err == nil {
		t.Fatal("enrollment succeeded with a revoked invite")
	}
	// No host entry was published for the refused device.
	if c := stCache(light.State()); c != nil && len(c.Entries) != 0 {
		t.Fatalf("refused enrollment published host state: %+v", c.Entries)
	}
	// The invite is revoked on the provider, and was not consumed.
	invs, err := s.provider.ListInvites(context.Background(), "family")
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, i := range invs {
		if i.TokenHash != hash {
			continue
		}
		found = true
		if i.UsedAt != nil {
			t.Fatal("failed join consumed the revoked invite")
		}
		if i.RevokedAt == nil {
			t.Fatal("invite is not marked revoked")
		}
	}
	if !found {
		t.Fatal("revoked invite disappeared from the provider listing")
	}
}

func TestMain(m *testing.M) {
	// The stacks run real provider and lighthouse servers; goleak proves
	// every one of them (and their tickers, tunnels and handlers) exits
	// before the test binary does.
	goleak.VerifyTestMain(m)
}

func TestOneLighthouseServesTwoNetworksForOneProvider(t *testing.T) {
	s := newStack(t)
	ctx := context.Background()
	if _, err := s.provider.CreateNetwork(ctx, "family", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.provider.CreateNetwork(ctx, "friends", nil); err != nil {
		t.Fatal(err)
	}
	light := s.addLighthouse(t)

	s.claim(t, "family", light, s.claimURLs[0])
	waitFor(t, "first tunnel online", func() bool { return stOnline(light.Status()) })

	rotated := rotateClaimCode(t, light)
	s.claim(t, "friends", light, rotated)
	waitFor(t, "two tunnels online", func() bool {
		n := 0
		for _, b := range light.Status().Bindings {
			if b.TunnelOnline {
				n++
			}
		}
		return n == 2
	})

	st := light.Status()
	if len(st.Bindings) != 2 {
		t.Fatalf("bindings: %+v", st.Bindings)
	}
	seenTransfer := map[int]bool{}
	seenUDP := map[int]bool{}
	provisioned := 0
	for _, b := range st.Bindings {
		if b.ProviderID != s.provider.Provider().ID {
			t.Fatalf("binding provider = %q", b.ProviderID)
		}
		if seenTransfer[b.TransferPort] || seenUDP[b.UDPPort] {
			t.Fatalf("bindings share ports: %+v", st.Bindings)
		}
		seenTransfer[b.TransferPort] = true
		seenUDP[b.UDPPort] = true
		if b.Provisioned {
			provisioned++
		}
	}
	if provisioned != 2 {
		t.Fatalf("both bindings must be provisioned: %+v", st.Bindings)
	}

	// One host joins each network; each binding's cache must contain only its
	// own device.
	familyInv := s.invite(t, "family")
	friendsInv := s.invite(t, "friends")
	familyAgent := newAgent(t)
	if _, err := familyAgent.Join(ctx, mustLink(t, familyInv), joinOptions(familyInv)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "family cache", func() bool {
		c := bindingCache(t, light, "family")
		return c != nil && len(c.Entries) == 1
	})
	if c := bindingCache(t, light, "friends"); c != nil && len(c.Entries) != 0 {
		t.Fatalf("friends cache saw the family host: %+v", c.Entries)
	}
	friendsAgent := newAgent(t)
	if _, err := friendsAgent.Join(ctx, mustLink(t, friendsInv), joinOptions(friendsInv)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "friends cache", func() bool {
		c := bindingCache(t, light, "friends")
		return c != nil && len(c.Entries) == 1
	})
	familyCache := bindingCache(t, light, "family")
	friendsCache := bindingCache(t, light, "friends")
	if len(familyCache.Entries) != 1 || len(friendsCache.Entries) != 1 {
		t.Fatalf("caches: family=%+v friends=%+v", familyCache.Entries, friendsCache.Entries)
	}
	for key := range familyCache.Entries {
		if _, ok := friendsCache.Entries[key]; ok {
			t.Fatalf("device %s appears in both bindings", key)
		}
	}

	// Provider-initiated revocation is binding-scoped: removing the family
	// registration leaves the friends tunnel and binding serving.
	familyRecs, err := s.provider.Store().ListLighthouses(ctx, familyInv.NetworkID)
	if err != nil || len(familyRecs) != 1 {
		t.Fatalf("family registrations: %v, %v", familyRecs, err)
	}
	if err := s.provider.RemoveLighthouse(ctx, familyRecs[0].ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "family binding revoked", func() bool {
		for _, b := range light.Status().Bindings {
			if b.NetworkID == familyInv.NetworkID {
				return false
			}
		}
		return true
	})
	friendsOnline := false
	for _, b := range light.Status().Bindings {
		if b.NetworkID == friendsInv.NetworkID && b.TunnelOnline {
			friendsOnline = true
		}
	}
	if !friendsOnline {
		t.Fatalf("friends binding lost its tunnel: %+v", light.Status().Bindings)
	}
}

// TestDuplicateClaimRevokesTheFreshBinding covers the provider's cleanup when a
// claim succeeds but the provider already stores a registration for that
// lighthouse instance and network. The lighthouse has no binding (for example
// because it lost its state), so the claim creates one; the provider must undo
// it instead of leaving an orphan.
func TestDuplicateClaimRevokesTheFreshBinding(t *testing.T) {
	s := newStack(t)
	ctx := context.Background()
	n, err := s.provider.CreateNetwork(ctx, "family", nil)
	if err != nil {
		t.Fatal(err)
	}
	light := s.addLighthouse(t)
	// Auto-accept: this test exercises the provider's post-claim duplicate
	// check, not the opt-in approval flow.
	light.Config().ClaimRequireApproval = false

	// A stale registration whose instance ID matches the lighthouse. Its tunnel
	// address is unreachable, so the reconnect loop never creates a live tunnel;
	// only ClaimLighthouse opens one, to send the cleanup revoke.
	stale := provider.LighthouseRecord{
		ID: "lh_stale", InstanceID: light.State().InstanceID, NetworkID: n.ID,
		ProviderID: s.provider.Provider().ID, TLSPin: light.State().TLSPin,
		TunnelAddress:   fmt.Sprintf("127.0.0.1:%d", freePort(t)),
		TransferAddress: "127.0.0.1:20000", TransferPort: 20000,
		UnderlayAddress: "127.0.0.1:6001", UDPPort: 6001,
		IdentityPubKey: "identity", NebulaPubKey: "nebula",
		Status: "ready", CreatedAt: time.Now(),
	}
	if err := s.provider.Store().CreateLighthouse(ctx, stale); err != nil {
		t.Fatal(err)
	}

	link, _, err := light.MintClaimCode(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.provider.ClaimLighthouse(ctx, "family", link); err == nil ||
		!strings.Contains(err.Error(), "already registered") {
		t.Fatalf("duplicate claim = %v, want already registered", err)
	}
	waitFor(t, "fresh binding revoked", func() bool {
		return len(light.Status().Bindings) == 0
	})
	recs, err := s.provider.Store().ListLighthouses(ctx, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 || recs[0].ID != stale.ID {
		t.Fatalf("registrations after duplicate claim: %+v", recs)
	}
}

func bindingCache(t *testing.T, light *lighthouse.Instance, networkName string) *lighthouse.Cache {
	t.Helper()
	st := light.State()
	for _, b := range st.Bindings {
		if b.NetworkName == networkName {
			return b.Cache
		}
	}
	return nil
}
