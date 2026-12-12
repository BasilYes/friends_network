package lighthouse

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/pki"
)

func cacheInstance(t *testing.T) (*Instance, string) {
	t.Helper()
	dir := t.TempDir()
	cfg := DefaultConfig("lh", "127.0.0.1")
	if err := cfg.Save(Layout(dir).ConfigPath); err != nil {
		t.Fatal(err)
	}
	i := &Instance{paths: Paths{StatePath: Layout(dir).StatePath}, state: &State{
		InstanceID: "lh_test",
		Provider:   &ProviderBinding{ProviderID: "pr", NetworkID: "nw"},
		Cache:      &Cache{},
	}}
	i.state.Cache.ensure()
	if err := SaveState(i.paths.StatePath, i.state); err != nil {
		t.Fatal(err)
	}
	return i, dir
}

func entry(device string, revision int64, ciphertext string) apiv1.HostEntry {
	env := apiv1.StateEnvelope{ProviderID: "pr", NetworkID: "nw", HostID: "host", DeviceKey: device,
		Revision: revision, StateID: pki.StateID(ciphertext), EphemeralPublicKey: "e", Nonce: "n",
		Ciphertext: ciphertext, Signature: "s"}
	return apiv1.HostEntry{DeviceKey: device, HostID: "host", Revision: revision, StateID: env.StateID,
		IssuedAt: time.Now(), Envelope: env}
}

func TestCacheUpdateOrderingAndConflicts(t *testing.T) {
	i, dir := cacheInstance(t)
	if err := i.applyUpdate(&apiv1.CacheUpdate{Revision: 3, Mode: apiv1.CacheModeSnapshot,
		HostsPut: []apiv1.HostEntry{entry("d1", 3, "ct1")}}); err != nil {
		t.Fatal(err)
	}
	if e, ok := i.lookupState("d1"); !ok || e.Revision != 3 {
		t.Fatal("entry not stored")
	}
	// Older revision is ignored.
	if err := i.applyUpdate(&apiv1.CacheUpdate{Revision: 2, Mode: apiv1.CacheModeDelta,
		HostsPut: []apiv1.HostEntry{entry("d1", 2, "old")}}); err != nil {
		t.Fatal(err)
	}
	if e, _ := i.lookupState("d1"); e.Revision != 3 {
		t.Fatal("older update replaced an entry")
	}
	// Equal revision with a different state ID rejects the whole update.
	err := i.applyUpdate(&apiv1.CacheUpdate{Revision: 3, Mode: apiv1.CacheModeDelta,
		HostsPut: []apiv1.HostEntry{entry("d1", 3, "different")}})
	if err == nil {
		t.Fatal("conflicting equal revision accepted")
	}
	if e, _ := i.lookupState("d1"); e.Envelope.Ciphertext != "ct1" {
		t.Fatal("conflict changed the cache")
	}
	// Malformed entry leaves the previous cache intact.
	bad := entry("d2", 4, "ct2")
	bad.Envelope.StateID = "wrong"
	if err := i.applyUpdate(&apiv1.CacheUpdate{Revision: 4, Mode: apiv1.CacheModeDelta,
		HostsPut: []apiv1.HostEntry{bad}}); err == nil {
		t.Fatal("malformed entry accepted")
	}
	if _, ok := i.lookupState("d2"); ok {
		t.Fatal("malformed entry was stored")
	}
	// Deletion removes the entry.
	if err := i.applyUpdate(&apiv1.CacheUpdate{Revision: 4, Mode: apiv1.CacheModeDelta,
		HostsDelete: []string{"d1"}}); err != nil {
		t.Fatal(err)
	}
	if _, ok := i.lookupState("d1"); ok {
		t.Fatal("deleted entry still present")
	}
	// Persisted cache survives a restart.
	if err := i.applyUpdate(&apiv1.CacheUpdate{Revision: 5, Mode: apiv1.CacheModeDelta,
		HostsPut:   []apiv1.HostEntry{entry("d3", 5, "ct3")},
		InvitesPut: []apiv1.InviteRecord{{TokenHash: "hash", ExpiresAt: time.Now().Add(time.Hour)}}}); err != nil {
		t.Fatal(err)
	}
	restarted, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := restarted.lookupState("d3"); !ok {
		t.Fatal("cache did not survive restart")
	}
	if _, ok := restarted.lookupInvite("hash", time.Now()); !ok {
		t.Fatal("invite did not survive restart")
	}
}

func TestCacheRejectsWrongBinding(t *testing.T) {
	i, _ := cacheInstance(t)
	bad := entry("d", 1, "ct")
	bad.Envelope.ProviderID = "other"
	if err := i.applyUpdate(&apiv1.CacheUpdate{Revision: 1, Mode: apiv1.CacheModeDelta,
		HostsPut: []apiv1.HostEntry{bad}}); err == nil {
		t.Fatal("entry for another provider accepted")
	}
	if _, ok := i.lookupState("d"); ok {
		t.Fatal("misbound entry stored")
	}
}

func TestRecordObservationPersists(t *testing.T) {
	i, dir := cacheInstance(t)
	now := time.Now()
	if err := i.recordObservation("dev1", "host1", 7, now); err != nil {
		t.Fatal(err)
	}

	obs := i.pendingObservations()
	if len(obs) != 1 || obs[0].DeviceKey != "dev1" || obs[0].HostID != "host1" || obs[0].Revision != 7 {
		t.Fatalf("%+v", obs)
	}
	if !obs[0].SeenAt.Equal(now.UTC()) {
		t.Fatalf("seen at %v, want %v", obs[0].SeenAt, now.UTC())
	}

	st, err := LoadState(Layout(dir).StatePath)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Cache.Observations) != 1 {
		t.Fatalf("observation not persisted: %+v", st.Cache.Observations)
	}

	// The latest observation per device wins.
	if err := i.recordObservation("dev1", "host1", 9, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	obs = i.pendingObservations()
	if len(obs) != 1 || obs[0].Revision != 9 {
		t.Fatalf("%+v", obs)
	}
}

func TestRecordObservationInitializesMissingCache(t *testing.T) {
	i := &Instance{paths: Layout(t.TempDir()), state: &State{InstanceID: "lh"}}
	if err := i.recordObservation("d", "h", 1, time.Now()); err != nil {
		t.Fatal(err)
	}
	if i.state.Cache == nil || len(i.state.Cache.Observations) != 1 {
		t.Fatalf("cache not initialized on demand: %+v", i.state.Cache)
	}
}

func TestPendingObservationsWithoutCache(t *testing.T) {
	i := &Instance{paths: Layout(t.TempDir()), state: &State{}}
	if obs := i.pendingObservations(); obs != nil {
		t.Fatalf("%+v", obs)
	}
}

func TestSweepExpiredInvites(t *testing.T) {
	i, dir := cacheInstance(t)
	i.mu.Lock()
	i.state.Cache.Invites["live"] = CacheInvite{TokenHash: "live", ExpiresAt: time.Now().Add(time.Hour)}
	i.state.Cache.Invites["stale"] = CacheInvite{TokenHash: "stale", ExpiresAt: time.Now().Add(-time.Minute)}
	i.mu.Unlock()

	// The expired invite is refused even before the sweep runs.
	if _, ok := i.lookupInvite("stale", time.Now()); ok {
		t.Fatal("expired invite served")
	}

	i.sweepExpiredInvites(time.Now())
	if _, ok := i.lookupInvite("live", time.Now()); !ok {
		t.Fatal("live invite swept")
	}
	if _, ok := i.lookupInvite("stale", time.Now()); ok {
		t.Fatal("expired invite survived the sweep")
	}
	st, err := LoadState(Layout(dir).StatePath)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Cache.Invites) != 1 {
		t.Fatalf("sweep not persisted: %+v", st.Cache.Invites)
	}

	// A missing cache is a no-op.
	i2 := &Instance{paths: Layout(t.TempDir()), state: &State{}}
	i2.sweepExpiredInvites(time.Now())
}

func TestApplyUpdateEdgeCases(t *testing.T) {
	t.Run("invite with a past expiry is skipped", func(t *testing.T) {
		i, _ := cacheInstance(t)
		err := i.applyUpdate(&apiv1.CacheUpdate{Revision: 1, Mode: apiv1.CacheModeDelta,
			InvitesPut: []apiv1.InviteRecord{{TokenHash: "late", ExpiresAt: time.Now().Add(-time.Hour)}}})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := i.lookupInvite("late", time.Now()); ok {
			t.Fatal("expired invite was published")
		}
	})

	t.Run("unknown mode", func(t *testing.T) {
		i, _ := cacheInstance(t)
		err := i.applyUpdate(&apiv1.CacheUpdate{Revision: 1, Mode: "monthly"})
		if err == nil || !strings.Contains(err.Error(), "unknown cache update mode") {
			t.Fatalf("%v", err)
		}
	})

	t.Run("missing binding", func(t *testing.T) {
		i := &Instance{paths: Layout(t.TempDir()), state: &State{Cache: &Cache{}}}
		i.state.Cache.ensure()
		err := i.applyUpdate(&apiv1.CacheUpdate{Revision: 1, Mode: apiv1.CacheModeDelta})
		if err == nil || !strings.Contains(err.Error(), "no provider binding") {
			t.Fatalf("%v", err)
		}
	})

	t.Run("empty invite hash rejected", func(t *testing.T) {
		i, _ := cacheInstance(t)
		err := i.applyUpdate(&apiv1.CacheUpdate{Revision: 1, Mode: apiv1.CacheModeDelta,
			InvitesPut: []apiv1.InviteRecord{{TokenHash: "", ExpiresAt: time.Now().Add(time.Hour)}}})
		if err == nil || !strings.Contains(err.Error(), "empty invite hash") {
			t.Fatalf("%v", err)
		}
	})

	t.Run("snapshot resets entries and invites", func(t *testing.T) {
		i, _ := cacheInstance(t)
		if err := i.applyUpdate(&apiv1.CacheUpdate{Revision: 1, Mode: apiv1.CacheModeDelta,
			HostsPut:   []apiv1.HostEntry{entry("d1", 1, "ct1")},
			InvitesPut: []apiv1.InviteRecord{{TokenHash: "h1", ExpiresAt: time.Now().Add(time.Hour)}}}); err != nil {
			t.Fatal(err)
		}
		if err := i.applyUpdate(&apiv1.CacheUpdate{Revision: 2, Mode: apiv1.CacheModeSnapshot}); err != nil {
			t.Fatal(err)
		}
		if _, ok := i.lookupState("d1"); ok {
			t.Fatal("snapshot kept an old entry")
		}
		if _, ok := i.lookupInvite("h1", time.Now()); ok {
			t.Fatal("snapshot kept an old invite")
		}
	})

	t.Run("save failure rolls back", func(t *testing.T) {
		dir := t.TempDir()
		// A regular file where the state directory should be makes every
		// save fail, regardless of the privileges the tests run under.
		blocked := filepath.Join(dir, "blocked")
		if err := os.WriteFile(blocked, []byte("occupied"), 0o600); err != nil {
			t.Fatal(err)
		}
		i := &Instance{paths: Layout(dir), state: &State{
			Provider: &ProviderBinding{ProviderID: "pr", NetworkID: "nw"}, Cache: &Cache{},
		}}
		i.state.Cache.ensure()
		i.paths.StatePath = filepath.Join(blocked, "state.json")
		err := i.applyUpdate(&apiv1.CacheUpdate{Revision: 1, Mode: apiv1.CacheModeDelta,
			HostsPut: []apiv1.HostEntry{entry("d9", 1, "ct9")}})
		if err == nil {
			t.Fatal("update applied despite the save failure")
		}
		if _, ok := i.lookupState("d9"); ok {
			t.Fatal("cache changed despite the rollback")
		}
		if i.state.Cache.Revision != 0 {
			t.Fatal("revision advanced despite the rollback")
		}
	})
}

func TestCacheConcurrentUpdatesAndReads(t *testing.T) {
	// The cache is the lighthouse's hot path: provider updates, recorded
	// observations and reader traffic all interleave here.
	i, _ := cacheInstance(t)
	const workers = 8
	rounds := 20
	var wg sync.WaitGroup
	errCh := make(chan error, workers*2)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for n := 0; n < rounds; n++ {
				rev := int64(w*1000 + n + 1)
				up := &apiv1.CacheUpdate{Revision: rev, Mode: apiv1.CacheModeDelta,
					HostsPut: []apiv1.HostEntry{entry(fmt.Sprintf("dev-%d", w), rev, fmt.Sprintf("ct-%d-%d", w, n))}}
				if err := i.applyUpdate(up); err != nil {
					errCh <- fmt.Errorf("update: %w", err)
					return
				}
			}
		}(w)
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for n := 0; n < rounds; n++ {
				if err := i.recordObservation(fmt.Sprintf("obs-%d", w), "host", int64(n), time.Now()); err != nil {
					errCh <- fmt.Errorf("observe: %w", err)
					return
				}
			}
		}(w)
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := 0; n < rounds; n++ {
				st := i.State() // a copy taken under the lock
				_ = st.InstanceID
				i.lookupState("dev-1")
				i.lookupInvite("none", time.Now())
				i.pendingObservations()
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
	// The cache is still consistent after the storm: every observed device
	// reported exactly once and at least one entry survived.
	if obs := i.pendingObservations(); len(obs) != workers {
		t.Fatalf("observations: %+v", obs)
	}
	if len(i.State().Cache.Entries) == 0 {
		t.Fatal("no entries survived the concurrent updates")
	}
}
