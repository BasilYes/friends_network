package provider

import (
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

// inviteRow is one invite on a network section.
type inviteRow struct {
	Invite
	StatusLabel string
	// Revocable marks unused, unexpired invites whose revocation form is
	// offered in the row's detail.
	Revocable bool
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

// handleInviteCreate creates an invite scoped to one of the existing
// networks, then lands the console at the invite's row, where the held
// link's one-shot panel is shown on that load only.
func (s *Server) handleInviteCreate(w http.ResponseWriter, r *http.Request) {
	network := formString(r, "network")
	name := formString(r, "name")
	groups := splitCSV(r.Form.Get("groups"))
	days := parseIntDefault(r.Form.Get("days"), 7)
	res, err := s.svc.CreateInvite(r.Context(), network, time.Duration(days)*24*time.Hour, name, groups, nil)
	if err != nil {
		// Re-render the console with the error in the target network's
		// invite form and the submitted values preserved; invite
		// failures are actionable, not dead ends.
		data, _, derr := s.consoleData(r)
		if derr != nil {
			http.Error(w, derr.Error(), http.StatusInternalServerError)
			return
		}
		routeInviteError(data, network, name, r.Form.Get("groups"), r.Form.Get("days"), err.Error())
		s.renderPage(w, http.StatusBadRequest, pageConsole, data)
		return
	}
	s.holdInviteLink(res.Invite.ID, res.URL)
	redirectFlash(w, r, "invite-"+res.Invite.ID, "invite created; its link is shown once in the panel below", "")
}

// routeInviteError places an invite-create error and the submitted values in
// the target network's invite form. An unknown network has no section, so
// its error lands in the overview flash.
func routeInviteError(data *consoleData, network, name, groups, days, errMsg string) {
	for i := range data.Networks {
		sec := &data.Networks[i]
		if sec.Name != network {
			continue
		}
		sec.InviteError = errMsg
		sec.InviteFormName = name
		sec.InviteFormGroups = groups
		if days != "" {
			sec.InviteFormDays = days
		}
		return
	}
	data.Error = errMsg
}

// handleInviteRevoke revokes an unused invite behind a confirmation step,
// landing back at the invite's row.
func (s *Server) handleInviteRevoke(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	anchor := "invite-" + id
	if !confirmed(r) {
		redirectFlash(w, r, anchor, "", "revocation requires confirmation; no change was made")
		return
	}
	if err := s.svc.RevokeInvite(r.Context(), id); err != nil {
		redirectFlash(w, r, anchor, "", err.Error())
		return
	}
	redirectFlash(w, r, anchor, "invite revoked", "")
}
