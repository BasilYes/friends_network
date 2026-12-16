package agent

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"runtime"
	"time"

	"github.com/basilyes/friends_network/internal/agentconfig"
	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/invite"
	"github.com/basilyes/friends_network/internal/version"
)

var errTUNTaken = errors.New("membership tun already in use")

// JoinPreview is shown before an interactive enrollment and again after the
// provider has assigned addresses and groups.
type JoinPreview struct {
	ProviderName            string
	NetworkName             string
	CAFingerprint           string
	ControlPlaneFingerprint string
	Endpoints               []string
	ExpiresAt               time.Time
	ProposedName            string
	ProposedGroups          []string
	HostName                string
	Addresses               []string
	Groups                  []string
}

// JoinOptions controls enrollment.
type JoinOptions struct {
	Yes                  bool
	ExpectedControlPlane string
	ExpectedCA           string
	Name                 string
	Confirm              func(JoinPreview) error
	// OnEnrolled, when set, is called after the provider responds and before
	// the state is applied. It lets the CLI show the assigned identity.
	OnEnrolled func(JoinPreview)
}

// JoinResult reports a completed enrollment.
type JoinResult struct {
	State      *apiv1.State
	Membership agentconfig.Membership
	Provider   agentconfig.Provider
	Endpoint   string
}

// Join redeems an invite and creates a membership.
func (a *Agent) Join(ctx context.Context, link string, opts JoinOptions) (*JoinResult, error) {
	inv, err := invite.Parse(link, time.Now())
	if err != nil {
		return nil, err
	}
	// Non-interactive enrollment must pin both trust anchors; otherwise a
	// leaked or substituted invite could enroll the device with an unexpected
	// provider.
	if opts.Yes {
		if opts.ExpectedControlPlane == "" || opts.ExpectedCA == "" {
			return nil, fmt.Errorf("non-interactive enrollment requires both --expected-cp and --expected-ca")
		}
	}
	if opts.ExpectedControlPlane != "" && opts.ExpectedControlPlane != inv.ControlPlaneFingerprint {
		return nil, fmt.Errorf("control-plane fingerprint mismatch: got %s want %s", inv.ControlPlaneFingerprint, opts.ExpectedControlPlane)
	}
	if opts.ExpectedCA != "" && opts.ExpectedCA != inv.CAFingerprint {
		return nil, fmt.Errorf("CA fingerprint mismatch: got %s want %s", inv.CAFingerprint, opts.ExpectedCA)
	}
	if !opts.Yes {
		preview := JoinPreview{ProviderName: inv.ProviderName, NetworkName: inv.NetworkName,
			CAFingerprint: inv.CAFingerprint, ControlPlaneFingerprint: inv.ControlPlaneFingerprint,
			ExpiresAt: inv.ExpiresAt, ProposedName: inv.ProposedName, ProposedGroups: inv.ProposedGroups}
		for _, ep := range inv.TransferEndpoints {
			preview.Endpoints = append(preview.Endpoints, ep.Address)
		}
		if opts.Confirm == nil {
			return nil, fmt.Errorf("interactive confirmation is required; pass --yes or an expected fingerprint")
		}
		if err := opts.Confirm(preview); err != nil {
			return nil, err
		}
	}
	if opts.Name != "" {
		inv.ProposedName = opts.Name
	}
	if err := a.reloadConfig(); err != nil {
		return nil, err
	}
	if _, ok := a.Cfg.FindMembership(inv.ProviderID, inv.NetworkID); ok {
		return nil, fmt.Errorf("this device already has a membership in %s/%s", inv.ProviderName, inv.NetworkName)
	}
	key := agentconfig.MembershipKey(inv.ProviderID, inv.NetworkID)
	pub, err := a.Keys.MembershipKey(key)
	if err != nil {
		return nil, err
	}
	deviceKey, err := a.Keys.DeviceKey()
	if err != nil {
		return nil, err
	}
	nebulaPriv, err := a.Keys.MembershipPrivateKeyBytes(key)
	if err != nil {
		return nil, err
	}
	client, err := EnrollClient(inv, deviceKey, nebulaPriv)
	if err != nil {
		return nil, err
	}
	var existing []string
	for _, m := range a.Cfg.Memberships {
		if m.State != nil {
			existing = append(existing, m.State.AllowedCIDRs...)
		}
	}
	local := LocalRoutePrefixes()
	var localStrings []string
	for _, p := range local {
		localStrings = append(localStrings, p.String())
	}
	_, state, err := client.Enroll(ctx, inv, apiv1.DeviceInfo{Name: opts.Name, OS: "linux", Arch: arch(), AgentVersion: version.Version}, pub, existing, localStrings)
	if err != nil {
		return nil, err
	}
	if err := ValidateState(state, inv.ProviderID, inv.NetworkID); err != nil {
		return nil, err
	}
	if err := a.reloadConfig(); err != nil {
		return nil, err
	}
	if conflicts := membershipConflicts(a.Cfg, state, key); len(conflicts) > 0 {
		return nil, fmt.Errorf("membership conflicts with existing configuration: %s", formatConflicts(conflicts))
	}
	if opts.OnEnrolled != nil {
		opts.OnEnrolled(JoinPreview{
			ProviderName: inv.ProviderName, NetworkName: inv.NetworkName,
			CAFingerprint: inv.CAFingerprint, ControlPlaneFingerprint: inv.ControlPlaneFingerprint,
			ExpiresAt: inv.ExpiresAt, ProposedName: inv.ProposedName, ProposedGroups: inv.ProposedGroups,
			HostName: state.Membership.HostName, Addresses: state.Membership.OverlayIPs, Groups: state.Membership.Groups,
		})
	}
	provider := agentconfig.Provider{
		ID: inv.ProviderID, Name: inv.ProviderName, NetworkID: inv.NetworkID,
		NetworkName: inv.NetworkName, ControlPlaneFingerprint: inv.ControlPlaneFingerprint,
		ControlPlanePublicKey: inv.ControlPlanePublicKey,
		CAFingerprint:         inv.CAFingerprint, TransferEndpoints: state.TransferEndpoints,
	}
	base := agentconfig.Membership{
		Key: key, ProviderID: inv.ProviderID, NetworkID: inv.NetworkID, NetworkName: inv.NetworkName,
		HostID: state.Membership.HostID, HostName: state.Membership.HostName,
		Service:          InstanceName(inv.ProviderID, inv.NetworkID),
		TransferEndpoint: client.UsedEndpoint,
		ExposureHints:    inv.ExposureHints,
	}
	var m agentconfig.Membership
	for {
		if err := a.reloadConfig(); err != nil {
			return nil, err
		}
		if _, ok := a.Cfg.FindMembership(provider.ID, provider.NetworkID); ok {
			return nil, fmt.Errorf("this device already has a membership in %s/%s", inv.ProviderName, inv.NetworkName)
		}
		if conflicts := membershipConflicts(a.Cfg, state, key); len(conflicts) > 0 {
			return nil, fmt.Errorf("membership conflicts with existing configuration: %s", formatConflicts(conflicts))
		}
		m = base
		m.TUN = a.Cfg.NextTUN()
		if err := a.Apply(ctx, provider, &m, state); err != nil {
			return nil, err
		}
		err := a.updateConfig(func(cfg *agentconfig.Config) error {
			if _, ok := cfg.FindMembership(provider.ID, provider.NetworkID); ok {
				return fmt.Errorf("this device already has a membership in %s/%s", inv.ProviderName, inv.NetworkName)
			}
			if conflicts := membershipConflicts(cfg, state, key); len(conflicts) > 0 {
				return fmt.Errorf("membership conflicts with existing configuration: %s", formatConflicts(conflicts))
			}
			for _, other := range cfg.Memberships {
				if other.Key != key && other.TUN != "" && other.TUN == m.TUN {
					return errTUNTaken
				}
			}
			cfg.UpsertProvider(provider)
			cfg.UpsertMembership(m)
			return nil
		})
		if err == nil {
			break
		}
		if errors.Is(err, errTUNTaken) {
			continue
		}
		return nil, err
	}
	return &JoinResult{State: state, Membership: m, Provider: provider, Endpoint: client.UsedEndpoint}, nil
}

func arch() string { return runtime.GOARCH }

func membershipConflicts(cfg *agentconfig.Config, state *apiv1.State, selfKey string) []Conflict {
	others := map[string][]netip.Prefix{}
	for _, m := range cfg.Memberships {
		if m.Key == selfKey || m.State == nil {
			continue
		}
		others[m.ProviderID+"/"+m.NetworkName] = ParsePrefixes(m.State.AllowedCIDRs)
	}
	return DetectConflicts(ParsePrefixes(state.AllowedCIDRs), others, LocalRoutePrefixes())
}

func formatConflicts(c []Conflict) string {
	s := ""
	for i, x := range c {
		if i > 0 {
			s += "; "
		}
		s += x.Prefix + " overlaps " + x.Owner
	}
	return s
}
