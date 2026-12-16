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
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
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
	if err := a.Save(); err != nil {
		t.Fatal(err)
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
			if err := a.Save(); err != nil {
				t.Fatal(err)
			}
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

// setupFakeState creates membership keys for provider/network on a and starts
// a transfer endpoint serving the given state revision.
func setupFakeState(t *testing.T, a *Agent, provider, network string, revision int64) (*pki.ControlPlane, *apiv1.State, string) {
	t.Helper()
	master, err := pki.NewMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	cp, err := pki.NewControlPlane("alice", master, time.Now().Add(-time.Minute), time.Now().AddDate(1, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	key := agentconfig.MembershipKey(provider, network)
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
	st := testState(provider, network, true)
	st.Revision = revision
	entry := sealStateEntry(t, cp, nebPub, devKey, st, revision)
	addr := startTransferFake(t, func(conn net.Conn) {
		serveStateResult(conn, apiv1.StateResult{OK: true, Entry: entry})
	})
	return cp, st, addr
}

func newSyncTestAgent(t *testing.T, provider, network, networkName string, initial, stateRevision int64) (*Agent, *apiv1.State, string) {
	t.Helper()
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.RunConfigTest = func(string) error { return nil }
	a.RunCommand = func(string, ...string) error { return nil }
	a.RunStatus = func(string) (string, error) { return "active", nil }
	a.RunHandshake = func(string) (bool, error) { return false, nil }
	cp, st, addr := setupFakeState(t, a, provider, network, stateRevision)
	a.Cfg.UpsertMembership(agentconfig.Membership{
		Key: agentconfig.MembershipKey(provider, network), ProviderID: provider, NetworkID: network,
		NetworkName: networkName, TUN: "fn0", Service: "svc", Revision: initial,
		OverlayIPs: append([]string{}, st.Membership.OverlayIPs...),
	})
	a.Cfg.UpsertProvider(agentconfig.Provider{
		ID: provider, Name: "Alice", NetworkID: network, NetworkName: networkName,
		ControlPlanePublicKey: cp.SigningPublicKey(),
		TransferEndpoints:     []apiv1.TransferEndpoint{{LighthouseID: "lh", Address: addr}},
	})
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	return a, st, addr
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
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}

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

func TestSyncPreservesConcurrentConfigChanges(t *testing.T) {
	a, _, addr := newSyncTestAgent(t, "p", "n", "family", 1, 2)
	var concurrentErr error
	a.RunHandshake = func(string) (bool, error) {
		_, concurrentErr = agentconfig.Update(agentconfig.DefaultPath(a.Dir), func(cfg *agentconfig.Config) error {
			cfg.UpsertProvider(agentconfig.Provider{ID: "q", Name: "Bob", NetworkID: "m", NetworkName: "lab"})
			cfg.UpsertMembership(agentconfig.Membership{
				Key: agentconfig.MembershipKey("q", "m"), ProviderID: "q", NetworkID: "m",
				NetworkName: "lab", TUN: "fn1", Service: "svc-q",
			})
			return nil
		})
		return false, nil
	}
	results := a.Sync(context.Background(), "")
	if concurrentErr != nil {
		t.Fatal(concurrentErr)
	}
	if len(results) != 1 || results[0].Error != "" || !results[0].Applied || results[0].Revision != 2 {
		t.Fatalf("sync results = %+v", results)
	}
	loaded, err := agentconfig.Load(agentconfig.DefaultPath(a.Dir))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := loaded.FindMembership("p", "n"); !ok {
		t.Fatal("processed membership was lost")
	}
	m, ok := loaded.FindMembership("p", "n")
	if !ok || m.Revision != 2 || m.TransferEndpoint != addr {
		t.Fatalf("processed membership not merged: %+v", m)
	}
	if _, ok := loaded.FindMembership("q", "m"); !ok {
		t.Fatal("membership added during the pass was overwritten")
	}
	if _, ok := loaded.FindProvider("q", "m"); !ok {
		t.Fatal("provider added during the pass was overwritten")
	}
	if _, ok := a.Cfg.FindMembership("q", "m"); !ok {
		t.Fatal("in-memory snapshot did not merge the concurrent membership")
	}
}

func TestSyncDoesNotResurrectMembershipRemovedDuringPass(t *testing.T) {
	a, _, _ := newSyncTestAgent(t, "p", "n", "family", 1, 2)
	var leaveErr error
	left := false
	a.RunHandshake = func(string) (bool, error) {
		if left {
			return false, nil
		}
		left = true
		other, err := Open(a.Dir)
		if err != nil {
			leaveErr = err
			return false, nil
		}
		other.RunCommand = func(string, ...string) error { return nil }
		leaveErr = other.Leave(context.Background(), "p", "n")
		return false, nil
	}
	results := a.Sync(context.Background(), "")
	if leaveErr != nil {
		t.Fatalf("leave during pass: %v", leaveErr)
	}
	if len(results) != 1 || results[0].Error != "" {
		t.Fatalf("sync results = %+v", results)
	}
	loaded, err := agentconfig.Load(agentconfig.DefaultPath(a.Dir))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := loaded.FindMembership("p", "n"); ok {
		t.Fatal("removed membership was resurrected on disk")
	}
	if _, ok := loaded.FindProvider("p", "n"); ok {
		t.Fatal("removed provider was resurrected on disk")
	}
	if _, ok := a.Cfg.FindMembership("p", "n"); ok {
		t.Fatal("removed membership remained in the merged snapshot")
	}
}

func TestSyncPreservesNewerRevisionDuringPass(t *testing.T) {
	a, _, addr := newSyncTestAgent(t, "p", "n", "family", 1, 2)
	var concurrentErr error
	newer := testState("p", "n", true)
	newer.Revision = 7
	newer.Membership.CertFingerprint = "newer-fp"
	newer.Membership.HostName = "newer-host"
	newer.Membership.Groups = []string{"newer"}
	a.RunHandshake = func(string) (bool, error) {
		_, concurrentErr = agentconfig.Update(agentconfig.DefaultPath(a.Dir), func(cfg *agentconfig.Config) error {
			m, ok := cfg.FindMembership("p", "n")
			if !ok {
				return errors.New("membership missing during concurrent apply")
			}
			m.Revision = 7
			m.CertFingerprint = "newer-fp"
			m.NotAfter = "2030-01-01T00:00:00Z"
			m.Groups = []string{"newer"}
			m.HostName = "newer-host"
			m.TransferEndpoint = "stale-endpoint"
			m.InstanceState = "stopped"
			stateCopy := *newer
			m.State = &stateCopy
			return nil
		})
		return false, nil
	}
	results := a.Sync(context.Background(), "")
	if concurrentErr != nil {
		t.Fatal(concurrentErr)
	}
	if len(results) != 1 || results[0].Error != "" || !results[0].Applied {
		t.Fatalf("sync results = %+v", results)
	}
	loaded, err := agentconfig.Load(agentconfig.DefaultPath(a.Dir))
	if err != nil {
		t.Fatal(err)
	}
	m, ok := loaded.FindMembership("p", "n")
	if !ok {
		t.Fatal("membership vanished")
	}
	if m.Revision != 7 || m.CertFingerprint != "newer-fp" || m.HostName != "newer-host" {
		t.Fatalf("newer revision was regressed: %+v", m)
	}
	if len(m.Groups) != 1 || m.Groups[0] != "newer" {
		t.Fatalf("newer groups were regressed: %+v", m.Groups)
	}
	if m.State == nil || m.State.Revision != 7 || m.State.Membership.CertFingerprint != "newer-fp" {
		t.Fatalf("newer state was regressed: %+v", m.State)
	}
	if m.TransferEndpoint != addr {
		t.Fatalf("observed transfer endpoint = %q, want %q", m.TransferEndpoint, addr)
	}
	if m.InstanceState != "running" {
		t.Fatalf("observed instance state = %q, want running", m.InstanceState)
	}
}

func TestSyncPicksUpMembershipAddedOnDisk(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.RunConfigTest = func(string) error { return nil }
	a.RunCommand = func(string, ...string) error { return nil }
	a.RunStatus = func(string) (string, error) { return "active", nil }
	a.RunHandshake = func(string) (bool, error) { return false, nil }
	cp, st, addr := setupFakeState(t, a, "q", "m", 3)
	if _, err := agentconfig.Update(agentconfig.DefaultPath(a.Dir), func(cfg *agentconfig.Config) error {
		cfg.UpsertProvider(agentconfig.Provider{
			ID: "q", Name: "Alice", NetworkID: "m", NetworkName: "family",
			ControlPlanePublicKey: cp.SigningPublicKey(),
			TransferEndpoints:     []apiv1.TransferEndpoint{{LighthouseID: "lh", Address: addr}},
		})
		cfg.UpsertMembership(agentconfig.Membership{
			Key: agentconfig.MembershipKey("q", "m"), ProviderID: "q", NetworkID: "m",
			NetworkName: "family", TUN: "fn0", Service: "svc", Revision: 2,
			OverlayIPs: append([]string{}, st.Membership.OverlayIPs...),
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	results := a.Sync(context.Background(), "")
	if len(results) != 1 || results[0].Key != "q-m" || results[0].Error != "" || !results[0].Applied || results[0].Revision != 3 {
		t.Fatalf("sync did not pick up the added membership: %+v", results)
	}
	loaded, err := agentconfig.Load(agentconfig.DefaultPath(a.Dir))
	if err != nil {
		t.Fatal(err)
	}
	m, ok := loaded.FindMembership("q", "m")
	if !ok {
		t.Fatal("added membership vanished")
	}
	if m.Revision != 3 || m.CertFingerprint != st.Membership.CertFingerprint {
		t.Fatalf("added membership was not reconciled: %+v", m)
	}
	p, ok := loaded.FindProvider("q", "m")
	if !ok || len(p.TransferEndpoints) != 1 || p.TransferEndpoints[0].Address != st.TransferEndpoints[0].Address {
		t.Fatalf("provider endpoints not refreshed: %+v", p)
	}
}

func TestSyncReportsConfigErrors(t *testing.T) {
	t.Run("reload", func(t *testing.T) {
		a, err := Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(agentconfig.DefaultPath(a.Dir), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		results := a.Sync(context.Background(), "")
		if len(results) != 1 || !strings.Contains(results[0].Error, "reload config") || results[0].Unreachable {
			t.Fatalf("reload error not surfaced: %+v", results)
		}
	})
	t.Run("merge", func(t *testing.T) {
		a, _, _ := newSyncTestAgent(t, "p", "n", "family", 1, 2)
		var setupErr error
		a.RunHandshake = func(string) (bool, error) {
			if err := os.Remove(filepath.Join(a.Dir, "config.lock")); err != nil {
				setupErr = err
				return false, nil
			}
			setupErr = os.Mkdir(filepath.Join(a.Dir, "config.lock"), 0o700)
			return false, nil
		}
		results := a.Sync(context.Background(), "")
		if setupErr != nil {
			t.Fatal(setupErr)
		}
		found := false
		for _, r := range results {
			if strings.Contains(r.Error, "merge config") {
				found = true
			}
		}
		if !found {
			t.Fatalf("merge error not surfaced: %+v", results)
		}
		loaded, err := agentconfig.Load(agentconfig.DefaultPath(a.Dir))
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := loaded.FindMembership("p", "n"); !ok {
			t.Fatal("failed merge damaged the previous config")
		}
	})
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
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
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
