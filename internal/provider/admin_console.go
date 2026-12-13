package provider

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

// overviewCounts are the inventory counts the overview shows.
type overviewCounts struct {
	Networks      int
	Lighthouses   int
	HostsActive   int
	HostsStale    int
	HostsRevoked  int
	HostsExpiring int
	UsableInvites int
	LiveSessions  int
}

// nextStep is the overview's guided provisioning step.
type nextStep struct {
	Kind        string
	Heading     string
	Detail      string
	ActionURL   string
	ActionLabel string
}

// Guided-step kinds, in provisioning order.
const (
	stepCreateNetwork   = "create-network"
	stepClaimLighthouse = "claim-lighthouse"
	stepCreateInvite    = "create-invite"
	stepInventory       = "inventory"
)

// provisioningSummary is the per-network provisioning state the overview's
// next step is derived from.
type provisioningSummary struct {
	Networks      []Network
	LighthouseSet map[string]int
	UsableInvites map[string]int
}

// nextProvisioningStep derives the first unfinished provisioning step from
// the current state. The chain is a rule about system state: no network, no
// lighthouse, no usable invite, then inventory.
func nextProvisioningStep(sum provisioningSummary) nextStep {
	if len(sum.Networks) == 0 {
		return nextStep{
			Kind:        stepCreateNetwork,
			Heading:     "Create your first network",
			Detail:      "A network owns its overlay prefixes, group catalog, and certificate authority.",
			ActionURL:   "/networks",
			ActionLabel: "Create a network",
		}
	}
	for _, n := range sum.Networks {
		if sum.LighthouseSet[n.ID] == 0 {
			return nextStep{
				Kind:        stepClaimLighthouse,
				Heading:     "Claim a lighthouse for " + n.Name,
				Detail:      "Invites for " + n.Name + " are unavailable until a lighthouse is claimed.",
				ActionURL:   "/lighthouses",
				ActionLabel: "Claim a lighthouse",
			}
		}
	}
	for _, n := range sum.Networks {
		if sum.UsableInvites[n.ID] == 0 {
			return nextStep{
				Kind:        stepCreateInvite,
				Heading:     "Create an invite for " + n.Name,
				Detail:      "An invite enrolls one device; its link is shown once at creation.",
				ActionURL:   "/invites",
				ActionLabel: "Create an invite",
			}
		}
	}
	return nextStep{
		Kind:        stepInventory,
		Heading:     "Provisioning is complete",
		Detail:      "Hosts fetch their state through the lighthouse; review inventory below.",
		ActionURL:   "/hosts",
		ActionLabel: "View hosts",
	}
}

// networkSummary is one network row on the overview.
type networkSummary struct {
	Name          string
	Hosts         int
	Lighthouses   int
	UsableInvites int
	Badges        string
}

// overviewData renders the overview page.
type overviewData struct {
	pageBase
	NextStep nextStep
	Counts   overviewCounts
	Networks []networkSummary
}

// provisioningState reads the store state the overview summarizes.
func (s *Service) provisioningState(r *http.Request) (provisioningSummary, error) {
	ctx := r.Context()
	networks, err := s.store.ListNetworks(ctx)
	if err != nil {
		return provisioningSummary{}, err
	}
	lighthouses, err := s.store.ListLighthouses(ctx, "")
	if err != nil {
		return provisioningSummary{}, err
	}
	invites, err := s.store.ListAllInvites(ctx)
	if err != nil {
		return provisioningSummary{}, err
	}
	now := time.Now()
	sum := provisioningSummary{Networks: networks, LighthouseSet: map[string]int{}, UsableInvites: map[string]int{}}
	for _, lh := range lighthouses {
		sum.LighthouseSet[lh.NetworkID]++
	}
	for _, inv := range invites {
		if inv.UsedAt == nil && inv.RevokedAt == nil && inv.ExpiresAt.After(now) {
			sum.UsableInvites[inv.NetworkID]++
		}
	}
	return sum, nil
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sum, err := s.svc.provisioningState(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	statuses, err := s.svc.HostStatuses(ctx, "")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	sessions, err := s.svc.store.ListSessions(ctx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	lighthouseCount := 0
	for _, n := range sum.Networks {
		lighthouseCount += sum.LighthouseSet[n.ID]
	}

	data := overviewData{pageBase: s.basePage(r, "Overview", true)}
	data.NextStep = nextProvisioningStep(sum)
	data.Counts.Networks = len(sum.Networks)
	data.Counts.Lighthouses = lighthouseCount
	data.Counts.UsableInvites = 0
	for _, n := range sum.Networks {
		data.Counts.UsableInvites += sum.UsableInvites[n.ID]
	}
	now := time.Now()
	for _, st := range statuses {
		switch {
		case st.RevokedAt != nil:
			data.Counts.HostsRevoked++
		case st.Stale:
			data.Counts.HostsStale++
			if s.svc.ExpiryWarning(st.CertNotAfter) {
				data.Counts.HostsExpiring++
			}
		default:
			data.Counts.HostsActive++
			if s.svc.ExpiryWarning(st.CertNotAfter) {
				data.Counts.HostsExpiring++
			}
		}
	}
	for _, sess := range sessions {
		if sess.RevokedAt == nil && now.Before(sess.ExpiresAt) {
			data.Counts.LiveSessions++
		}
	}
	for _, n := range sum.Networks {
		row := networkSummary{Name: n.Name, Lighthouses: sum.LighthouseSet[n.ID], UsableInvites: sum.UsableInvites[n.ID]}
		for _, st := range statuses {
			if st.NetworkID == n.ID && st.RevokedAt == nil {
				row.Hosts++
			}
		}
		switch {
		case row.Lighthouses == 0:
			row.Badges = "needs a lighthouse"
		case row.UsableInvites == 0 && row.Hosts == 0:
			row.Badges = "ready for an invite"
		default:
			row.Badges = "provisioned"
		}
		data.Networks = append(data.Networks, row)
	}
	s.renderPage(w, http.StatusOK, pageOverview, data)
}

// networkRow is one network on the networks list.
type networkRow struct {
	Network
	HostCount       int
	LighthouseCount int
}

// networksData renders the networks page.
type networksData struct {
	pageBase
	Networks   []networkRow
	FormName   string
	FormGroups string
}

func (s *Server) handleNetworks(w http.ResponseWriter, r *http.Request) {
	data, err := s.networksPageData(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.renderPage(w, http.StatusOK, pageNetworks, data)
}

// networksPageData assembles the networks list with per-network counts.
func (s *Server) networksPageData(r *http.Request) (*networksData, error) {
	ctx := r.Context()
	networks, err := s.svc.store.ListNetworks(ctx)
	if err != nil {
		return nil, err
	}
	hosts, err := s.svc.store.ListHosts(ctx, "")
	if err != nil {
		return nil, err
	}
	lighthouses, err := s.svc.store.ListLighthouses(ctx, "")
	if err != nil {
		return nil, err
	}
	data := &networksData{pageBase: s.basePage(r, "Networks", true)}
	for _, n := range networks {
		row := networkRow{Network: n}
		for _, h := range hosts {
			if h.NetworkID == n.ID {
				row.HostCount++
			}
		}
		for _, lh := range lighthouses {
			if lh.NetworkID == n.ID {
				row.LighthouseCount++
			}
		}
		data.Networks = append(data.Networks, row)
	}
	return data, nil
}

// handleNetworkCreate creates a network from the explicit form. Validation
// errors re-render the page with the submitted values instead of bouncing
// through a redirect.
func (s *Server) handleNetworkCreate(w http.ResponseWriter, r *http.Request) {
	name := formString(r, "name")
	groups := splitCSV(r.Form.Get("groups"))
	if _, err := s.svc.CreateNetwork(r.Context(), name, groups); err != nil {
		data, derr := s.networksPageData(r)
		if derr != nil {
			http.Error(w, derr.Error(), http.StatusInternalServerError)
			return
		}
		data.Error = err.Error()
		data.FormName = name
		data.FormGroups = r.Form.Get("groups")
		s.renderPage(w, http.StatusBadRequest, pageNetworks, data)
		return
	}
	redirectFlash(w, r, "/networks", fmt.Sprintf("network %q created", name), "")
}

// caView is one CA row on the network page.
type caView struct {
	CARecord
	IsPredecessor bool
	StatusLabel   string
}

// networkHostRow is one host row on the network page.
type networkHostRow struct {
	Host
	Status   string
	Expiring bool
}

// networkData renders the network detail page.
type networkData struct {
	pageBase
	Network       Network
	CAs           []caView
	Lighthouses   []LighthouseRecord
	Hosts         []networkHostRow
	Invites       []inviteRow
	UsableInvites int
}

func (s *Server) handleNetworkDetail(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	ctx := r.Context()
	n, err := s.svc.store.GetNetworkByName(ctx, name)
	if err != nil {
		s.renderNotFound(w, r, fmt.Sprintf("There is no network named %q.", name))
		return
	}
	cas, err := s.svc.store.ListCAs(ctx, n.ID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	lighthouses, err := s.svc.store.ListLighthouses(ctx, n.ID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	hosts, err := s.svc.store.ListHosts(ctx, n.ID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	invites, err := s.svc.store.ListInvites(ctx, n.ID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	data := networkData{pageBase: s.basePage(r, "Network "+n.Name, true), Network: *n}
	for _, ca := range cas {
		view := caView{CARecord: ca, StatusLabel: ca.Status}
		if ca.Status == CAStatusPredecessor {
			view.IsPredecessor = true
		}
		data.CAs = append(data.CAs, view)
	}
	data.Lighthouses = lighthouses
	now := time.Now()
	for _, h := range hosts {
		row := networkHostRow{Host: h}
		switch {
		case h.RevokedAt != nil:
			row.Status = "revoked"
		case now.Sub(h.LastSeen) > s.svc.Config().StaleAfter():
			row.Status = "stale"
		default:
			row.Status = "active"
		}
		row.Expiring = h.RevokedAt == nil && s.svc.ExpiryWarning(h.CertNotAfter)
		data.Hosts = append(data.Hosts, row)
	}
	for _, inv := range invites {
		data.Invites = append(data.Invites, inviteRow{Invite: inv, StatusLabel: inviteStatusLabel(inv, now)})
		if inv.UsedAt == nil && inv.RevokedAt == nil && inv.ExpiresAt.After(now) {
			data.UsableInvites++
		}
	}
	s.renderPage(w, http.StatusOK, pageNetwork, data)
}

// handleNetworkDelete deletes a network behind a typed confirmation. The
// typed value is checked server-side against the network name.
func (s *Server) handleNetworkDelete(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	ctx := r.Context()
	back := "/networks/" + name
	typed := formString(r, "confirm")
	if typed != name {
		redirectFlash(w, r, back, "", fmt.Sprintf("deletion requires typing the network name; %q does not match", typed))
		return
	}
	n, err := s.svc.store.GetNetworkByName(ctx, name)
	if err != nil {
		redirectFlash(w, r, "/networks", "", fmt.Sprintf("network %q: %v", name, err))
		return
	}
	if err := s.svc.store.DeleteNetwork(ctx, n.ID); err != nil {
		// Name the hosts that block the deletion.
		detail := err.Error()
		if hosts, herr := s.svc.store.ListHosts(ctx, n.ID); herr == nil {
			var names []string
			for _, h := range hosts {
				names = append(names, h.Name)
			}
			if len(names) > 0 {
				detail = fmt.Sprintf("%s (hosts: %s)", detail, strings.Join(names, ", "))
			}
		}
		redirectFlash(w, r, back, "", detail)
		return
	}
	_ = s.svc.store.Audit(ctx, "admin", "network.delete", n.ID, nil)
	redirectFlash(w, r, "/networks", fmt.Sprintf("network %q deleted", name), "")
}

// handleCARotate rotates the network's CA and reports the successor and the
// trust bundle.
func (s *Server) handleCARotate(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	ca, err := s.svc.RotateCA(r.Context(), name)
	if err != nil {
		redirectFlash(w, r, "/networks/"+name, "", err.Error())
		return
	}
	redirectFlash(w, r, "/networks/"+name,
		fmt.Sprintf("CA rotated to %s; the trust bundle now contains both CAs", ca.Fingerprint), "")
}

// handleCARetire retires the predecessor CA. A refusal names the hosts that
// still depend on it.
func (s *Server) handleCARetire(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := s.svc.RetireCA(r.Context(), name); err != nil {
		redirectFlash(w, r, "/networks/"+name, "", err.Error())
		return
	}
	redirectFlash(w, r, "/networks/"+name, "predecessor CA retired; the trust bundle now contains only the active CA", "")
}
