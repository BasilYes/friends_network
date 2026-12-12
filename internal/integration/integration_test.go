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
	"os"
	"strings"
	"testing"
	"time"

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
	ctx            context.Context
	cancel         context.CancelFunc
	providerCtx    context.Context
	providerCancel context.CancelFunc
	adminAddr      string
	claimURLs      []string
}

func newStack(t *testing.T) *stack {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	pctx, pcancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	t.Cleanup(pcancel)

	pdir := t.TempDir()
	adminPort := freePort(t)
	adminAddr := fmt.Sprintf("127.0.0.1:%d", adminPort)
	if _, err := provider.Init(context.Background(), provider.InitOptions{
		Dir: pdir, ProviderName: "Alice", AdminPassword: "password123", AdminAddr: adminAddr,
	}); err != nil {
		t.Fatal(err)
	}
	psvc, err := provider.Open(context.Background(), pdir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { psvc.Close() })
	go provider.NewServer(psvc).Run(pctx)
	waitPort(t, adminPort)

	adir := t.TempDir()
	ag, err := agent.Open(adir)
	if err != nil {
		t.Fatal(err)
	}
	ag.RunConfigTest = func(string) error { return nil }
	ag.RunCommand = func(string, ...string) error { return nil }
	ag.RunStatus = func(string) (string, error) { return "active", nil }

	return &stack{provider: psvc, agent: ag, ctx: ctx, cancel: cancel,
		providerCtx: pctx, providerCancel: pcancel, adminAddr: adminAddr}
}

func (s *stack) addLighthouse(t *testing.T) *lighthouse.Instance {
	t.Helper()
	claimPort := freePort(t)
	transferPort := freePort(t)
	ladminPort := freePort(t)
	ldir := t.TempDir()
	res, err := lighthouse.Init(lighthouse.InitOptions{
		Dir: ldir, Name: fmt.Sprintf("lh%d", len(s.lights)+1), PublicHost: "127.0.0.1", ClaimPort: claimPort,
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
	go inst.Run(s.ctx)
	waitPort(t, claimPort)
	s.lights = append(s.lights, inst)
	s.claimURLs = append(s.claimURLs, res.ClaimURL)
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

func TestLighthouseOnlyEnrollmentAndObservedActivity(t *testing.T) {
	s := newStack(t)
	if _, err := s.provider.CreateNetwork(context.Background(), "family", []string{"admin", "friends"}); err != nil {
		t.Fatal(err)
	}
	light := s.addLighthouse(t)
	s.claim(t, "family", light, s.claimURLs[0])
	waitFor(t, "tunnel online", func() bool { return light.Status().TunnelOnline })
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
	cache := light.State().Cache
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
	waitFor(t, "tunnel online", func() bool { return light.Status().TunnelOnline })
	inv := s.invite(t, "family")
	joined, err := s.agent.Join(context.Background(), mustLink(t, inv), joinOptions(inv))
	if err != nil {
		t.Fatal(err)
	}
	pending := s.invite(t, "family")
	// Stop the provider's outbound tunnel and its server.
	s.providerCancel()
	s.provider.StopTunnels()
	waitFor(t, "tunnel offline", func() bool { return !light.Status().TunnelOnline })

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
	s.providerCtx, s.providerCancel = context.WithCancel(context.Background())
	go provider.NewServer(s.provider).Run(s.providerCtx)
	waitFor(t, "tunnel online again", func() bool { return light.Status().TunnelOnline })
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
	waitFor(t, "tunnels online", func() bool { return light1.Status().TunnelOnline && light2.Status().TunnelOnline })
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
		c := designated.State().Cache
		if c == nil {
			return false
		}
		_, ok := c.Invites[hash]
		return ok
	})
	if c := other.State().Cache; c != nil {
		if _, ok := c.Invites[hash]; ok {
			t.Fatal("non-designated lighthouse received the invite hash")
		}
	}
	// Enrollment through the other lighthouse must fail and must not publish a
	// host entry or consume the invite.
	alt := *inv
	alt.TransferEndpoints = []apiv1.TransferEndpoint{{
		LighthouseID: other.State().InstanceID,
		Address:      other.Status().Provider.TransferAddress,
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
	waitFor(t, "tunnel online", func() bool { return light.Status().TunnelOnline })
	b := light.Status().Provider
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
	waitFor(t, "tunnel online", func() bool { return light.Status().TunnelOnline })
	b := light.Status().Provider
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
	waitFor(t, "tunnel online", func() bool { return light.Status().TunnelOnline })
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
		c := light.State().Cache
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
	waitFor(t, "tunnel online", func() bool { return light.Status().TunnelOnline })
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
		c := light.State().Cache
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
	waitFor(t, "tunnel online", func() bool { return light.Status().TunnelOnline })
}

func TestMain(m *testing.M) {
	os.Exit(m.Run())
}
