package agent

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/agentconfig"
	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/pki"
	"github.com/basilyes/friends_network/internal/signing"
)

// sealStateEntry signs and encrypts st exactly like the provider does, so the
// agent's client can open it.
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

func TestSyncReportsMissingProviderRecord(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.Cfg.UpsertMembership(agentconfig.Membership{
		Key: "p-n", ProviderID: "p", NetworkID: "n", NetworkName: "family", Revision: 5,
	})
	results := a.Sync(context.Background(), "")
	if len(results) != 1 {
		t.Fatalf("results = %+v", results)
	}
	r := results[0]
	if r.Error != "provider configuration missing" {
		t.Fatalf("error = %q", r.Error)
	}
	if r.Unreachable || r.Applied || r.Endpoint != "" {
		t.Fatalf("missing provider was treated as a network problem: %+v", r)
	}
	if r.Revision != 5 {
		t.Fatalf("revision drifted: %+v", r)
	}
}

func TestSyncMembershipFilter(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"n1", "n2"} {
		a.Cfg.UpsertMembership(agentconfig.Membership{
			Key: agentconfig.MembershipKey("p", n), ProviderID: "p", NetworkID: n, NetworkName: n,
		})
	}
	results := a.Sync(context.Background(), "p-n1")
	if len(results) != 1 || results[0].Key != "p-n1" {
		t.Fatalf("filtered sync touched other memberships: %+v", results)
	}
	if results := a.Sync(context.Background(), "missing-key"); len(results) != 0 {
		t.Fatalf("unknown key synced something: %+v", results)
	}
}

func TestSyncErrorClassification(t *testing.T) {
	master, err := pki.NewMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	cp, err := pki.NewControlPlane("alice", master, time.Now().Add(-time.Minute), time.Now().AddDate(1, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	refusal := apiv1.APIError(apiv1.CodeNotFound, "host is revoked")
	cases := []struct {
		name        string
		reply       *apiv1.StateResult // nil: nothing listens on the endpoint
		wantUnreach bool
		wantErrPart string
	}{
		{
			name:        "typed refusal is not unreachable",
			reply:       &apiv1.StateResult{OK: false, Error: &refusal},
			wantErrPart: "not_found",
		},
		{
			name:        "dead endpoint is unreachable",
			wantUnreach: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, err := Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			key := agentconfig.MembershipKey("p", "n")
			if _, err := a.Keys.MembershipKey(key); err != nil {
				t.Fatal(err)
			}
			addr := deadLoopbackAddr(t)
			if tc.reply != nil {
				addr = startTransferFake(t, func(conn net.Conn) { serveStateResult(conn, *tc.reply) })
			}
			a.Cfg.UpsertMembership(agentconfig.Membership{
				Key: key, ProviderID: "p", NetworkID: "n", NetworkName: "family", Revision: 3,
			})
			a.Cfg.UpsertProvider(agentconfig.Provider{ID: "p", Name: "Alice", NetworkID: "n",
				ControlPlanePublicKey: cp.SigningPublicKey(),
				TransferEndpoints:     []apiv1.TransferEndpoint{{LighthouseID: "lh", Address: addr}}})
			results := a.Sync(context.Background(), "")
			if len(results) != 1 {
				t.Fatalf("results = %+v", results)
			}
			r := results[0]
			if r.Unreachable != tc.wantUnreach {
				t.Fatalf("Unreachable = %v, want %v (error %q)", r.Unreachable, tc.wantUnreach, r.Error)
			}
			if r.Error == "" {
				t.Fatal("no error reported")
			}
			if tc.wantErrPart != "" && !strings.Contains(r.Error, tc.wantErrPart) {
				t.Fatalf("error %q does not contain %q", r.Error, tc.wantErrPart)
			}
			if r.Applied || r.Endpoint != "" {
				t.Fatalf("failed sync reported progress: %+v", r)
			}
		})
	}
}

func TestSyncAppliesNewerRevision(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	master, err := pki.NewMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	cp, err := pki.NewControlPlane("alice", master, time.Now().Add(-time.Minute), time.Now().AddDate(1, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	key := agentconfig.MembershipKey("p", "n")
	pubPEM, err := a.Keys.MembershipKey(key)
	if err != nil {
		t.Fatal(err)
	}
	nebPub, err := pki.ParseNebulaPublicPEM([]byte(pubPEM))
	if err != nil {
		t.Fatal(err)
	}
	deviceKey, err := a.Keys.DeviceKey()
	if err != nil {
		t.Fatal(err)
	}
	devKey := signing.PublicKeyHeader(deviceKey.Public().(ed25519.PublicKey))
	st := testState("p", "n", true)
	entry := sealStateEntry(t, cp, nebPub, devKey, st, st.Revision)
	addr := startTransferFake(t, func(conn net.Conn) {
		serveStateResult(conn, apiv1.StateResult{OK: true, Entry: entry})
	})
	var commands []string
	a.RunConfigTest = func(string) error { return nil }
	a.RunCommand = func(cmd string, _ ...string) error {
		commands = append(commands, cmd)
		return nil
	}
	a.RunStatus = func(string) (string, error) { return "active", nil }
	a.RunHandshake = func(string) (bool, error) { return false, nil }
	a.Cfg.UpsertMembership(agentconfig.Membership{Key: key, ProviderID: "p", NetworkID: "n",
		NetworkName: "family", TUN: "fn0", Service: "svc", Revision: st.Revision - 1,
		OverlayIPs: st.Membership.OverlayIPs})
	a.Cfg.UpsertProvider(agentconfig.Provider{ID: "p", Name: "Alice", NetworkID: "n",
		ControlPlanePublicKey: cp.SigningPublicKey(),
		TransferEndpoints:     []apiv1.TransferEndpoint{{LighthouseID: "lh", Address: addr}}})

	results := a.Sync(context.Background(), "")
	if len(results) != 1 {
		t.Fatalf("results = %+v", results)
	}
	r := results[0]
	if r.Error != "" || r.Unreachable {
		t.Fatalf("sync failed: %+v", r)
	}
	if !r.Applied || r.Revision != st.Revision || r.Endpoint != addr {
		t.Fatalf("sync did not apply the newer revision: %+v", r)
	}
	m, ok := a.Cfg.FindMembership("p", "n")
	if !ok {
		t.Fatal("membership vanished")
	}
	if m.Revision != st.Revision || m.TransferEndpoint != addr {
		t.Fatalf("membership not updated: %+v", m)
	}
	if m.InstanceState != "running" {
		t.Fatalf("instance state = %q", m.InstanceState)
	}
	if len(commands) < 2 || commands[0] != "systemctl enable --now svc" || commands[1] != "systemctl reload-or-restart svc" {
		t.Fatalf("unchanged addresses should enable then reload: %v", commands)
	}
	// The endpoint list published in state refreshes the provider record.
	p, _ := a.Cfg.FindProvider("p", "n")
	if len(p.TransferEndpoints) != 1 || p.TransferEndpoints[0].Address != st.TransferEndpoints[0].Address {
		t.Fatalf("provider endpoints not refreshed: %+v", p.TransferEndpoints)
	}
	cfg, err := os.ReadFile(filepath.Join(a.MembershipDir(*m), "config.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cfg), "dev: fn0") {
		t.Fatalf("config not rendered:\n%s", cfg)
	}
}

func TestFindStateResolvesReferences(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st := testState("p", "n", true)
	a.Cfg.UpsertMembership(agentconfig.Membership{Key: "p-n", ProviderID: "p", NetworkID: "n",
		NetworkName: "family", State: st})
	a.Cfg.UpsertProvider(agentconfig.Provider{ID: "p", Name: "Alice", NetworkID: "n", NetworkName: "family"})
	for _, ref := range []string{"p-n", "n", "family", "Alice/family", "p/family"} {
		t.Run(ref, func(t *testing.T) {
			m, state, err := a.FindState(ref)
			if err != nil {
				t.Fatal(err)
			}
			if m.Key != "p-n" {
				t.Fatalf("resolved membership = %+v", m)
			}
			if state.ProviderID != "p" || state.NetworkID != "n" {
				t.Fatalf("resolved state = %+v", state)
			}
		})
	}
	if _, _, err := a.FindState("ghost"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("unknown reference resolved: %v", err)
	}
	// A membership that has not applied state yet cannot serve exposure.
	a.Cfg.UpsertMembership(agentconfig.Membership{Key: "q-m", ProviderID: "q", NetworkID: "m", NetworkName: "lab"})
	if _, _, err := a.FindState("q-m"); err == nil || !strings.Contains(err.Error(), "no applied state") {
		t.Fatalf("pending membership resolved: %v", err)
	}
}

func TestLeaveStopsInstanceService(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	key := agentconfig.MembershipKey("p", "n")
	if _, err := a.Keys.MembershipKey(key); err != nil {
		t.Fatal(err)
	}
	m := agentconfig.Membership{Key: key, ProviderID: "p", NetworkID: "n", NetworkName: "family",
		Service: InstanceName("p", "n")}
	if err := os.MkdirAll(a.MembershipDir(m), 0o700); err != nil {
		t.Fatal(err)
	}
	a.Cfg.UpsertMembership(m)
	var commands []string
	a.RunCommand = func(cmd string, _ ...string) error {
		commands = append(commands, cmd)
		return nil
	}
	if err := a.Leave(context.Background(), "p", "n"); err != nil {
		t.Fatal(err)
	}
	if len(commands) != 1 || commands[0] != "systemctl disable --now "+InstanceName("p", "n") {
		t.Fatalf("leave did not disable the instance service: %v", commands)
	}
	if _, err := os.Stat(a.MembershipDir(m)); !os.IsNotExist(err) {
		t.Fatalf("membership directory survived: %v", err)
	}
	if _, ok := a.Cfg.FindMembership("p", "n"); ok {
		t.Fatal("membership record survived")
	}
}

func TestLeaveDisableFailurePreservesMembership(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	key := agentconfig.MembershipKey("p", "n")
	if _, err := a.Keys.MembershipKey(key); err != nil {
		t.Fatal(err)
	}
	m := agentconfig.Membership{Key: key, ProviderID: "p", NetworkID: "n", NetworkName: "family",
		Service: InstanceName("p", "n")}
	dir := a.MembershipDir(m)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(dir, "config.yml")
	if err := os.WriteFile(configPath, []byte("config"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.Cfg.UpsertMembership(m)
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	var commands []string
	a.RunCommand = func(cmd string, _ ...string) error {
		commands = append(commands, cmd)
		return errors.New("disable failed")
	}
	err = a.Leave(context.Background(), "p", "n")
	if err == nil || !strings.Contains(err.Error(), "disable failed") {
		t.Fatalf("disable failure ignored: %v", err)
	}
	wantCmd := "systemctl disable --now " + InstanceName("p", "n")
	if len(commands) != 1 || commands[0] != wantCmd {
		t.Fatalf("leave commands = %v, want [%s]", commands, wantCmd)
	}
	if _, err := os.Stat(configPath); err != nil {
		t.Fatalf("membership directory removed after disable failure: %v", err)
	}
	if _, ok := a.Cfg.FindMembership("p", "n"); !ok {
		t.Fatal("membership record removed after disable failure")
	}
	reloaded, err := agentconfig.Load(agentconfig.DefaultPath(a.Dir))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reloaded.FindMembership("p", "n"); !ok {
		t.Fatal("persisted membership record removed after disable failure")
	}
}

func TestLeaveUnknownMembership(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	err = a.Leave(context.Background(), "p", "n")
	if err == nil || !strings.Contains(err.Error(), "membership p/n not found") {
		t.Fatalf("unknown membership left: %v", err)
	}
}
