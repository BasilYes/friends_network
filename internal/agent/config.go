package agent

import (
	"fmt"
	"slices"

	"github.com/basilyes/friends_network/internal/agentconfig"
	"github.com/basilyes/friends_network/internal/apiv1"
)

// reloadConfig replaces the in-memory snapshot with the latest on-disk config.
func (a *Agent) reloadConfig() error {
	cfg, err := agentconfig.Load(agentconfig.DefaultPath(a.Dir))
	if err != nil {
		return fmt.Errorf("reload config: %w", err)
	}
	a.Cfg = cfg
	return nil
}

// updateConfig reloads, mutates, and saves the config under the config lock,
// then refreshes the in-memory snapshot.
func (a *Agent) updateConfig(mutate func(*agentconfig.Config) error) error {
	cfg, err := agentconfig.Update(agentconfig.DefaultPath(a.Dir), mutate)
	if err != nil {
		return err
	}
	a.Cfg = cfg
	return nil
}

// membershipObservation carries the daemon-owned fields observed for one
// membership during a reconciliation pass. The booleans record whether the
// non-revision fields were actually observed in this pass.
type membershipObservation struct {
	membership       agentconfig.Membership
	transferEndpoint bool
	instanceState    bool
	lastHandshake    bool
}

// providerObservation carries refreshed transfer endpoints for one provider.
type providerObservation struct {
	providerID string
	networkID  string
	endpoints  []apiv1.TransferEndpoint
}

// mergeMembershipObservation merges one membership observation into the fresh
// config. A membership removed from disk is never recreated, and
// revision-bound fields never regress to an older revision.
func mergeMembershipObservation(cfg *agentconfig.Config, obs membershipObservation) {
	stored, ok := cfg.FindMembership(obs.membership.ProviderID, obs.membership.NetworkID)
	if !ok {
		return
	}
	observed := obs.membership
	if observed.Revision >= stored.Revision {
		stored.Revision = observed.Revision
		stored.CertFingerprint = observed.CertFingerprint
		stored.NotAfter = observed.NotAfter
		stored.Groups = slices.Clone(observed.Groups)
		stored.OverlayIPs = slices.Clone(observed.OverlayIPs)
		stored.HostID = observed.HostID
		stored.HostName = observed.HostName
		stored.NetworkName = observed.NetworkName
		stored.State = cloneState(observed.State)
	}
	if obs.transferEndpoint {
		stored.TransferEndpoint = observed.TransferEndpoint
	}
	if obs.instanceState {
		stored.InstanceState = observed.InstanceState
	}
	if obs.lastHandshake {
		stored.LastHandshake = observed.LastHandshake
	}
}

func mergeProviderObservation(cfg *agentconfig.Config, obs providerObservation) {
	p, ok := cfg.FindProvider(obs.providerID, obs.networkID)
	if !ok {
		return
	}
	p.TransferEndpoints = slices.Clone(obs.endpoints)
}

// MergeMembership merges one membership's applied observations into the latest
// on-disk config under the config lock. A membership removed from disk is not
// recreated, and a newer stored revision is never replaced by an older one.
func (a *Agent) MergeMembership(observed agentconfig.Membership) error {
	obs := membershipObservation{membership: observed}
	if err := a.updateConfig(func(cfg *agentconfig.Config) error {
		mergeMembershipObservation(cfg, obs)
		return nil
	}); err != nil {
		return fmt.Errorf("merge membership: %w", err)
	}
	return nil
}

func cloneState(st *apiv1.State) *apiv1.State {
	if st == nil {
		return nil
	}
	out := *st
	out.AllowedCIDRs = slices.Clone(st.AllowedCIDRs)
	out.GroupsCatalog = slices.Clone(st.GroupsCatalog)
	out.Hosts = slices.Clone(st.Hosts)
	out.Membership.OverlayIPs = slices.Clone(st.Membership.OverlayIPs)
	out.Membership.Groups = slices.Clone(st.Membership.Groups)
	out.Membership.CABundlePEM = slices.Clone(st.Membership.CABundlePEM)
	out.Membership.Blocklist = slices.Clone(st.Membership.Blocklist)
	out.Lighthouses = make([]apiv1.Lighthouse, len(st.Lighthouses))
	for i, lh := range st.Lighthouses {
		lh.OverlayIPs = slices.Clone(lh.OverlayIPs)
		lh.Groups = slices.Clone(lh.Groups)
		out.Lighthouses[i] = lh
	}
	out.TransferEndpoints = slices.Clone(st.TransferEndpoints)
	return &out
}
