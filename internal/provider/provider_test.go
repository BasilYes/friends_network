package provider_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/agent"
	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/auth"
	"github.com/basilyes/friends_network/internal/ids"
	"github.com/basilyes/friends_network/internal/pki"
	"github.com/basilyes/friends_network/internal/provider"
	"github.com/basilyes/friends_network/internal/signing"
)

type harness struct {
	svc    *provider.Service
	ctx    context.Context
	cancel context.CancelFunc
	addr   string
	proxy  string
	dir    string
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	dir := t.TempDir()
	dev := fmt.Sprintf("127.0.0.1:%d", freePort(t))
	admin := fmt.Sprintf("127.0.0.1:%d", freePort(t))
	if _, err := provider.Init(context.Background(), provider.InitOptions{
		Dir: dir, ProviderName: "Alice", AdminPassword: "password123",
		AdminAddr: admin, DeviceAddr: dev,
	}); err != nil {
		t.Fatal(err)
	}
	svc, err := provider.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	h := &harness{svc: svc, ctx: ctx, cancel: cancel, addr: dev, dir: dir}
	go provider.NewServer(svc).Run(ctx)
	waitDial(t, dev)
	h.proxy = startProxy(t, dev)
	t.Cleanup(func() {
		cancel()
		svc.Close()
	})
	return h
}

func waitDial(t *testing.T, addr string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		c, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			c.Close()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("server %s did not start", addr)
}

func startProxy(t *testing.T, target string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				u, err := net.Dial("tcp", target)
				if err != nil {
					return
				}
				defer u.Close()
				done := make(chan struct{}, 2)
				go func() { io.Copy(u, c); done <- struct{}{} }()
				go func() { io.Copy(c, u); done <- struct{}{} }()
				<-done
			}()
		}
	}()
	return ln.Addr().String()
}

func (h *harness) network(t *testing.T, name string) *provider.Network {
	t.Helper()
	n, err := h.svc.CreateNetwork(context.Background(), name, []string{"admin", "friends", "family"})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func (h *harness) lighthouse(t *testing.T, n *provider.Network, endpoint string) *provider.LighthouseRecord {
	t.Helper()
	lh := provider.LighthouseRecord{
		ID: ids.New("lh"), NetworkID: n.ID, ProviderID: h.svc.Provider().ID,
		IdentityPubKey: "test", TLSPin: "sha256:test", TunnelAddress: endpoint,
		TransferAddress: endpoint, UnderlayAddress: "127.0.0.1:4242", UDPPort: 4242,
		NebulaPubKey: "test", Status: "ready", CreatedAt: time.Now(),
	}
	if _, port, err := net.SplitHostPort(endpoint); err == nil {
		fmt.Sscanf(port, "%d", &lh.TransferPort)
	}
	if err := h.svc.Store().CreateLighthouse(context.Background(), lh); err != nil {
		t.Fatal(err)
	}
	rec, err := h.svc.Store().GetLighthouse(context.Background(), lh.ID)
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func (h *harness) invite(t *testing.T, network, name string) *apiv1.Invite {
	t.Helper()
	res, err := h.svc.CreateInvite(context.Background(), network, time.Hour, name, []string{"friends"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	inv := res.Payload
	return &inv
}

func (h *harness) client(inv *apiv1.Invite) (*agent.ProviderClient, ed25519.PrivateKey) {
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	return agent.NewProviderClient(inv, priv), priv
}

func nebulaKeyPEM(t *testing.T) string {
	t.Helper()
	pub, _, err := pki.GenerateNebulaKey()
	if err != nil {
		t.Fatal(err)
	}
	return pki.NebulaPublicPEM(pub)
}

func enroll(t *testing.T, c *agent.ProviderClient, inv *apiv1.Invite) *apiv1.State {
	t.Helper()
	st, err := c.Enroll(context.Background(), inv, apiv1.DeviceInfo{Name: "laptop", OS: "linux", Arch: "amd64", AgentVersion: "test"}, nebulaKeyPEM(t), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestInitCreatesProvider(t *testing.T) {
	dir := t.TempDir()
	res, err := provider.Init(context.Background(), provider.InitOptions{Dir: dir, ProviderName: "Alice", AdminPassword: "password123",
		AdminAddr: "127.0.0.1:18444", DeviceAddr: "127.0.0.1:18443"})
	if err != nil {
		t.Fatal(err)
	}
	if res.ProviderID == "" || !strings.HasPrefix(res.ControlPlaneFingerprint, "sha256:") {
		t.Fatalf("bad init result: %+v", res)
	}
	if !auth.VerifyPassword(mustProviderHash(t, dir), "password123") {
		t.Fatal("admin password hash does not verify")
	}
	if _, err := provider.Init(context.Background(), provider.InitOptions{Dir: dir, AdminPassword: "password123"}); err == nil {
		t.Fatal("second init succeeded")
	}
	svc, err := provider.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	cfg := svc.Config()
	if !strings.HasPrefix(cfg.AdminAddr, "127.0.0.1:") || !strings.HasPrefix(cfg.DeviceAddr, "127.0.0.1:") {
		t.Fatalf("listeners are not loopback: %+v", cfg)
	}
}

func mustProviderHash(t *testing.T, dir string) string {
	t.Helper()
	svc, err := provider.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	p, err := svc.Store().GetProvider(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return p.AdminPasswordHash
}

func TestNetworkPrefixesAndCA(t *testing.T) {
	h := newHarness(t)
	seen := map[string]bool{}
	var n *provider.Network
	for i := 0; i < 25; i++ {
		n = h.network(t, fmt.Sprintf("net%d", i))
	}
	all, _ := h.svc.Store().ListNetworks(context.Background())
	for _, x := range all {
		key := x.PrefixV4 + "|" + x.PrefixV6
		if seen[key] {
			t.Fatalf("duplicate prefix %s", key)
		}
		seen[key] = true
	}
	ca, err := h.svc.Store().GetActiveCA(context.Background(), n.ID)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := pki.ParseCertificate([]byte(ca.CertPEM))
	if err != nil {
		t.Fatal(err)
	}
	if !cert.IsCA() {
		t.Fatal("CA certificate is not a CA")
	}
	if len(ca.KeyEnc) == 0 || strings.Contains(string(ca.KeyEnc), "PRIVATE") {
		t.Fatal("CA key is not encrypted")
	}
}

func TestEnrollmentThroughProxyAndStateAuth(t *testing.T) {
	h := newHarness(t)
	n := h.network(t, "family")
	h.lighthouse(t, n, h.proxy)
	inv := h.invite(t, "family", "laptop")
	client, devicePriv := h.client(inv)
	st := enroll(t, client, inv)
	if st.ProviderID != inv.ProviderID || st.NetworkID != inv.NetworkID {
		t.Fatalf("bad state: %+v", st)
	}
	if len(st.Membership.OverlayIPs) != 2 {
		t.Fatalf("expected dual-stack addresses, got %v", st.Membership.OverlayIPs)
	}
	cert, err := pki.ParseCertificate([]byte(st.Membership.CertPEM))
	if err != nil {
		t.Fatal(err)
	}
	if cert.Version() != 2 {
		t.Fatalf("certificate version = %d", cert.Version())
	}
	if st.Revision <= 1 {
		t.Fatalf("revision did not advance: %d", st.Revision)
	}
	got, err := client.FetchState(context.Background(), n.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Membership.CertFingerprint != st.Membership.CertFingerprint {
		t.Fatal("state fingerprint changed")
	}
	// Cross-provider replay must fail.
	wrong := *inv
	wrong.ProviderID = "pr_someone_else"
	c2 := agent.NewProviderClient(&wrong, devicePriv)
	c2.Endpoints = inv.TransferEndpoints
	if _, err := c2.FetchState(context.Background(), n.ID); err == nil {
		t.Fatal("cross-provider request accepted")
	}
	// Stale signed request must fail.
	body := []byte(`{"network_id":"` + n.ID + `"}`)
	errResp := doSigned(t, h, devicePriv, inv.ProviderID, "/v1/state", body, time.Now().Add(-time.Hour))
	if !strings.Contains(errResp, "clock skew") {
		t.Fatalf("expected stale error, got %s", errResp)
	}
}

func doSigned(t *testing.T, h *harness, key ed25519.PrivateKey, providerID, path string, body []byte, at time.Time) string {
	t.Helper()
	host, _, _ := net.SplitHostPort(h.proxy)
	cfg := pki.VerifyPinnedConnection(h.svc.Provider().ControlPlaneFingerprint, host)
	cfg.NextProtos = []string{"http/1.1"}
	raw, err := net.Dial("tcp", h.proxy)
	if err != nil {
		t.Fatal(err)
	}
	tc := tls.Client(raw, cfg)
	if err := tc.Handshake(); err != nil {
		t.Fatal(err)
	}
	tr := &http.Transport{DialTLSContext: func(context.Context, string, string) (net.Conn, error) { return tc, nil }}
	req, _ := http.NewRequest(http.MethodPost, "https://"+h.proxy+path, strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(apiv1.HeaderAPIVersion, apiv1.Version)
	for k, v := range signing.Headers(key, providerID, signing.PublicKeyHeader(key.Public().(ed25519.PublicKey)), http.MethodPost, path, body, at) {
		req.Header[k] = v
	}
	resp, err := (&http.Client{Transport: tr}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	var e apiv1.ErrorResponse
	_ = json.Unmarshal(b, &e)
	return e.Message
}

func TestInviteSingleUseExpiryRevocationAndLighthouseRequirement(t *testing.T) {
	h := newHarness(t)
	n := h.network(t, "family")
	if _, err := h.svc.CreateInvite(context.Background(), "family", time.Hour, "", nil, nil); err == nil {
		t.Fatal("invite created without a lighthouse")
	}
	h.lighthouse(t, n, h.proxy)
	inv := h.invite(t, "family", "")
	c, _ := h.client(inv)
	enroll(t, c, inv)
	st, err := c.Enroll(context.Background(), inv, apiv1.DeviceInfo{Name: "x"}, nebulaKeyPEM(t), nil, nil)
	if err == nil || !strings.Contains(err.Error(), apiv1.CodeUsed) {
		t.Fatalf("reused invite: %v", err)
	}
	_ = st
	// Revoked invite.
	inv2 := h.invite(t, "family", "")
	res, _ := h.svc.Store().ListInvites(context.Background(), n.ID)
	var revokeID string
	for i := range res {
		if res[i].TokenHash == ids.HashToken(inv2.Token) {
			revokeID = res[i].ID
		}
	}
	if revokeID == "" {
		t.Fatal("invite not found")
	}
	if err := h.svc.RevokeInvite(context.Background(), revokeID); err != nil {
		t.Fatal(err)
	}
	c2, _ := h.client(inv2)
	if _, err := c2.Enroll(context.Background(), inv2, apiv1.DeviceInfo{Name: "y"}, nebulaKeyPEM(t), nil, nil); err == nil {
		t.Fatal("revoked invite accepted")
	}
	// Expired invite, inserted directly so the service clock is bypassed.
	tok, _ := ids.Token()
	exp := provider.Invite{ID: ids.New("inv"), NetworkID: n.ID, TokenHash: ids.HashToken(tok), ExpiresAt: time.Now().Add(-time.Minute), CreatedAt: time.Now().Add(-time.Hour)}
	if err := h.svc.Store().CreateInvite(context.Background(), exp); err != nil {
		t.Fatal(err)
	}
	expired := apiv1.Invite{APIVersion: apiv1.Version, Token: tok, ProviderID: h.svc.Provider().ID,
		ProviderName: "Alice", NetworkID: n.ID, NetworkName: n.Name,
		ControlPlaneFingerprint: h.svc.Provider().ControlPlaneFingerprint,
		CAFingerprint:           activeCAFP(t, h, n.ID), TransferEndpoints: []apiv1.TransferEndpoint{{LighthouseID: "x", Address: h.proxy}}}
	c3, _ := h.client(&expired)
	if _, err := c3.Enroll(context.Background(), &expired, apiv1.DeviceInfo{Name: "z"}, nebulaKeyPEM(t), nil, nil); err == nil || !strings.Contains(err.Error(), apiv1.CodeExpired) {
		t.Fatalf("expired invite: %v", err)
	}
}

func activeCAFP(t *testing.T, h *harness, networkID string) string {
	t.Helper()
	ca, err := h.svc.Store().GetActiveCA(context.Background(), networkID)
	if err != nil {
		t.Fatal(err)
	}
	return ca.Fingerprint
}

func TestIPv4ConflictYieldsIPv6Only(t *testing.T) {
	h := newHarness(t)
	n := h.network(t, "family")
	h.lighthouse(t, n, h.proxy)
	inv := h.invite(t, "family", "")
	c, _ := h.client(inv)
	st, err := c.Enroll(context.Background(), inv, apiv1.DeviceInfo{Name: "laptop"}, nebulaKeyPEM(t), []string{n.PrefixV4}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Membership.OverlayIPs) != 1 || strings.Contains(st.Membership.OverlayIPs[0], ".") {
		t.Fatalf("expected IPv6-only, got %v", st.Membership.OverlayIPs)
	}
}

func TestGroupChangeReissuesCertificate(t *testing.T) {
	h := newHarness(t)
	n := h.network(t, "family")
	h.lighthouse(t, n, h.proxy)
	inv := h.invite(t, "family", "")
	c, _ := h.client(inv)
	st := enroll(t, c, inv)
	updated, err := h.svc.SetHostGroups(context.Background(), st.Membership.HostID, []string{"admin"})
	if err != nil {
		t.Fatal(err)
	}
	if updated.CertFingerprint == st.Membership.CertFingerprint {
		t.Fatal("group change did not reissue the certificate")
	}
	if len(updated.Groups) != 1 || updated.Groups[0] != "admin" {
		t.Fatalf("groups = %v", updated.Groups)
	}
	if len(updated.Addresses) != len(st.Membership.OverlayIPs) {
		t.Fatal("group change changed addresses")
	}
}

func TestRenewalRevocationAndBlocklist(t *testing.T) {
	h := newHarness(t)
	n := h.network(t, "family")
	h.lighthouse(t, n, h.proxy)
	inv := h.invite(t, "family", "")
	c, _ := h.client(inv)
	st := enroll(t, c, inv)
	h.svc.Now = func() time.Time { return time.Now().Add(24 * time.Hour) }
	devKeyHeader := base64.StdEncoding.EncodeToString(c.DeviceKey.Public().(ed25519.PublicKey))
	dev, err := h.svc.Store().GetDeviceByKey(context.Background(), h.svc.Provider().ID, devKeyHeader)
	if err != nil {
		t.Fatal(err)
	}
	renewed, err := h.svc.Renew(context.Background(), dev, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	if renewed.Membership.CertFingerprint == st.Membership.CertFingerprint {
		t.Fatal("certificate was not renewed")
	}
	if len(renewed.Membership.OverlayIPs) != len(st.Membership.OverlayIPs) {
		t.Fatal("renewal changed addresses")
	}
	if len(renewed.Membership.Blocklist) != 0 {
		t.Fatalf("unexpected blocklist: %v", renewed.Membership.Blocklist)
	}
	hostID := renewed.Membership.HostID
	if err := h.svc.RevokeHost(context.Background(), hostID); err != nil {
		t.Fatal(err)
	}
	hosts, _ := h.svc.Store().ListHosts(context.Background(), n.ID)
	var fp string
	for _, hh := range hosts {
		if hh.ID == hostID {
			fp = hh.CertFingerprint
		}
	}
	bl, _ := h.svc.Store().ListBlocklist(context.Background(), n.ID)
	if len(bl) != 1 || bl[0] != fp {
		t.Fatalf("blocklist = %v, want %s", bl, fp)
	}
}

func TestCARotationAndRetirement(t *testing.T) {
	h := newHarness(t)
	n := h.network(t, "family")
	h.lighthouse(t, n, h.proxy)
	inv := h.invite(t, "family", "")
	c, _ := h.client(inv)
	st := enroll(t, c, inv)
	oldCA, _ := h.svc.Store().GetActiveCA(context.Background(), n.ID)
	succ, err := h.svc.RotateCA(context.Background(), "family")
	if err != nil {
		t.Fatal(err)
	}
	bundle, _ := h.svc.Store().GetTrustBundle(context.Background(), n.ID)
	if len(bundle) != 2 {
		t.Fatalf("trust bundle has %d CAs", len(bundle))
	}
	if err := h.svc.RetireCA(context.Background(), "family"); err == nil {
		t.Fatal("retired CA with a live dependent host")
	}
	if err := h.svc.RevokeHost(context.Background(), st.Membership.HostID); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.RetireCA(context.Background(), "family"); err != nil {
		t.Fatalf("retire after revoking old host: %v", err)
	}
	ca, _ := h.svc.Store().GetActiveCA(context.Background(), n.ID)
	if ca.ID != succ.ID || ca.Fingerprint == oldCA.Fingerprint {
		t.Fatal("successor is not active")
	}
}

func TestAPIversionRejected(t *testing.T) {
	h := newHarness(t)
	body := []byte(`{"api_version":"0"}`)
	req, _ := http.NewRequest(http.MethodPost, "http://"+h.addr+"/v1/enroll", strings.NewReader(string(body)))
	req.Header.Set(apiv1.HeaderAPIVersion, "0")
	// The device listener is TLS; use the proxy with a pin.
	host, _, _ := net.SplitHostPort(h.proxy)
	cfg := pki.VerifyPinnedConnection(h.svc.Provider().ControlPlaneFingerprint, host)
	cfg.NextProtos = []string{"http/1.1"}
	raw, err := net.Dial("tcp", h.proxy)
	if err != nil {
		t.Fatal(err)
	}
	tc := tls.Client(raw, cfg)
	if err := tc.Handshake(); err != nil {
		t.Fatal(err)
	}
	tr := &http.Transport{DialTLSContext: func(context.Context, string, string) (net.Conn, error) { return tc, nil }}
	req, _ = http.NewRequest(http.MethodPost, "https://"+h.proxy+"/v1/enroll", strings.NewReader(string(body)))
	req.Header.Set(apiv1.HeaderAPIVersion, "0")
	resp, err := (&http.Client{Transport: tr}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 400 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	var e apiv1.ErrorResponse
	json.NewDecoder(resp.Body).Decode(&e)
	if e.Code != apiv1.CodeIncompatibleVersion || e.SupportedVersion != apiv1.Version {
		t.Fatalf("bad error: %+v", e)
	}
}

func TestAdminPathsUnreachableThroughDeviceAPI(t *testing.T) {
	h := newHarness(t)
	host, _, _ := net.SplitHostPort(h.proxy)
	cfg := pki.VerifyPinnedConnection(h.svc.Provider().ControlPlaneFingerprint, host)
	cfg.NextProtos = []string{"http/1.1"}
	raw, err := net.Dial("tcp", h.proxy)
	if err != nil {
		t.Fatal(err)
	}
	tc := tls.Client(raw, cfg)
	if err := tc.Handshake(); err != nil {
		t.Fatal(err)
	}
	tr := &http.Transport{DialTLSContext: func(context.Context, string, string) (net.Conn, error) { return tc, nil }}
	resp, err := (&http.Client{Transport: tr}).Get("https://" + h.proxy + "/admin")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Fatalf("admin path returned %d", resp.StatusCode)
	}
}

func TestLighthouseUnderlayUpdateBumpsState(t *testing.T) {
	h := newHarness(t)
	n := h.network(t, "family")
	lh := h.lighthouse(t, n, h.proxy)
	changed, err := h.svc.Store().UpdateLighthouseUnderlay(context.Background(), lh.ID, "new.example:5555", 5555)
	if err != nil || !changed {
		t.Fatalf("update: changed=%v err=%v", changed, err)
	}
	fresh, err := h.svc.Store().GetLighthouse(context.Background(), lh.ID)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.UnderlayAddress != "new.example:5555" || fresh.UDPPort != 5555 {
		t.Fatalf("underlay not updated: %+v", fresh)
	}
	if changed, _ := h.svc.Store().UpdateLighthouseUnderlay(context.Background(), lh.ID, "new.example:5555", 5555); changed {
		t.Fatal("unchanged underlay reported as changed")
	}
}

func TestSignedRequestReplayRejected(t *testing.T) {
	h := newHarness(t)
	n := h.network(t, "family")
	h.lighthouse(t, n, h.proxy)
	inv := h.invite(t, "family", "")
	c, priv := h.client(inv)
	enroll(t, c, inv)

	body, _ := json.Marshal(map[string]string{"network_id": inv.NetworkID})
	hdr := signing.HeadersWithNonce(priv, inv.ProviderID, signing.PublicKeyHeader(priv.Public().(ed25519.PublicKey)),
		"POST", "/v1/state", body, time.Now(), "replay-test-nonce")
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	send := func() int {
		req, err := http.NewRequest("POST", "https://"+h.addr+"/v1/state", strings.NewReader(string(body)))
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range hdr {
			req.Header[k] = v
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		io.Copy(io.Discard, resp.Body)
		return resp.StatusCode
	}
	if code := send(); code != http.StatusOK {
		t.Fatalf("first signed request = %d", code)
	}
	if code := send(); code != http.StatusConflict {
		t.Fatalf("replayed request = %d, want 409", code)
	}
}

func TestSigningHelperBase64(t *testing.T) {
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	hdr := signing.PublicKeyHeader(priv.Public().(ed25519.PublicKey))
	b, err := base64.StdEncoding.DecodeString(hdr)
	if err != nil || len(b) != 32 {
		t.Fatal("bad public key header")
	}
}

func TestTenHostSmoke(t *testing.T) {
	h := newHarness(t)
	n := h.network(t, "family")
	h.lighthouse(t, n, h.proxy)
	var hosts []string
	for i := 0; i < 10; i++ {
		inv := h.invite(t, "family", fmt.Sprintf("host%d", i))
		c, _ := h.client(inv)
		st := enroll(t, c, inv)
		hosts = append(hosts, st.Membership.HostID)
	}
	if len(hosts) != 10 {
		t.Fatalf("hosts = %d", len(hosts))
	}
	statuses, err := h.svc.HostStatuses(context.Background(), "family")
	if err != nil {
		t.Fatal(err)
	}
	if len(statuses) != 10 {
		t.Fatalf("provider sees %d hosts", len(statuses))
	}
	if err := h.svc.RevokeHost(context.Background(), hosts[0]); err != nil {
		t.Fatal(err)
	}
	bl, _ := h.svc.Store().ListBlocklist(context.Background(), n.ID)
	if len(bl) != 1 {
		t.Fatalf("blocklist = %v", bl)
	}
	// Every other host is unaffected.
	statuses, _ = h.svc.HostStatuses(context.Background(), "family")
	revoked := 0
	for _, s := range statuses {
		if s.RevokedAt != nil {
			revoked++
		}
	}
	if revoked != 1 {
		t.Fatalf("revoked hosts = %d", revoked)
	}
}

func TestTenHostsAcrossTwoNetworksAndTwoLighthouses(t *testing.T) {
	h := newHarness(t)
	n1 := h.network(t, "family")
	n2 := h.network(t, "lab")
	proxy2 := startProxy(t, h.addr)
	h.lighthouse(t, n1, h.proxy)
	h.lighthouse(t, n2, proxy2)
	var hosts1, hosts2 []string
	for i := 0; i < 10; i++ {
		network := "family"
		if i >= 5 {
			network = "lab"
		}
		inv := h.invite(t, network, fmt.Sprintf("host%d", i))
		c, _ := h.client(inv)
		st := enroll(t, c, inv)
		if network == "family" {
			hosts1 = append(hosts1, st.Membership.HostID)
		} else {
			hosts2 = append(hosts2, st.Membership.HostID)
		}
	}
	s1, _ := h.svc.HostStatuses(context.Background(), "family")
	s2, _ := h.svc.HostStatuses(context.Background(), "lab")
	if len(s1) != 5 || len(s2) != 5 {
		t.Fatalf("hosts per network: %d/%d", len(s1), len(s2))
	}
	if err := h.svc.RevokeHost(context.Background(), hosts1[0]); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.RevokeHost(context.Background(), hosts2[0]); err != nil {
		t.Fatal(err)
	}
	if bl, _ := h.svc.Store().ListBlocklist(context.Background(), n1.ID); len(bl) != 1 {
		t.Fatalf("network 1 blocklist = %v", bl)
	}
	if bl, _ := h.svc.Store().ListBlocklist(context.Background(), n2.ID); len(bl) != 1 {
		t.Fatalf("network 2 blocklist = %v", bl)
	}
}

func TestBackupRestorePreservesInventory(t *testing.T) {
	h := newHarness(t)
	n := h.network(t, "family")
	h.lighthouse(t, n, h.proxy)
	inv := h.invite(t, "family", "")
	c, _ := h.client(inv)
	enroll(t, c, inv)
	out := filepath.Join(t.TempDir(), "backup.tar.gz")
	if err := provider.Backup(context.Background(), h.dir, out); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	rec, err := provider.Restore(context.Background(), dest, out)
	if err != nil {
		t.Fatal(err)
	}
	if rec.ID != h.svc.Provider().ID {
		t.Fatalf("provider id changed: %s", rec.ID)
	}
	restored, err := provider.Open(context.Background(), dest)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	nets, _ := restored.Store().ListNetworks(context.Background())
	if len(nets) != 1 || nets[0].Name != "family" {
		t.Fatalf("networks: %+v", nets)
	}
	cas, _ := restored.Store().ListCAs(context.Background(), n.ID)
	if len(cas) != 1 {
		t.Fatalf("CAs: %d", len(cas))
	}
	hosts, _ := restored.Store().ListHosts(context.Background(), n.ID)
	if len(hosts) != 1 {
		t.Fatalf("hosts: %d", len(hosts))
	}
	lhs, _ := restored.Store().ListLighthouses(context.Background(), n.ID)
	if len(lhs) != 1 {
		t.Fatalf("lighthouses: %d", len(lhs))
	}
}
