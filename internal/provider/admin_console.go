package provider

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

// overviewCounts are the inventory counts the overview strip shows.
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
// lighthouse, no usable invite, then inventory. Actions are in-page
// anchors on the single console page.
func nextProvisioningStep(sum provisioningSummary) nextStep {
	if len(sum.Networks) == 0 {
		return nextStep{
			Kind:        stepCreateNetwork,
			Heading:     "Create your first network",
			Detail:      "A network owns its overlay prefixes, group catalog, and certificate authority.",
			ActionURL:   "#create-network",
			ActionLabel: "Create a network",
		}
	}
	for _, n := range sum.Networks {
		if sum.LighthouseSet[n.ID] == 0 {
			return nextStep{
				Kind:        stepClaimLighthouse,
				Heading:     "Claim a lighthouse for " + n.Name,
				Detail:      "Invites for " + n.Name + " are unavailable until a lighthouse is claimed.",
				ActionURL:   "#network-" + n.Name,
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
				ActionURL:   "#network-" + n.Name,
				ActionLabel: "Create an invite",
			}
		}
	}
	return nextStep{
		Kind:        stepInventory,
		Heading:     "Provisioning is complete",
		Detail:      "Hosts fetch their state through the lighthouse; review inventory below.",
		ActionURL:   "#overview",
		ActionLabel: "Review inventory",
	}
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

// navSection is one entry in the topbar's section index.
type navSection struct {
	Anchor string
	Label  string
}

// consoleData renders the single-page console: the guided next step and
// inventory counts on top, one section per network with its CAs,
// lighthouses, hosts, invites, and delete form, then audit and settings.
type consoleData struct {
	pageBase
	NextStep nextStep
	Counts   overviewCounts

	// Create-network form state and error, rendered in the create card.
	// A successful create redirects to the new network's section, so the
	// card never carries a success flash.
	FormName    string
	FormGroups  string
	CreateError string

	Networks []networkSection
	Audit    auditArea
	Settings settingsArea
}

// networkSection is one network's block on the console page.
type networkSection struct {
	Network
	State         string
	AllNetworks   []string
	CSRF          string
	CAs           []caView
	Lighthouses   []lighthouseView
	Hosts         []hostView
	Invites       []inviteRow
	UsableInvites int

	// Claim progress, from the in-memory job when one exists for this
	// network. Pending renders the poll panel; failed renders the
	// rejection with the form preserved for retry.
	ClaimJobID   string
	ClaimPending bool
	ClaimFailed  bool
	ClaimError   string

	// Form state: the claim link input and the invite form, preserved
	// while a claim runs and after a create error.
	FormLink         string
	InviteError      string
	InviteFormName   string
	InviteFormGroups string
	InviteFormDays   string

	// OneShot, when non-nil, is the held invite link's one-shot panel.
	OneShot *oneShotPanel

	// Message/Error is the section-local flash, placed by the redirect's
	// at= anchor.
	Message string
	Error   string
}

// hostView is one expandable host row in a network section.
type hostView struct {
	Host
	Status   string
	Expiring bool
}

// lighthouseView is one expandable lighthouse row in a network section.
type lighthouseView struct {
	LighthouseRecord
}

// caView is one CA row on a network section.
type caView struct {
	CARecord
	IsPredecessor bool
	StatusLabel   string
}

// oneShotPanel is the held invite link presentation, rendered once on the
// page load that created the invite.
type oneShotPanel struct {
	InviteID    string
	Link        string
	Expires     time.Time
	Fingerprint string
}

// handleConsole renders the whole console in one document.
func (s *Server) handleConsole(w http.ResponseWriter, r *http.Request) {
	data, owners, err := s.consoleData(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	placeFlash(data, owners, r.URL.Query().Get("at"))
	s.renderPage(w, http.StatusOK, pageConsole, data)
}

// consoleData composes the whole console from the existing per-area store
// queries: the provisioning summary and counts, every network with its
// CAs, lighthouses, hosts, invites, and in-flight claim, then audit and
// settings. owners maps every object anchor to the section that renders it
// so a redirect's flash can land next to its anchor.
func (s *Server) consoleData(r *http.Request) (*consoleData, map[string]*networkSection, error) {
	ctx := r.Context()
	sum, err := s.svc.provisioningState(r)
	if err != nil {
		return nil, nil, err
	}
	lighthouses, err := s.svc.store.ListLighthouses(ctx, "")
	if err != nil {
		return nil, nil, err
	}
	hosts, err := s.svc.store.ListHosts(ctx, "")
	if err != nil {
		return nil, nil, err
	}
	invites, err := s.svc.store.ListAllInvites(ctx)
	if err != nil {
		return nil, nil, err
	}
	sessions, err := s.svc.store.ListSessions(ctx)
	if err != nil {
		return nil, nil, err
	}

	now := time.Now()
	staleAfter := s.svc.Config().StaleAfter()
	data := &consoleData{pageBase: s.basePage(r, "Console", true)}
	data.ThemeControl = true
	data.NextStep = nextProvisioningStep(sum)

	// Inventory counts, from the same rows the sections render.
	data.Counts.Networks = len(sum.Networks)
	for _, n := range sum.Networks {
		data.Counts.Lighthouses += sum.LighthouseSet[n.ID]
		data.Counts.UsableInvites += sum.UsableInvites[n.ID]
	}
	for _, sess := range sessions {
		if sess.RevokedAt == nil && now.Before(sess.ExpiresAt) {
			data.Counts.LiveSessions++
		}
	}

	// Per-network listings, bucketed by NetworkID.
	lhByNet := map[string][]LighthouseRecord{}
	for _, lh := range lighthouses {
		lhByNet[lh.NetworkID] = append(lhByNet[lh.NetworkID], lh)
	}
	invByNet := map[string][]Invite{}
	for _, inv := range invites {
		invByNet[inv.NetworkID] = append(invByNet[inv.NetworkID], inv)
	}
	var allNames []string
	for _, n := range sum.Networks {
		allNames = append(allNames, n.Name)
	}

	owners := map[string]*networkSection{}
	for i := range sum.Networks {
		n := sum.Networks[i]
		sec := networkSection{Network: n, AllNetworks: allNames, CSRF: data.CSRF, InviteFormDays: "7"}
		data.Networks = append(data.Networks, sec)
		secPtr := &data.Networks[len(data.Networks)-1]
		owners["network-"+n.Name] = secPtr

		nh := 0
		for _, h := range hosts {
			if h.NetworkID != n.ID {
				continue
			}
			row := hostView{Host: h}
			switch {
			case h.RevokedAt != nil:
				row.Status = "revoked"
				data.Counts.HostsRevoked++
			case now.Sub(h.LastSeen) > staleAfter:
				row.Status = "stale"
				nh++
				data.Counts.HostsStale++
			default:
				row.Status = "active"
				nh++
				data.Counts.HostsActive++
			}
			row.Expiring = h.RevokedAt == nil && s.svc.ExpiryWarning(h.CertNotAfter)
			if row.Expiring {
				data.Counts.HostsExpiring++
			}
			owners["host-"+h.ID] = secPtr
			secPtr.Hosts = append(secPtr.Hosts, row)
		}
		for _, lh := range lhByNet[n.ID] {
			owners["lighthouse-"+lh.ID] = secPtr
			secPtr.Lighthouses = append(secPtr.Lighthouses, lighthouseView{LighthouseRecord: lh})
		}
		cas, err := s.svc.store.ListCAs(ctx, n.ID)
		if err != nil {
			return nil, nil, err
		}
		for _, ca := range cas {
			view := caView{CARecord: ca, StatusLabel: ca.Status}
			if ca.Status == CAStatusPredecessor {
				view.IsPredecessor = true
			}
			secPtr.CAs = append(secPtr.CAs, view)
		}
		for _, inv := range invByNet[n.ID] {
			row := inviteRow{Invite: inv, StatusLabel: inviteStatusLabel(inv, now)}
			row.Revocable = inv.UsedAt == nil && inv.RevokedAt == nil && inv.ExpiresAt.After(now)
			if row.Revocable {
				secPtr.UsableInvites++
			}
			owners["invite-"+inv.ID] = secPtr
			// The one-shot link is taken, not peeked: this render is the
			// single load that may show it.
			if link := s.takeInviteLink(inv.ID); link != "" {
				secPtr.OneShot = &oneShotPanel{InviteID: inv.ID, Link: link, Expires: inv.ExpiresAt,
					Fingerprint: s.svc.Provider().ControlPlaneFingerprint}
			}
			secPtr.Invites = append(secPtr.Invites, row)
		}
		switch {
		case sum.LighthouseSet[n.ID] == 0:
			secPtr.State = "needs a lighthouse"
		case sum.UsableInvites[n.ID] == 0 && nh == 0:
			secPtr.State = "ready for an invite"
		default:
			secPtr.State = "provisioned"
		}
		if job := s.claimForNetwork(n.Name); job != nil {
			secPtr.ClaimJobID = job.ID
			secPtr.FormLink = job.Link
			if job.State == claimStateFailed {
				secPtr.ClaimFailed = true
				secPtr.ClaimError = job.Err
			} else {
				secPtr.ClaimPending = true
			}
		}
	}

	// The topbar index: overview, one link per network, audit, settings.
	data.Sections = append(data.Sections, navSection{Anchor: "overview", Label: "Overview"})
	for i := range data.Networks {
		data.Sections = append(data.Sections, navSection{Anchor: "network-" + data.Networks[i].Name, Label: data.Networks[i].Name})
	}
	data.Sections = append(data.Sections,
		navSection{Anchor: "audit", Label: "Audit"},
		navSection{Anchor: "settings", Label: "Settings"})

	data.Audit, err = s.auditAreaData(r)
	if err != nil {
		return nil, nil, err
	}
	data.Settings, err = s.settingsAreaData(r)
	if err != nil {
		return nil, nil, err
	}
	return data, owners, nil
}

// placeFlash routes the redirect's flash query to the area its anchor
// targets: the owning network section for object anchors, the audit or
// settings area for those, and the overview otherwise. Browsers strip
// fragments from requests, so the at= query names the anchor the redirect
// pointed at.
func placeFlash(data *consoleData, owners map[string]*networkSection, at string) {
	if at == "" || at == "overview" {
		return // the overview area renders the page flash
	}
	msg, errMsg := data.Message, data.Error
	data.Message, data.Error = "", ""
	if sec := owners[at]; sec != nil {
		sec.Message, sec.Error = msg, errMsg
		return
	}
	switch at {
	case "audit":
		data.Audit.Message, data.Audit.Error = msg, errMsg
	case "settings":
		data.Settings.Message, data.Settings.Error = msg, errMsg
	default:
		// An unknown anchor falls back to the overview flash.
		data.Message, data.Error = msg, errMsg
	}
}

// handleNetworkCreate creates a network from the explicit form. Validation
// errors re-render the console with the submitted values instead of
// bouncing through a redirect.
func (s *Server) handleNetworkCreate(w http.ResponseWriter, r *http.Request) {
	name := formString(r, "name")
	groups := splitCSV(r.Form.Get("groups"))
	net, err := s.svc.CreateNetwork(r.Context(), name, groups)
	if err != nil {
		data, _, derr := s.consoleData(r)
		if derr != nil {
			http.Error(w, derr.Error(), http.StatusInternalServerError)
			return
		}
		data.CreateError = err.Error()
		data.FormName = name
		data.FormGroups = r.Form.Get("groups")
		s.renderPage(w, http.StatusBadRequest, pageConsole, data)
		return
	}
	redirectFlash(w, r, "network-"+net.Name, fmt.Sprintf("network %q created", net.Name), "")
}

// handleNetworkDelete deletes a network behind a typed confirmation. The
// typed value is checked server-side against the network name.
func (s *Server) handleNetworkDelete(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	ctx := r.Context()
	back := "network-" + name
	typed := formString(r, "confirm")
	if typed != name {
		redirectFlash(w, r, back, "", fmt.Sprintf("deletion requires typing the network name; %q does not match", typed))
		return
	}
	n, err := s.svc.store.GetNetworkByName(ctx, name)
	if err != nil {
		redirectFlash(w, r, "overview", "", fmt.Sprintf("network %q: %v", name, err))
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
	redirectFlash(w, r, "overview", fmt.Sprintf("network %q deleted", name), "")
}

// handleCARotate rotates the network's CA and reports the successor and the
// trust bundle.
func (s *Server) handleCARotate(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	ca, err := s.svc.RotateCA(r.Context(), name)
	if err != nil {
		redirectFlash(w, r, "network-"+name, "", err.Error())
		return
	}
	redirectFlash(w, r, "network-"+name,
		fmt.Sprintf("CA rotated to %s; the trust bundle now contains both CAs", ca.Fingerprint), "")
}

// handleCARetire retires the predecessor CA. A refusal names the hosts that
// still depend on it.
func (s *Server) handleCARetire(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := s.svc.RetireCA(r.Context(), name); err != nil {
		redirectFlash(w, r, "network-"+name, "", err.Error())
		return
	}
	redirectFlash(w, r, "network-"+name, "predecessor CA retired; the trust bundle now contains only the active CA", "")
}
