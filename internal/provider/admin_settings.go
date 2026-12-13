package provider

import (
	"net/http"
	"strings"
	"time"
)

// settingsData renders the provider settings page.
type settingsData struct {
	pageBase
	ProviderCreated  time.Time
	CertLifetimeDays int
	Sessions         []sessionView
}

// sessionView is one live admin session row.
type sessionView struct {
	Session
	Current bool
}

// auditWindow is the retained audit window the console shows.
const auditWindow = 200

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sessions, err := s.svc.store.ListSessions(ctx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	currentID := ""
	if c, err := r.Cookie(sessionCookie); err == nil {
		currentID = c.Value
	}
	now := time.Now()
	data := settingsData{pageBase: s.basePage(r, "Settings", true),
		ProviderCreated: s.svc.Provider().CreatedAt, CertLifetimeDays: s.svc.Config().CertLifetimeDays}
	for _, sess := range sessions {
		// Only live sessions are listed: revoked and expired rows are
		// history, not settings.
		if sess.RevokedAt != nil || !now.Before(sess.ExpiresAt) {
			continue
		}
		data.Sessions = append(data.Sessions, sessionView{Session: sess, Current: sess.ID == currentID})
	}
	s.renderPage(w, http.StatusOK, pageSettings, data)
}

// handleIdentityRotate rotates the control-plane identity behind a typed
// confirmation that names its consequences.
func (s *Server) handleIdentityRotate(w http.ResponseWriter, r *http.Request) {
	typed := formString(r, "confirm")
	if typed != "rotate" {
		redirectFlash(w, r, "/settings", "", "identity rotation requires typing the word rotate; no change was made")
		return
	}
	fp, err := s.svc.RotateControlPlane(r.Context())
	if err != nil {
		redirectFlash(w, r, "/settings", "", err.Error())
		return
	}
	redirectFlash(w, r, "/settings",
		"control-plane identity rotated to "+fp+"; unused invites are invalidated and lighthouses pinned to the old identity must be re-claimed", "")
}

// handleSessionRevoke revokes an admin session. Revoking the current
// session signs the administrator out.
func (s *Server) handleSessionRevoke(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !confirmed(r) {
		redirectFlash(w, r, "/settings", "", "session revocation requires confirmation; no change was made")
		return
	}
	if err := s.svc.store.RevokeSession(r.Context(), id); err != nil {
		redirectFlash(w, r, "/settings", "", err.Error())
		return
	}
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value == id {
		// Self-revocation: clear the cookie and sign out.
		http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	redirectFlash(w, r, "/settings", "session revoked", "")
}

// auditData renders the audit page.
type auditData struct {
	pageBase
	Entries      []Audit
	Window       int
	FilterAction string
	FilterActor  string
	HasFilters   bool
	ActiveChips  []string
}

// handleAudit lists the retained audit window with action and actor filters.
// The filters are visible on the page and narrow what is shown.
func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	entries, err := s.svc.store.ListAudit(r.Context(), auditWindow)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	filterAction := strings.TrimSpace(r.URL.Query().Get("action"))
	filterActor := strings.TrimSpace(r.URL.Query().Get("actor"))
	data := auditData{pageBase: s.basePage(r, "Audit", true), Window: auditWindow,
		FilterAction: filterAction, FilterActor: filterActor,
		HasFilters: filterAction != "" || filterActor != ""}
	if filterAction != "" {
		data.ActiveChips = append(data.ActiveChips, "action: "+filterAction)
	}
	if filterActor != "" {
		data.ActiveChips = append(data.ActiveChips, "actor: "+filterActor)
	}
	for _, a := range entries {
		if filterAction != "" && !strings.Contains(strings.ToLower(a.Action), strings.ToLower(filterAction)) {
			continue
		}
		if filterActor != "" && !strings.Contains(strings.ToLower(a.Actor), strings.ToLower(filterActor)) {
			continue
		}
		data.Entries = append(data.Entries, a)
	}
	s.renderPage(w, http.StatusOK, pageAudit, data)
}
