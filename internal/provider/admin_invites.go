package provider

import (
	"fmt"
	"net/http"
	"time"
)

// oneShotTTL bounds how long a fresh invite link waits for its one-shot
// display before being swept. Only the token hash is persisted; the link
// itself lives in memory until first view.
const oneShotTTL = 10 * time.Minute

// inviteLinkEntry is a freshly created invite link awaiting its one-shot
// display.
type inviteLinkEntry struct {
	link      string
	createdAt time.Time
}

// holdInviteLink parks a newly created invite link for its one-shot display.
func (s *Server) holdInviteLink(id, link string) {
	s.linkMu.Lock()
	defer s.linkMu.Unlock()
	s.inviteLinks[id] = inviteLinkEntry{link: link, createdAt: s.now()}
}

// takeInviteLink returns the one-shot invite link and removes it, so a
// refresh or a later revisit can never show it again.
func (s *Server) takeInviteLink(id string) string {
	s.linkMu.Lock()
	defer s.linkMu.Unlock()
	now := s.now()
	for k, e := range s.inviteLinks {
		if now.Sub(e.createdAt) > oneShotTTL {
			delete(s.inviteLinks, k)
		}
	}
	e, ok := s.inviteLinks[id]
	if !ok {
		return ""
	}
	delete(s.inviteLinks, id)
	return e.link
}

// inviteRow is one invite on a listing.
type inviteRow struct {
	Invite
	NetworkName string
	StatusLabel string
}

// inviteStatusLabel classifies an invite for display.
func inviteStatusLabel(inv Invite, now time.Time) string {
	switch {
	case inv.RevokedAt != nil:
		return "revoked"
	case inv.UsedAt != nil:
		return "used"
	case !inv.ExpiresAt.After(now):
		return "expired"
	default:
		return "usable"
	}
}

// invitesData renders the invites page.
type invitesData struct {
	pageBase
	Invites     []inviteRow
	Networks    []Network
	Filter      string
	FormNetwork string
	FormName    string
	FormGroups  string
	FormDays    string
}

func (s *Server) handleInvites(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	networks, err := s.svc.store.ListNetworks(ctx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	names := map[string]string{}
	for _, n := range networks {
		names[n.ID] = n.Name
	}
	// The listing is global: ListAllInvites removes the old failure mode
	// where an empty network filter turned into an error redirect.
	all, err := s.svc.store.ListAllInvites(ctx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	filter := r.URL.Query().Get("network")
	filterID := ""
	for _, n := range networks {
		if n.Name == filter {
			filterID = n.ID
		}
	}
	now := time.Now()
	data := invitesData{pageBase: s.basePage(r, "Invites", true), Networks: networks, Filter: filter,
		FormNetwork: filter, FormDays: "7"}
	for _, inv := range all {
		if filter != "" && inv.NetworkID != filterID {
			continue
		}
		data.Invites = append(data.Invites, inviteRow{Invite: inv, NetworkName: names[inv.NetworkID], StatusLabel: inviteStatusLabel(inv, now)})
	}
	s.renderPage(w, http.StatusOK, pageInvites, data)
}

// handleInviteCreate creates an invite scoped to one of the existing
// networks, then redirects to the one-shot link view.
func (s *Server) handleInviteCreate(w http.ResponseWriter, r *http.Request) {
	network := formString(r, "network")
	name := formString(r, "name")
	groups := splitCSV(r.Form.Get("groups"))
	days := parseIntDefault(r.Form.Get("days"), 7)
	res, err := s.svc.CreateInvite(r.Context(), network, time.Duration(days)*24*time.Hour, name, groups, nil)
	if err != nil {
		// Re-render the listing with the error and the submitted values;
		// invite failures are actionable, not dead ends.
		if derr := s.renderInvitesFormError(w, r, network, name, r.Form.Get("groups"), err.Error()); derr != nil {
			http.Error(w, derr.Error(), http.StatusInternalServerError)
			return
		}
		return
	}
	s.holdInviteLink(res.Invite.ID, res.URL)
	http.Redirect(w, r, "/invites/"+res.Invite.ID, http.StatusSeeOther)
}

// renderInvitesFormError re-renders the invites page with a form error.
func (s *Server) renderInvitesFormError(w http.ResponseWriter, r *http.Request, network, name, groups, errMsg string) error {
	ctx := r.Context()
	networks, err := s.svc.store.ListNetworks(ctx)
	if err != nil {
		return err
	}
	all, err := s.svc.store.ListAllInvites(ctx)
	if err != nil {
		return err
	}
	names := map[string]string{}
	for _, n := range networks {
		names[n.ID] = n.Name
	}
	now := time.Now()
	data := invitesData{pageBase: s.basePage(r, "Invites", true), Networks: networks,
		FormNetwork: network, FormName: name, FormGroups: groups, FormDays: r.Form.Get("days")}
	if data.FormDays == "" {
		data.FormDays = "7"
	}
	for _, inv := range all {
		data.Invites = append(data.Invites, inviteRow{Invite: inv, NetworkName: names[inv.NetworkID], StatusLabel: inviteStatusLabel(inv, now)})
	}
	data.Error = errMsg
	s.renderPage(w, http.StatusBadRequest, pageInvites, data)
	return nil
}

// inviteViewData renders the one-shot invite confirmation view.
type inviteViewData struct {
	pageBase
	Invite      Invite
	NetworkName string
	Link        string
	StatusLabel string
	Revocable   bool
}

func (s *Server) handleInviteView(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	inv, err := s.svc.store.GetInviteByID(r.Context(), id)
	if err != nil {
		s.renderNotFound(w, r, fmt.Sprintf("There is no invite %q.", id))
		return
	}
	networkName := ""
	if n, err := s.svc.store.GetNetwork(r.Context(), inv.NetworkID); err == nil {
		networkName = n.Name
	}
	now := time.Now()
	data := inviteViewData{pageBase: s.basePage(r, "Invite "+inv.ID, true), Invite: *inv,
		NetworkName: networkName, StatusLabel: inviteStatusLabel(*inv, now),
		Revocable: inv.UsedAt == nil && inv.RevokedAt == nil && inv.ExpiresAt.After(now)}
	// The link is presented once: only its token hash is stored, so the
	// first view consumes the in-memory copy.
	data.Link = s.takeInviteLink(id)
	s.renderPage(w, http.StatusOK, pageInvite, data)
}

// handleInviteRevoke revokes an unused invite behind a confirmation step.
func (s *Server) handleInviteRevoke(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !confirmed(r) {
		redirectFlash(w, r, "/invites/"+id, "", "revocation requires confirmation; no change was made")
		return
	}
	if err := s.svc.RevokeInvite(r.Context(), id); err != nil {
		redirectFlash(w, r, "/invites/"+id, "", err.Error())
		return
	}
	redirectFlash(w, r, "/invites", "invite revoked", "")
}
