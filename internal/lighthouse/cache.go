package lighthouse

import (
	"fmt"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/pki"
)

func (c *Cache) ensure() {
	if c.Entries == nil {
		c.Entries = map[string]apiv1.HostEntry{}
	}
	if c.Invites == nil {
		c.Invites = map[string]CacheInvite{}
	}
	if c.Observations == nil {
		c.Observations = map[string]apiv1.HostObservation{}
	}
}

func (c *Cache) clone() *Cache {
	out := &Cache{Revision: c.Revision,
		Entries:      make(map[string]apiv1.HostEntry, len(c.Entries)),
		Invites:      make(map[string]CacheInvite, len(c.Invites)),
		Observations: make(map[string]apiv1.HostObservation, len(c.Observations)),
	}
	for k, v := range c.Entries {
		out.Entries[k] = v
	}
	for k, v := range c.Invites {
		out.Invites[k] = v
	}
	for k, v := range c.Observations {
		out.Observations[k] = v
	}
	return out
}

// applyUpdate validates and atomically applies one provider update to a
// binding's cache.
func (i *Instance) applyUpdate(bindingID string, up *apiv1.CacheUpdate) error {
	if up == nil {
		return fmt.Errorf("missing cache update")
	}
	if up.Mode != apiv1.CacheModeDelta && up.Mode != apiv1.CacheModeSnapshot {
		return fmt.Errorf("unknown cache update mode %q", up.Mode)
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	b := i.bindingByIDLocked(bindingID)
	if b == nil {
		return fmt.Errorf("lighthouse has no provider binding")
	}
	old := b.ensureCache()
	if up.Revision < old.Revision {
		return nil
	}
	next := old.clone()
	if up.Mode == apiv1.CacheModeSnapshot {
		next.Entries = map[string]apiv1.HostEntry{}
		next.Invites = map[string]CacheInvite{}
	}
	for _, e := range up.HostsPut {
		if err := validateEntry(b, e); err != nil {
			return err
		}
		prev, ok := next.Entries[e.DeviceKey]
		if ok {
			if e.Revision < prev.Revision {
				continue
			}
			if e.Revision == prev.Revision {
				if e.StateID != prev.StateID {
					return fmt.Errorf("conflicting equal revision %d for device %s", e.Revision, e.DeviceKey)
				}
				continue
			}
		}
		next.Entries[e.DeviceKey] = e
	}
	for _, key := range up.HostsDelete {
		delete(next.Entries, key)
	}
	now := time.Now()
	for _, inv := range up.InvitesPut {
		if inv.TokenHash == "" {
			return fmt.Errorf("empty invite hash")
		}
		if !inv.ExpiresAt.After(now) {
			continue
		}
		next.Invites[inv.TokenHash] = CacheInvite{TokenHash: inv.TokenHash, ExpiresAt: inv.ExpiresAt}
	}
	for _, hash := range up.InvitesDelete {
		delete(next.Invites, hash)
	}
	if up.Revision > next.Revision {
		next.Revision = up.Revision
	}
	b.Cache = next
	if err := SaveState(i.paths.StatePath, i.state); err != nil {
		b.Cache = old
		return err
	}
	return nil
}

func validateEntry(b *ProviderBinding, e apiv1.HostEntry) error {
	if e.DeviceKey == "" || e.HostID == "" {
		return fmt.Errorf("cache entry is missing a device key or host ID")
	}
	env := e.Envelope
	if env.ProviderID != b.ProviderID || env.NetworkID != b.NetworkID {
		return fmt.Errorf("cache entry is for a different provider or network")
	}
	if env.DeviceKey != e.DeviceKey || env.HostID != e.HostID {
		return fmt.Errorf("cache entry binding does not match its envelope")
	}
	if env.Revision != e.Revision || env.StateID != e.StateID {
		return fmt.Errorf("cache entry revision or state ID does not match its envelope")
	}
	if env.ProviderID == "" || env.NetworkID == "" || env.HostID == "" || env.DeviceKey == "" {
		return fmt.Errorf("cache entry envelope is missing required metadata")
	}
	if env.Ciphertext == "" || env.Signature == "" || env.EphemeralPublicKey == "" || env.Nonce == "" {
		return fmt.Errorf("cache entry envelope is incomplete")
	}
	if pki.StateID(env.Ciphertext) != env.StateID {
		return fmt.Errorf("cache entry state ID does not match its ciphertext")
	}
	return nil
}

func (i *Instance) lookupState(bindingID, deviceKey string) (apiv1.HostEntry, bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	b := i.bindingByIDLocked(bindingID)
	if b == nil || b.Cache == nil {
		return apiv1.HostEntry{}, false
	}
	e, ok := b.Cache.Entries[deviceKey]
	return e, ok
}

func (i *Instance) lookupInvite(bindingID, hash string, now time.Time) (CacheInvite, bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	b := i.bindingByIDLocked(bindingID)
	if b == nil || b.Cache == nil {
		return CacheInvite{}, false
	}
	inv, ok := b.Cache.Invites[hash]
	if !ok || !inv.ExpiresAt.After(now) {
		return CacheInvite{}, false
	}
	return inv, true
}

// recordObservation stores the latest observation for a host in a binding.
func (i *Instance) recordObservation(bindingID, deviceKey, hostID string, revision int64, at time.Time) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	b := i.bindingByIDLocked(bindingID)
	if b == nil {
		return fmt.Errorf("lighthouse has no provider binding")
	}
	cache := b.ensureCache()
	cache.Observations[deviceKey] = apiv1.HostObservation{
		DeviceKey: deviceKey, HostID: hostID, Revision: revision, SeenAt: at.UTC(),
	}
	return SaveState(i.paths.StatePath, i.state)
}

func (i *Instance) pendingObservations(bindingID string) []apiv1.HostObservation {
	i.mu.Lock()
	defer i.mu.Unlock()
	b := i.bindingByIDLocked(bindingID)
	if b == nil || b.Cache == nil {
		return nil
	}
	out := make([]apiv1.HostObservation, 0, len(b.Cache.Observations))
	for _, o := range b.Cache.Observations {
		out = append(out, o)
	}
	return out
}

// sweepExpiredInvites drops expired invite entries from every binding. A
// missing entry is still rejected by lookupInvite.
func (i *Instance) sweepExpiredInvites(now time.Time) {
	i.mu.Lock()
	defer i.mu.Unlock()
	changed := false
	for _, b := range i.state.Bindings {
		if b.Cache == nil {
			continue
		}
		for hash, inv := range b.Cache.Invites {
			if !inv.ExpiresAt.After(now) {
				delete(b.Cache.Invites, hash)
				changed = true
			}
		}
	}
	if changed {
		_ = SaveState(i.paths.StatePath, i.state)
	}
}
