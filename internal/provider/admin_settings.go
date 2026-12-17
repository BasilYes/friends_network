package provider

import (
	"net/http"
	"strings"
	"time"
)

// settingsArea is the console's settings block: identity facts and the
// live-session listing.
type settingsArea struct {
	ProviderCreated  time.Time
	CertLifetimeDays int
	Sessions         []sessionView
	Message          string
	Error            string
}

// sessionView is one live admin session row.
type sessionView struct {
	Session
	Current bool
}

// auditWindow is the retained audit window the console shows.
const auditWindow = 200

// auditArea is the console's audit block with its visible filters.
type auditArea struct {
	Entries      []Audit
	Window       int
	FilterAction string
	FilterActor  string
	HasFilters   bool
	ActiveChips  []string
	Message      string
	Error        string
}

// settingsAreaData assembles the settings block: the identity facts and the
// live sessions, marking the current one.
func (s *Server) settingsAreaData(r *http.Request) (settingsArea, error) {
	sessions, err := s.svc.store.ListSessions(r.Context())
	if err != nil {
		return settingsArea{}, err
	}
	currentID := ""
	if c, cerr := r.Cookie(sessionCookie); cerr == nil {
		currentID = c.Value
	}
	now := time.Now()
	area := settingsArea{ProviderCreated: s.svc.Provider().CreatedAt, CertLifetimeDays: s.svc.Config().CertLifetimeDays}
	for _, sess := range sessions {
		// Only live sessions are listed: revoked and expired rows are
		// history, not settings.
		if sess.RevokedAt != nil || !now.Before(sess.ExpiresAt) {
			continue
		}
		area.Sessions = append(area.Sessions, sessionView{Session: sess, Current: sess.ID == currentID})
	}
	return area, nil
}

// auditAreaData assembles the retained audit window with the visible action
// and actor filters, which narrow what is shown.
func (s *Server) auditAreaData(r *http.Request) (auditArea, error) {
	entries, err := s.svc.store.ListAudit(r.Context(), auditWindow)
	if err != nil {
		return auditArea{}, err
	}
	filterAction := strings.TrimSpace(r.URL.Query().Get("action"))
	filterActor := strings.TrimSpace(r.URL.Query().Get("actor"))
	area := auditArea{Window: auditWindow, FilterAction: filterAction, FilterActor: filterActor,
		HasFilters: filterAction != "" || filterActor != ""}
	if filterAction != "" {
		area.ActiveChips = append(area.ActiveChips, "action: "+filterAction)
	}
	if filterActor != "" {
		area.ActiveChips = append(area.ActiveChips, "actor: "+filterActor)
	}
	for _, a := range entries {
		if filterAction != "" && !strings.Contains(strings.ToLower(a.Action), strings.ToLower(filterAction)) {
			continue
		}
		if filterActor != "" && !strings.Contains(strings.ToLower(a.Actor), strings.ToLower(filterActor)) {
			continue
		}
		area.Entries = append(area.Entries, a)
	}
	return area, nil
}

// handleIdentityRotate rotates the control-plane identity behind a typed
// confirmation that names its consequences.
func (s *Server) handleIdentityRotate(w http.ResponseWriter, r *http.Request) {
	typed := formString(r, "confirm")
	if typed != "rotate" {
		redirectFlash(w, r, "settings", "", "identity rotation requires typing the word rotate; no change was made")
		return
	}
	fp, err := s.svc.RotateControlPlane(r.Context())
	if err != nil {
		redirectFlash(w, r, "settings", "", err.Error())
		return
	}
	redirectFlash(w, r, "settings",
		"control-plane identity rotated to "+fp+"; unused invites are invalidated and lighthouses pinned to the old identity must be re-claimed", "")
}

// handleSessionRevoke revokes an admin session. Revoking the current
// session signs the administrator out.
func (s *Server) handleSessionRevoke(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !confirmed(r) {
		redirectFlash(w, r, "settings", "", "session revocation requires confirmation; no change was made")
		return
	}
	if err := s.svc.store.RevokeSession(r.Context(), id); err != nil {
		redirectFlash(w, r, "settings", "", err.Error())
		return
	}
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value == id {
		// Self-revocation: clear the cookie and sign out.
		http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: s.effectiveHTTPS(), SameSite: http.SameSiteStrictMode})
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	redirectFlash(w, r, "settings", "session revoked", "")
}
