package agent

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/agentconfig"
	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/hostwire"
	"github.com/basilyes/friends_network/internal/ids"
	"github.com/basilyes/friends_network/internal/pki"
)

// joinInvite builds a syntactically valid invite for provider p / network n.
// The trust anchors deliberately do not exist as real keys: every test in this
// file stops before any dialing.
func joinInvite() apiv1.Invite {
	return apiv1.Invite{APIVersion: apiv1.Version, Token: "t", ProviderID: "p", ProviderName: "Alice",
		NetworkID: "n", NetworkName: "family", ControlPlaneFingerprint: "sha256:cp",
		ControlPlanePublicKey: "cp-key", InviteEncryptionPublicKey: "enc-key", CAFingerprint: "sha256:ca",
		TransferEndpoints: []apiv1.TransferEndpoint{{LighthouseID: "lh", Address: "127.0.0.1:1"}},
		ExpiresAt:         time.Now().Add(time.Hour)}
}

func TestJoinFingerprintMismatchBeforeEnrollment(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inv := joinInvite()
	link, err := inviteEncode(inv)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name    string
		cp, ca  string
		wantErr string
	}{
		// The CA pin branch is only exercised here; integration covers the
		// control-plane one.
		{name: "CA pin mismatch", cp: inv.ControlPlaneFingerprint, ca: "sha256:other-ca", wantErr: "CA fingerprint mismatch"},
		{name: "control-plane pin mismatch", cp: "sha256:other-cp", ca: inv.CAFingerprint, wantErr: "control-plane fingerprint mismatch"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := a.Join(context.Background(), link, JoinOptions{
				Yes: true, ExpectedControlPlane: tc.cp, ExpectedCA: tc.ca,
			})
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("mismatch accepted: %v", err)
			}
		})
	}
}

func TestJoinRefusesDuplicateMembership(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.Cfg.UpsertMembership(agentconfig.Membership{
		Key: agentconfig.MembershipKey("p", "n"), ProviderID: "p", NetworkID: "n",
	})
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	inv := joinInvite()
	link, err := inviteEncode(inv)
	if err != nil {
		t.Fatal(err)
	}
	_, err = a.Join(context.Background(), link, JoinOptions{
		Yes: true, ExpectedControlPlane: inv.ControlPlaneFingerprint, ExpectedCA: inv.CAFingerprint,
	})
	if err == nil || !strings.Contains(err.Error(), "already has a membership in Alice/family") {
		t.Fatalf("duplicate membership accepted: %v", err)
	}
}

func TestJoinInteractivePreviewCarriesTrustAnchors(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inv := joinInvite()
	link, err := inviteEncode(inv)
	if err != nil {
		t.Fatal(err)
	}
	var preview JoinPreview
	_, err = a.Join(context.Background(), link, JoinOptions{Confirm: func(p JoinPreview) error {
		preview = p
		return errors.New("user declined")
	}})
	if err == nil || !strings.Contains(err.Error(), "user declined") {
		t.Fatalf("declined confirmation: %v", err)
	}
	// Interactive enrollment must show both trust anchors before anything is
	// sent, so the owner can compare them out of band.
	if preview.ControlPlaneFingerprint != inv.ControlPlaneFingerprint {
		t.Fatalf("preview control-plane pin = %q, want %q", preview.ControlPlaneFingerprint, inv.ControlPlaneFingerprint)
	}
	if preview.CAFingerprint != inv.CAFingerprint {
		t.Fatalf("preview CA fingerprint = %q, want %q", preview.CAFingerprint, inv.CAFingerprint)
	}
	if preview.ProviderName != "Alice" || preview.NetworkName != "family" {
		t.Fatalf("preview identity: %+v", preview)
	}
	if len(preview.Endpoints) != 1 || preview.Endpoints[0] != "127.0.0.1:1" {
		t.Fatalf("preview endpoints: %v", preview.Endpoints)
	}
	if preview.ExpiresAt.IsZero() || !preview.ExpiresAt.After(time.Now()) {
		t.Fatalf("preview expiry not carried: %v", preview.ExpiresAt)
	}
}

// startEnrollFake starts a fake lighthouse that answers an enrollment with st.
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
	link, err := inviteEncode(*inv)
	if err != nil {
		t.Fatal(err)
	}
	return inv, link
}

func TestJoinPreservesConcurrentConfigChanges(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.RunConfigTest = func(string) error { return nil }
	a.RunCommand = func(string, ...string) error { return nil }
	a.RunStatus = func(string) (string, error) { return "active", nil }
	a.Cfg.UpsertMembership(agentconfig.Membership{
		Key: agentconfig.MembershipKey("r", "s"), ProviderID: "r", NetworkID: "s",
		NetworkName: "other", TUN: "fn0", Service: "svc-r",
	})
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	inv, link := startEnrollFake(t, testState("p", "n", true))
	var concurrentErr error
	_, err = a.Join(context.Background(), link, JoinOptions{
		Yes: true, ExpectedControlPlane: inv.ControlPlaneFingerprint, ExpectedCA: inv.CAFingerprint,
		OnEnrolled: func(JoinPreview) {
			_, concurrentErr = agentconfig.Update(agentconfig.DefaultPath(a.Dir), func(cfg *agentconfig.Config) error {
				cfg.UpsertProvider(agentconfig.Provider{ID: "q", Name: "Bob", NetworkID: "m", NetworkName: "lab"})
				cfg.UpsertMembership(agentconfig.Membership{
					Key: agentconfig.MembershipKey("q", "m"), ProviderID: "q", NetworkID: "m",
					NetworkName: "lab", TUN: "fn2", Service: "svc-q",
				})
				cfg.Guardrails.ExpiryWarnDays = 30
				return nil
			})
		},
	})
	if err != nil {
		t.Fatalf("join failed: %v", err)
	}
	if concurrentErr != nil {
		t.Fatalf("concurrent update failed: %v", concurrentErr)
	}
	loaded, err := agentconfig.Load(agentconfig.DefaultPath(a.Dir))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := loaded.FindMembership("p", "n"); !ok {
		t.Fatal("joined membership was not persisted")
	}
	if _, ok := loaded.FindProvider("p", "n"); !ok {
		t.Fatal("joined provider was not persisted")
	}
	if _, ok := loaded.FindMembership("r", "s"); !ok {
		t.Fatal("existing membership was overwritten by join")
	}
	if _, ok := loaded.FindMembership("q", "m"); !ok {
		t.Fatal("membership added during join was overwritten")
	}
	if _, ok := loaded.FindProvider("q", "m"); !ok {
		t.Fatal("provider added during join was overwritten")
	}
	if loaded.Guardrails.ExpiryWarnDays != 30 {
		t.Fatalf("concurrent guardrail change lost: %d", loaded.Guardrails.ExpiryWarnDays)
	}
	if _, ok := a.Cfg.FindMembership("q", "m"); !ok {
		t.Fatal("joined agent snapshot did not merge the concurrent change")
	}
}

func uniqueJoinState(provider, network, prefix string) *apiv1.State {
	st := testState(provider, network, false)
	st.NetworkName = network
	st.AllowedCIDRs = []string{prefix + "::/64"}
	st.Membership.OverlayIPs = []string{prefix + "::5/128"}
	st.Lighthouses[0].OverlayIPs = []string{prefix + "::1/128"}
	return st
}

func TestConcurrentJoinsAllocateDistinctTUNs(t *testing.T) {
	dir := t.TempDir()
	a1, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	a2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	var reached int32
	barrier := make(chan struct{})
	hook := func(string) error {
		if atomic.AddInt32(&reached, 1) == 2 {
			close(barrier)
		}
		<-barrier
		return nil
	}
	for _, a := range []*Agent{a1, a2} {
		a.RunConfigTest = hook
		a.RunCommand = func(string, ...string) error { return nil }
		a.RunStatus = func(string) (string, error) { return "active", nil }
	}
	inv1, link1 := startEnrollFake(t, uniqueJoinState("p", "n1", "fd12:1111"))
	inv2, link2 := startEnrollFake(t, uniqueJoinState("p", "n2", "fd12:2222"))
	type joinOut struct {
		res *JoinResult
		err error
	}
	out := make(chan joinOut, 2)
	start := make(chan struct{})
	go func() {
		<-start
		res, err := a1.Join(context.Background(), link1, JoinOptions{
			Yes: true, ExpectedControlPlane: inv1.ControlPlaneFingerprint, ExpectedCA: inv1.CAFingerprint,
		})
		out <- joinOut{res: res, err: err}
	}()
	go func() {
		<-start
		res, err := a2.Join(context.Background(), link2, JoinOptions{
			Yes: true, ExpectedControlPlane: inv2.ControlPlaneFingerprint, ExpectedCA: inv2.CAFingerprint,
		})
		out <- joinOut{res: res, err: err}
	}()
	close(start)
	results := make([]*JoinResult, 0, 2)
	for i := 0; i < 2; i++ {
		select {
		case got := <-out:
			if got.err != nil {
				t.Fatalf("concurrent join failed: %v", got.err)
			}
			results = append(results, got.res)
		case <-time.After(10 * time.Second):
			t.Fatal("concurrent join timed out")
		}
	}
	if len(results) != 2 {
		t.Fatalf("join results = %+v", results)
	}
	resultTUNs := map[string]string{}
	for _, res := range results {
		if res.Membership.TUN == "" {
			t.Fatalf("join result has no TUN: %+v", res.Membership)
		}
		if other, ok := resultTUNs[res.Membership.TUN]; ok {
			t.Fatalf("joins %s and %s shared TUN %s", other, res.Membership.Key, res.Membership.TUN)
		}
		resultTUNs[res.Membership.TUN] = res.Membership.Key
	}
	loaded, err := agentconfig.Load(agentconfig.DefaultPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Memberships) != 2 {
		t.Fatalf("persisted memberships = %+v", loaded.Memberships)
	}
	persistedTUNs := map[string]string{}
	for _, m := range loaded.Memberships {
		if m.TUN == "" {
			t.Fatalf("persisted membership has no TUN: %+v", m)
		}
		if other, ok := persistedTUNs[m.TUN]; ok {
			t.Fatalf("memberships %s and %s share persisted TUN %s", other, m.Key, m.TUN)
		}
		persistedTUNs[m.TUN] = m.Key
		if resultTUNs[m.TUN] != m.Key {
			t.Fatalf("persisted TUN for %s = %q, join results = %v", m.Key, m.TUN, resultTUNs)
		}
		cfg, err := os.ReadFile(filepath.Join(dir, "memberships", m.Key, "config.yml"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(cfg), "dev: "+m.TUN) {
			t.Fatalf("rendered config for %s does not use TUN %s:\n%s", m.Key, m.TUN, cfg)
		}
	}
}

func TestJoinRejectsConcurrentDuplicateMembership(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.RunConfigTest = func(string) error { return nil }
	a.RunCommand = func(string, ...string) error { return nil }
	a.RunStatus = func(string) (string, error) { return "active", nil }
	inv, link := startEnrollFake(t, testState("p", "n", true))
	var concurrentErr error
	_, err = a.Join(context.Background(), link, JoinOptions{
		Yes: true, ExpectedControlPlane: inv.ControlPlaneFingerprint, ExpectedCA: inv.CAFingerprint,
		OnEnrolled: func(JoinPreview) {
			_, concurrentErr = agentconfig.Update(agentconfig.DefaultPath(a.Dir), func(cfg *agentconfig.Config) error {
				cfg.UpsertMembership(agentconfig.Membership{
					Key: agentconfig.MembershipKey("p", "n"), ProviderID: "p", NetworkID: "n", NetworkName: "family",
				})
				return nil
			})
		},
	})
	if concurrentErr != nil {
		t.Fatal(concurrentErr)
	}
	if err == nil || !strings.Contains(err.Error(), "already has a membership in Alice/family") {
		t.Fatalf("concurrent duplicate membership accepted: %v", err)
	}
}

func TestLeavePreservesConcurrentConfigChanges(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	key := agentconfig.MembershipKey("p", "n")
	if _, err := a.Keys.MembershipKey(key); err != nil {
		t.Fatal(err)
	}
	m := agentconfig.Membership{
		Key: key, ProviderID: "p", NetworkID: "n", NetworkName: "family",
		Service: InstanceName("p", "n"),
	}
	if err := os.MkdirAll(a.MembershipDir(m), 0o700); err != nil {
		t.Fatal(err)
	}
	a.Cfg.UpsertMembership(m)
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	var concurrentErr error
	a.RunCommand = func(cmd string, _ ...string) error {
		if !strings.Contains(cmd, "disable") {
			return nil
		}
		_, concurrentErr = agentconfig.Update(agentconfig.DefaultPath(a.Dir), func(cfg *agentconfig.Config) error {
			cfg.UpsertProvider(agentconfig.Provider{ID: "q", Name: "Bob", NetworkID: "m", NetworkName: "lab"})
			cfg.UpsertMembership(agentconfig.Membership{
				Key: agentconfig.MembershipKey("q", "m"), ProviderID: "q", NetworkID: "m",
				NetworkName: "lab", TUN: "fn1", Service: "svc-q",
			})
			cfg.Guardrails.ExpiryWarnDays = 21
			return nil
		})
		return nil
	}
	if err := a.Leave(context.Background(), "p", "n"); err != nil {
		t.Fatal(err)
	}
	if concurrentErr != nil {
		t.Fatal(concurrentErr)
	}
	loaded, err := agentconfig.Load(agentconfig.DefaultPath(a.Dir))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := loaded.FindMembership("p", "n"); ok {
		t.Fatal("left membership survived in config")
	}
	if _, ok := loaded.FindMembership("q", "m"); !ok {
		t.Fatal("membership added during leave was overwritten")
	}
	if _, ok := loaded.FindProvider("q", "m"); !ok {
		t.Fatal("provider added during leave was overwritten")
	}
	if loaded.Guardrails.ExpiryWarnDays != 21 {
		t.Fatalf("concurrent guardrail change lost: %d", loaded.Guardrails.ExpiryWarnDays)
	}
	if _, ok := a.Cfg.FindMembership("q", "m"); !ok {
		t.Fatal("left agent snapshot did not merge the concurrent change")
	}
}
