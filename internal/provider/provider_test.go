package provider_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/auth"
	"github.com/basilyes/friends_network/internal/ids"
	"github.com/basilyes/friends_network/internal/pki"
	"github.com/basilyes/friends_network/internal/provider"
)

type harness struct {
	svc    *provider.Service
	ctx    context.Context
	cancel context.CancelFunc
	admin  string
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
	admin := fmt.Sprintf("127.0.0.1:%d", freePort(t))
	if _, err := provider.Init(context.Background(), provider.InitOptions{
		Dir: dir, ProviderName: "Alice", AdminPassword: "password123", AdminAddr: admin,
	}); err != nil {
		t.Fatal(err)
	}
	svc, err := provider.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	h := &harness{svc: svc, ctx: ctx, cancel: cancel, admin: admin, dir: dir}
	psrv, err := provider.NewServer(svc)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	go psrv.Run(ctx)
	waitDial(t, admin)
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

func (h *harness) network(t *testing.T, name string) *provider.Network {
	t.Helper()
	n, err := h.svc.CreateNetwork(context.Background(), name, []string{"admin", "friends", "family"})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func (h *harness) inviteRow(t *testing.T, n *provider.Network) string {
	t.Helper()
	tok, err := ids.Token()
	if err != nil {
		t.Fatal(err)
	}
	inv := provider.Invite{ID: ids.New("inv"), NetworkID: n.ID, TokenHash: ids.HashToken(tok),
		ExpiresAt: time.Now().Add(time.Hour), CreatedAt: time.Now(), LighthouseID: "lh_test"}
	if err := h.svc.Store().CreateInvite(context.Background(), inv); err != nil {
		t.Fatal(err)
	}
	return tok
}

type enrolled struct {
	State      *apiv1.State
	DeviceKey  ed25519.PrivateKey
	DeviceKeyS string
}

func (h *harness) enroll(t *testing.T, networkID, token, name string) *enrolled {
	t.Helper()
	_, devPriv, _ := ed25519.GenerateKey(rand.Reader)
	devKey := devPriv.Public().(ed25519.PublicKey)
	pub, _, _ := pki.GenerateNebulaKey()
	st, err := h.svc.Enroll(context.Background(), apiv1.EnrollmentRequest{
		APIVersion: apiv1.Version, NetworkID: networkID, Token: token,
		Device:          apiv1.DeviceInfo{Name: name, OS: "linux", Arch: "amd64", AgentVersion: "test"},
		NebulaPublicKey: pki.NebulaPublicPEM(pub),
		DevicePublicKey: encodeKey(devKey),
	})
	if err != nil {
		t.Fatal(err)
	}
	return &enrolled{State: st, DeviceKey: devPriv, DeviceKeyS: encodeKey(devKey)}
}

func encodeKey(pub ed25519.PublicKey) string {
	return base64.StdEncoding.EncodeToString(pub)
}

func TestInitCreatesProvider(t *testing.T) {
	dir := t.TempDir()
	res, err := provider.Init(context.Background(), provider.InitOptions{Dir: dir, ProviderName: "Alice",
		AdminPassword: "password123", AdminAddr: "127.0.0.1:18444"})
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
	if !strings.HasPrefix(svc.Config().AdminAddr, "127.0.0.1:") {
		t.Fatalf("admin listener is not loopback: %+v", svc.Config())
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

func TestEnrollmentDirectAndInviteLifecycle(t *testing.T) {
	h := newHarness(t)
	n := h.network(t, "family")
	tok := h.inviteRow(t, n)
	e := h.enroll(t, n.ID, tok, "laptop")
	if e.State.ProviderID != h.svc.Provider().ID || e.State.NetworkID != n.ID {
		t.Fatalf("bad state: %+v", e.State)
	}
	if len(e.State.Membership.OverlayIPs) != 2 {
		t.Fatalf("expected dual-stack addresses, got %v", e.State.Membership.OverlayIPs)
	}
	if e.State.ControlPlanePublicKey != h.svc.ControlPlane().SigningPublicKey() {
		t.Fatal("state does not carry the provider signing key")
	}
	cert, err := pki.ParseCertificate([]byte(e.State.Membership.CertPEM))
	if err != nil {
		t.Fatal(err)
	}
	if cert.Version() != 2 {
		t.Fatalf("certificate version = %d", cert.Version())
	}
	if e.State.Revision <= 1 {
		t.Fatalf("revision did not advance: %d", e.State.Revision)
	}
	// Reuse.
	pub2, _, _ := pki.GenerateNebulaKey()
	if _, err := h.svc.Enroll(context.Background(), apiv1.EnrollmentRequest{
		APIVersion: apiv1.Version, NetworkID: n.ID, Token: tok,
		Device: apiv1.DeviceInfo{Name: "x"}, NebulaPublicKey: pki.NebulaPublicPEM(pub2),
		DevicePublicKey: e.DeviceKeyS,
	}); err == nil || !strings.Contains(err.Error(), apiv1.CodeUsed) {
		t.Fatalf("reused invite: %v", err)
	}
	// The per-invite key is cleared after use.
	rows, _ := h.svc.Store().ListInvites(context.Background(), n.ID)
	for _, inv := range rows {
		if inv.TokenHash == ids.HashToken(tok) && len(inv.EncryptedPrivateKey) != 0 {
			t.Fatal("invite key was not cleared after enrollment")
		}
	}
}

func TestIPv4ConflictYieldsIPv6Only(t *testing.T) {
	h := newHarness(t)
	n := h.network(t, "family")
	tok := h.inviteRow(t, n)
	_, devPriv, _ := ed25519.GenerateKey(rand.Reader)
	devKey := devPriv.Public().(ed25519.PublicKey)
	pub, _, _ := pki.GenerateNebulaKey()
	st, err := h.svc.Enroll(context.Background(), apiv1.EnrollmentRequest{
		APIVersion: apiv1.Version, NetworkID: n.ID, Token: tok,
		Device: apiv1.DeviceInfo{Name: "laptop"}, NebulaPublicKey: pki.NebulaPublicPEM(pub),
		DevicePublicKey: encodeKey(devKey), ExistingPrefixes: []string{n.PrefixV4},
	})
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
	tok := h.inviteRow(t, n)
	e := h.enroll(t, n.ID, tok, "laptop")
	updated, err := h.svc.SetHostGroups(context.Background(), e.State.Membership.HostID, []string{"admin"})
	if err != nil {
		t.Fatal(err)
	}
	if updated.CertFingerprint == e.State.Membership.CertFingerprint {
		t.Fatal("group change did not reissue the certificate")
	}
	if len(updated.Groups) != 1 || updated.Groups[0] != "admin" {
		t.Fatalf("groups = %v", updated.Groups)
	}
}

func TestProviderPushRenewalAndExpiryRecovery(t *testing.T) {
	h := newHarness(t)
	n := h.network(t, "family")
	tok := h.inviteRow(t, n)
	e := h.enroll(t, n.ID, tok, "laptop")
	before := e.State.Membership.CertFingerprint
	h.svc.Now = func() time.Time { return time.Now().Add(80 * 24 * time.Hour) }
	if err := h.svc.RunMaintenance(context.Background()); err != nil {
		t.Fatal(err)
	}
	host, err := h.svc.Store().GetHost(context.Background(), e.State.Membership.HostID)
	if err != nil {
		t.Fatal(err)
	}
	if host.CertFingerprint == before {
		t.Fatal("provider did not push a renewal")
	}
	// An expired certificate is reissued the same way.
	h.svc.Now = func() time.Time { return time.Now().Add(400 * 24 * time.Hour) }
	if err := h.svc.RunMaintenance(context.Background()); err != nil {
		t.Fatal(err)
	}
	expired, _ := h.svc.Store().GetHost(context.Background(), e.State.Membership.HostID)
	if expired.CertFingerprint == host.CertFingerprint {
		t.Fatal("expired certificate was not reissued")
	}
}

func TestRevocationAndBlocklist(t *testing.T) {
	h := newHarness(t)
	n := h.network(t, "family")
	tok := h.inviteRow(t, n)
	e := h.enroll(t, n.ID, tok, "laptop")
	if err := h.svc.RevokeHost(context.Background(), e.State.Membership.HostID); err != nil {
		t.Fatal(err)
	}
	bl, _ := h.svc.Store().ListBlocklist(context.Background(), n.ID)
	if len(bl) != 1 || bl[0] != e.State.Membership.CertFingerprint {
		t.Fatalf("blocklist = %v", bl)
	}
}

func TestCARotationAndRetirement(t *testing.T) {
	h := newHarness(t)
	n := h.network(t, "family")
	tok := h.inviteRow(t, n)
	e := h.enroll(t, n.ID, tok, "laptop")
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
	if err := h.svc.RevokeHost(context.Background(), e.State.Membership.HostID); err != nil {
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

func TestExpiredInviteKeyIsDiscarded(t *testing.T) {
	h := newHarness(t)
	n := h.network(t, "family")
	tok, _ := ids.Token()
	inv := provider.Invite{ID: ids.New("inv"), NetworkID: n.ID, TokenHash: ids.HashToken(tok),
		ExpiresAt: time.Now().Add(-time.Hour), CreatedAt: time.Now().Add(-2 * time.Hour),
		EncryptedPrivateKey: []byte("encrypted"), EncryptionPublicKey: "pub", LighthouseID: "lh"}
	if err := h.svc.Store().CreateInvite(context.Background(), inv); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.RunMaintenance(context.Background()); err != nil {
		t.Fatal(err)
	}
	rows, _ := h.svc.Store().ListInvites(context.Background(), n.ID)
	if len(rows) != 1 || len(rows[0].EncryptedPrivateKey) != 0 {
		t.Fatalf("expired invite key retained: %+v", rows)
	}
	// A revoked invite is also terminal and must not retain its key.
	revokedTok, _ := ids.Token()
	revoked := provider.Invite{ID: ids.New("inv"), NetworkID: n.ID, TokenHash: ids.HashToken(revokedTok),
		ExpiresAt: time.Now().Add(time.Hour), CreatedAt: time.Now(),
		EncryptedPrivateKey: []byte("encrypted"), EncryptionPublicKey: "pub", LighthouseID: "lh"}
	if err := h.svc.Store().CreateInvite(context.Background(), revoked); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.Store().RevokeInvite(context.Background(), revoked.ID); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.RunMaintenance(context.Background()); err != nil {
		t.Fatal(err)
	}
	rows, _ = h.svc.Store().ListInvites(context.Background(), n.ID)
	for _, inv := range rows {
		if inv.ID == revoked.ID && len(inv.EncryptedPrivateKey) != 0 {
			t.Fatalf("revoked invite key retained: %+v", inv)
		}
	}
}

func TestInviteRequiresLighthouse(t *testing.T) {
	h := newHarness(t)
	h.network(t, "family")
	if _, err := h.svc.CreateInvite(context.Background(), "family", time.Hour, "", nil, nil); err == nil {
		t.Fatal("invite created without a lighthouse")
	}
}

func TestTenHostSmoke(t *testing.T) {
	h := newHarness(t)
	n := h.network(t, "family")
	var hosts []string
	for i := 0; i < 10; i++ {
		tok := h.inviteRow(t, n)
		e := h.enroll(t, n.ID, tok, fmt.Sprintf("host%d", i))
		hosts = append(hosts, e.State.Membership.HostID)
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
}

func TestBackupRestorePreservesInventory(t *testing.T) {
	h := newHarness(t)
	n := h.network(t, "family")
	tok := h.inviteRow(t, n)
	h.enroll(t, n.ID, tok, "laptop")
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
}
