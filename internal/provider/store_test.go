package provider

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDeleteNetworkGuard(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	n, err := svc.CreateNetwork(ctx, "family", nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	dev, err := svc.store.UpsertDevice(ctx, Device{ID: newID("dev"), ProviderID: svc.provider.ID,
		APIPubKey: "device-key", Name: "laptop", OS: "linux", Arch: "amd64", AgentVersion: "test",
		CreatedAt: now, LastSeen: now})
	if err != nil {
		t.Fatal(err)
	}
	ca, err := svc.store.GetActiveCA(ctx, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	host := Host{ID: newID("host"), NetworkID: n.ID, DeviceID: dev.ID, Name: "laptop",
		NebulaPubKey: "neb", CertPEM: "cert", CertFingerprint: "fp", CAID: ca.ID,
		CertNotBefore: now, CertNotAfter: now.Add(24 * time.Hour), CreatedAt: now, UpdatedAt: now}
	if err := svc.store.CreateHost(ctx, host); err != nil {
		t.Fatal(err)
	}

	if err := svc.store.DeleteNetwork(ctx, n.ID); err == nil || !strings.Contains(err.Error(), "hosts") {
		t.Fatalf("network with a live host was deleted: %v", err)
	}
	// The guard counts every host row, so revocation alone does not free the
	// network for deletion.
	if err := svc.store.RevokeHost(ctx, host.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.store.DeleteNetwork(ctx, n.ID); err == nil {
		t.Fatal("network with only a revoked host was deleted")
	}

	// A network with neither hosts nor CAs deletes cleanly.
	bare := Network{ID: newID("nw"), ProviderID: svc.provider.ID, Name: "bare",
		PrefixV4: "10.90.0.0/24", PrefixV6: "fd90::/64", Revision: 1, CreatedAt: now}
	if err := svc.store.CreateNetwork(ctx, bare); err != nil {
		t.Fatal(err)
	}
	if err := svc.store.DeleteNetwork(ctx, bare.ID); err != nil {
		t.Fatalf("host-free network was not deleted: %v", err)
	}
	if _, err := svc.store.GetNetwork(ctx, bare.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bare network still present: %v", err)
	}

	// A network created through Service.CreateNetwork always carries a CA row.
	// It may also have invites and lighthouses, all of which reference the
	// network and must be removed with it.
	backed, err := svc.CreateNetwork(ctx, "backed", nil)
	if err != nil {
		t.Fatal(err)
	}
	newStoreInvite(t, svc, backed.ID, now.Add(time.Hour))
	lh := LighthouseRecord{ID: newID("lh"), NetworkID: backed.ID, ProviderID: svc.provider.ID,
		IdentityPubKey: "identity", TransferAddress: "lh1.example:20000",
		NebulaIPs: []string{"10.90.0.1/32"}, Status: "ready", CreatedAt: now}
	if err := svc.store.CreateLighthouse(ctx, lh); err != nil {
		t.Fatal(err)
	}
	if err := svc.store.DeleteNetwork(ctx, backed.ID); err != nil {
		t.Fatalf("CA-backed network was not deleted: %v", err)
	}
	if _, err := svc.store.GetNetwork(ctx, backed.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("CA-backed network still present: %v", err)
	}
	if cas, err := svc.store.ListCAs(ctx, backed.ID); err != nil || len(cas) != 0 {
		t.Fatalf("CAs left behind: %v, %v", cas, err)
	}
	if invs, err := svc.store.ListInvites(ctx, backed.ID); err != nil || len(invs) != 0 {
		t.Fatalf("invites left behind: %v, %v", invs, err)
	}
	if lhs, err := svc.store.ListLighthouses(ctx, backed.ID); err != nil || len(lhs) != 0 {
		t.Fatalf("lighthouses left behind: %v, %v", lhs, err)
	}
}

func TestRevokeInviteIsNoOpOnUsedInvite(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	n, err := svc.CreateNetwork(ctx, "family", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, inv := newStoreInvite(t, svc, n.ID, time.Now().Add(time.Hour))
	ok, err := svc.store.MarkInviteUsed(ctx, inv.ID, "host_x")
	if err != nil || !ok {
		t.Fatalf("MarkInviteUsed: ok=%v err=%v", ok, err)
	}
	if err := svc.store.RevokeInvite(ctx, inv.ID); err != nil {
		t.Fatalf("revoking a used invite errored: %v", err)
	}
	got, err := svc.store.GetInviteByID(ctx, inv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.RevokedAt != nil {
		t.Fatal("used invite was revoked by the no-op path")
	}
	if got.UsedAt == nil || got.UsedByHostID != "host_x" {
		t.Fatalf("used invite was disturbed: %+v", got)
	}
}

func TestConcurrentMarkInviteUsedExactlyOneWins(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	n, err := svc.CreateNetwork(ctx, "family", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, inv := newStoreInvite(t, svc, n.ID, time.Now().Add(time.Hour))

	type attempt struct {
		ok     bool
		hostID string
		err    error
	}
	results := make(chan attempt, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		hostID := fmt.Sprintf("host_%d", i)
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := svc.store.MarkInviteUsed(ctx, inv.ID, hostID)
			results <- attempt{ok: ok, hostID: hostID, err: err}
		}()
	}
	wg.Wait()
	close(results)

	wins := 0
	winner := ""
	for a := range results {
		if a.err != nil {
			t.Errorf("MarkInviteUsed(%s): %v", a.hostID, a.err)
			continue
		}
		if a.ok {
			wins++
			winner = a.hostID
		}
	}
	if wins != 1 {
		t.Fatalf("%d racers won the invite", wins)
	}
	got, err := svc.store.GetInviteByID(ctx, inv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.UsedAt == nil || got.UsedByHostID != winner {
		t.Fatalf("invite consumed by %q, want %q", got.UsedByHostID, winner)
	}
}

func TestLighthouseRegistrationIdentity(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	n, err := svc.CreateNetwork(ctx, "family", nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	rec := LighthouseRecord{
		ID: "lh_local", InstanceID: "lh_instance", NetworkID: n.ID, ProviderID: svc.provider.ID,
		IdentityPubKey: "identity", TransferAddress: "lh.example:20000", TransferPort: 20000,
		UnderlayAddress: "lh.example:4242", UDPPort: 6001, NebulaPubKey: "neb",
		Status: "ready", CreatedAt: now,
	}
	if err := svc.store.CreateLighthouse(ctx, rec); err != nil {
		t.Fatal(err)
	}
	got, err := svc.store.GetLighthouse(ctx, rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != rec.ID || got.InstanceID != rec.InstanceID {
		t.Fatalf("round trip lost an identifier: %+v", got)
	}
	list, err := svc.store.ListLighthouses(ctx, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].InstanceID != rec.InstanceID {
		t.Fatalf("list: %+v", list)
	}
	endpoints, err := svc.store.TransferEndpoints(ctx, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(endpoints) != 1 || endpoints[0].LighthouseID != rec.InstanceID {
		t.Fatalf("wire identity is not the instance ID: %+v", endpoints)
	}
	// Two registrations for one instance are allowed across networks.
	n2, err := svc.CreateNetwork(ctx, "friends", nil)
	if err != nil {
		t.Fatal(err)
	}
	second := rec
	second.ID = "lh_local_two"
	second.NetworkID = n2.ID
	second.TransferAddress = "lh.example:20001"
	second.TransferPort = 20001
	if err := svc.store.CreateLighthouse(ctx, second); err != nil {
		t.Fatalf("second registration for one instance: %v", err)
	}
	// The same instance cannot be registered twice for one network.
	dup := second
	dup.ID = "lh_duplicate"
	dup.TransferAddress = "lh.example:20002"
	if err := svc.store.CreateLighthouse(ctx, dup); err == nil {
		t.Fatal("duplicate instance registration for one network accepted")
	}
}

func TestListAllInvites(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	now := time.Now()

	family, err := svc.CreateNetwork(ctx, "family", nil)
	if err != nil {
		t.Fatal(err)
	}
	friends, err := svc.CreateNetwork(ctx, "friends", nil)
	if err != nil {
		t.Fatal(err)
	}
	mk := func(networkID string, expires time.Time) Invite {
		return Invite{ID: newID("inv"), NetworkID: networkID, TokenHash: "hash-" + newID("tok"),
			ExpiresAt: expires, CreatedAt: now}
	}
	// Two invites in one network, one in the other. Timestamps are unix
	// seconds, so stagger them by minutes for a stable newest-first order.
	first := mk(family.ID, now.Add(time.Hour))
	first.CreatedAt = now.Add(-3 * time.Minute)
	if err := svc.store.CreateInvite(ctx, first); err != nil {
		t.Fatal(err)
	}
	second := mk(friends.ID, now.Add(2*time.Hour))
	second.CreatedAt = now.Add(-2 * time.Minute)
	if err := svc.store.CreateInvite(ctx, second); err != nil {
		t.Fatal(err)
	}
	third := mk(family.ID, now.Add(3*time.Hour))
	third.CreatedAt = now.Add(-1 * time.Minute)
	if err := svc.store.CreateInvite(ctx, third); err != nil {
		t.Fatal(err)
	}

	all, err := svc.store.ListAllInvites(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 {
		t.Fatalf("ListAllInvites returned %d invites, want 3", len(all))
	}
	seen := map[string]bool{}
	for _, inv := range all {
		seen[inv.ID] = true
	}
	for _, want := range []string{first.ID, second.ID, third.ID} {
		if !seen[want] {
			t.Errorf("invite %s missing from the global listing", want)
		}
	}
	// Newest first.
	if all[0].ID != third.ID || all[len(all)-1].ID != first.ID {
		t.Fatalf("ListAllInvites is not newest-first: %+v", all)
	}
}

func TestListSessions(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	now := time.Now()

	live := Session{ID: newID("sess"), ProviderID: svc.provider.ID, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	expired := Session{ID: newID("sess"), ProviderID: svc.provider.ID, CreatedAt: now.Add(-2 * time.Hour), ExpiresAt: now.Add(-time.Hour)}
	revoked := Session{ID: newID("sess"), ProviderID: svc.provider.ID, CreatedAt: now.Add(-time.Minute), ExpiresAt: now.Add(time.Hour)}
	for _, sess := range []Session{live, expired, revoked} {
		if err := svc.store.CreateSession(ctx, sess); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.store.RevokeSession(ctx, revoked.ID); err != nil {
		t.Fatal(err)
	}

	all, err := svc.store.ListSessions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]Session{}
	for _, sess := range all {
		byID[sess.ID] = sess
	}
	// Every row kind is returned; callers decide what "live" means.
	got, ok := byID[live.ID]
	if !ok || got.RevokedAt != nil {
		t.Fatalf("live session missing or marked: %+v", got)
	}
	got, ok = byID[expired.ID]
	if !ok {
		t.Fatal("expired session missing from ListSessions")
	}
	got, ok = byID[revoked.ID]
	if !ok || got.RevokedAt == nil {
		t.Fatalf("revoked session missing or unmarked: %+v", got)
	}
}
