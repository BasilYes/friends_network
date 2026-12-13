package provider

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
)

func TestIngestObservations(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	n, err := svc.CreateNetwork(ctx, "family", nil)
	if err != nil {
		t.Fatal(err)
	}
	tok, _ := newStoreInvite(t, svc, n.ID, time.Now().Add(time.Hour))
	st, devKey := mustEnroll(t, svc, n.ID, tok)
	hostID := st.Membership.HostID
	seen := time.Now().Add(time.Minute).Truncate(time.Second)

	t.Run("matching observation updates the host", func(t *testing.T) {
		obs := []apiv1.HostObservation{{DeviceKey: devKey, HostID: hostID, Revision: 42, SeenAt: seen}}
		if err := svc.ingestObservations(ctx, n.ID, obs); err != nil {
			t.Fatal(err)
		}
		host, err := svc.store.GetHost(ctx, hostID)
		if err != nil {
			t.Fatal(err)
		}
		if !host.LastSeen.Equal(seen) {
			t.Fatalf("last seen = %v, want %v", host.LastSeen, seen)
		}
		if host.AppliedRevision != 42 {
			t.Fatalf("applied revision = %d, want 42", host.AppliedRevision)
		}
	})

	t.Run("device key mismatch is skipped", func(t *testing.T) {
		before, err := svc.store.GetHost(ctx, hostID)
		if err != nil {
			t.Fatal(err)
		}
		obs := []apiv1.HostObservation{{DeviceKey: "not-the-device-key", HostID: hostID, Revision: 44, SeenAt: seen.Add(2 * time.Hour)}}
		if err := svc.ingestObservations(ctx, n.ID, obs); err != nil {
			t.Fatal(err)
		}
		after, err := svc.store.GetHost(ctx, hostID)
		if err != nil {
			t.Fatal(err)
		}
		if !after.LastSeen.Equal(before.LastSeen) || after.AppliedRevision != before.AppliedRevision {
			t.Fatalf("mismatched observation was applied: %+v", after)
		}
	})

	t.Run("unknown host is skipped", func(t *testing.T) {
		obs := []apiv1.HostObservation{{DeviceKey: devKey, HostID: "host_nope", Revision: 1, SeenAt: seen}}
		if err := svc.ingestObservations(ctx, n.ID, obs); err != nil {
			t.Fatalf("unknown host produced an error: %v", err)
		}
	})

	t.Run("observations from another network are skipped", func(t *testing.T) {
		other, err := svc.CreateNetwork(ctx, "friends", nil)
		if err != nil {
			t.Fatal(err)
		}
		otherTok, _ := newStoreInvite(t, svc, other.ID, time.Now().Add(time.Hour))
		otherState, otherKey := mustEnroll(t, svc, other.ID, otherTok)
		otherHostID := otherState.Membership.HostID
		before, err := svc.store.GetHost(ctx, otherHostID)
		if err != nil {
			t.Fatal(err)
		}
		obs := []apiv1.HostObservation{{DeviceKey: otherKey, HostID: otherHostID, Revision: 46, SeenAt: seen.Add(4 * time.Hour)}}
		if err := svc.ingestObservations(ctx, n.ID, obs); err != nil {
			t.Fatal(err)
		}
		after, err := svc.store.GetHost(ctx, otherHostID)
		if err != nil {
			t.Fatal(err)
		}
		if !after.LastSeen.Equal(before.LastSeen) || after.AppliedRevision != before.AppliedRevision {
			t.Fatalf("observation crossed bindings: %+v", after)
		}
	})

	t.Run("revoked hosts are skipped", func(t *testing.T) {
		if err := svc.RevokeHost(ctx, hostID); err != nil {
			t.Fatal(err)
		}
		before, err := svc.store.GetHost(ctx, hostID)
		if err != nil {
			t.Fatal(err)
		}
		obs := []apiv1.HostObservation{{DeviceKey: devKey, HostID: hostID, Revision: 45, SeenAt: seen.Add(3 * time.Hour)}}
		if err := svc.ingestObservations(ctx, n.ID, obs); err != nil {
			t.Fatal(err)
		}
		after, err := svc.store.GetHost(ctx, hostID)
		if err != nil {
			t.Fatal(err)
		}
		if !after.LastSeen.Equal(before.LastSeen) || after.AppliedRevision != before.AppliedRevision {
			t.Fatalf("observation for a revoked host was applied: %+v", after)
		}
	})
}

func TestHandleTunnelControlReplies(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	n, err := svc.CreateNetwork(ctx, "family", nil)
	if err != nil {
		t.Fatal(err)
	}
	tok, _ := newStoreInvite(t, svc, n.ID, time.Now().Add(time.Hour))
	st, devKey := mustEnroll(t, svc, n.ID, tok)
	hostID := st.Membership.HostID

	decode := func(t *testing.T, payload []byte) apiv1.ProvisionResult {
		t.Helper()
		resp, err := svc.handleTunnelControl(ctx, n.ID, payload)
		if err != nil {
			t.Fatalf("handleTunnelControl: %v", err)
		}
		var pr apiv1.ProvisionResult
		if err := json.Unmarshal(resp, &pr); err != nil {
			t.Fatal(err)
		}
		return pr
	}

	t.Run("unknown control type", func(t *testing.T) {
		payload, err := json.Marshal(apiv1.TunnelControl{Type: "mystery"})
		if err != nil {
			t.Fatal(err)
		}
		pr := decode(t, payload)
		if pr.OK {
			t.Fatal("unknown control type was accepted")
		}
		if !strings.Contains(pr.Message, "unknown control message type") {
			t.Fatalf("message = %q", pr.Message)
		}
	})

	t.Run("invalid payload", func(t *testing.T) {
		pr := decode(t, []byte("{not json"))
		if pr.OK {
			t.Fatal("invalid payload was accepted")
		}
		if !strings.Contains(pr.Message, "invalid control message") {
			t.Fatalf("message = %q", pr.Message)
		}
	})

	t.Run("observations are ingested", func(t *testing.T) {
		seen := time.Now().Truncate(time.Second)
		payload, err := json.Marshal(apiv1.TunnelControl{
			Type:     apiv1.TunnelControlObserve,
			Observed: []apiv1.HostObservation{{DeviceKey: devKey, HostID: hostID, Revision: 7, SeenAt: seen}},
		})
		if err != nil {
			t.Fatal(err)
		}
		pr := decode(t, payload)
		if !pr.OK {
			t.Fatalf("observation control failed: %+v", pr)
		}
		host, err := svc.store.GetHost(ctx, hostID)
		if err != nil {
			t.Fatal(err)
		}
		if !host.LastSeen.Equal(seen) || host.AppliedRevision != 7 {
			t.Fatalf("observation was not ingested: %+v", host)
		}
	})
}
