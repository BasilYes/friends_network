package lighthouse

import (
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
