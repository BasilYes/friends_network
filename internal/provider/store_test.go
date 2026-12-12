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
