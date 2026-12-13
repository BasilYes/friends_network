package provider

import (
	"bytes"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/basilyes/friends_network/internal/auth"
	"github.com/basilyes/friends_network/internal/ids"
	"github.com/basilyes/friends_network/internal/provider/admin"
)

const sessionCookie = "friendsnet_session"

// Console page names. Each maps to one embedded template file.
const (
	pageLogin       = "login"
	pageOverview    = "overview"
	pageNetworks    = "networks"
	pageNetwork     = "network"
	pageHosts       = "hosts"
	pageHost        = "host"
	pageLighthouses = "lighthouses"
	pageLighthouse  = "lighthouse"
	pageClaim       = "claim"
	pageInvites     = "invites"
	pageInvite      = "invite"
	pageSettings    = "settings"
	pageAudit       = "audit"
	pageNotFound    = "notfound"
)

// adminRoutes registers the console's route table on mux. The console is the
// only listener the provider owns, and it binds loopback only.
func (s *Server) adminRoutes(mux *http.ServeMux) {
	// Public: sign-in and the self-contained console assets.
	mux.HandleFunc("GET /login", s.handleLogin)
	mux.HandleFunc("POST /login", s.handleLogin)
	mux.HandleFunc("GET /assets/{file}", s.handleAsset)

	// Authenticated console. guard enforces the session plus the origin and
	// request-token checks on every state-changing route.
	mux.HandleFunc("POST /logout", s.guard(s.handleLogout))
	mux.HandleFunc("GET /{$}", s.guard(s.handleOverview))
	mux.HandleFunc("GET /", s.guard(s.handleNotFound))
	mux.HandleFunc("GET /networks", s.guard(s.handleNetworks))
	mux.HandleFunc("POST /networks", s.guard(s.handleNetworkCreate))
	mux.HandleFunc("GET /networks/{name}", s.guard(s.handleNetworkDetail))
	mux.HandleFunc("POST /networks/{name}/delete", s.guard(s.handleNetworkDelete))
	mux.HandleFunc("POST /networks/{name}/ca/rotate", s.guard(s.handleCARotate))
	mux.HandleFunc("POST /networks/{name}/ca/retire", s.guard(s.handleCARetire))
	mux.HandleFunc("GET /lighthouses", s.guard(s.handleLighthouses))
	mux.HandleFunc("POST /lighthouses/claim", s.guard(s.handleLighthouseClaimStart))
	mux.HandleFunc("GET /lighthouses/claim/{job}", s.guard(s.handleClaimProgress))
	mux.HandleFunc("GET /lighthouses/{id}", s.guard(s.handleLighthouseDetail))
	mux.HandleFunc("POST /lighthouses/{id}/revoke", s.guard(s.handleLighthouseRevoke))
	mux.HandleFunc("GET /hosts", s.guard(s.handleHosts))
	mux.HandleFunc("GET /hosts/{id}", s.guard(s.handleHostDetail))
	mux.HandleFunc("POST /hosts/{id}/groups", s.guard(s.handleHostGroups))
	mux.HandleFunc("POST /hosts/{id}/revoke", s.guard(s.handleHostRevoke))
	mux.HandleFunc("GET /invites", s.guard(s.handleInvites))
	mux.HandleFunc("POST /invites", s.guard(s.handleInviteCreate))
	mux.HandleFunc("GET /invites/{id}", s.guard(s.handleInviteView))
	mux.HandleFunc("POST /invites/{id}/revoke", s.guard(s.handleInviteRevoke))
	mux.HandleFunc("GET /settings", s.guard(s.handleSettings))
	mux.HandleFunc("POST /settings/identity/rotate", s.guard(s.handleIdentityRotate))
	mux.HandleFunc("POST /settings/sessions/{id}/revoke", s.guard(s.handleSessionRevoke))
	mux.HandleFunc("GET /audit", s.guard(s.handleAudit))
}

// guard wraps a console handler with the session requirement and, for
// state-changing requests, the origin and session-bound token checks.
func (s *Server) guard(next http.HandlerFunc) http.HandlerFunc {
	return s.requireAdmin(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if !s.checkOrigin(w, r) {
				return
			}
			if !s.checkCSRF(w, r) {
				return
			}
		}
		next(w, r)
	})
}

// requireAdmin redirects requests without a live admin session to sign-in.
func (s *Server) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err != nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		if _, err := s.svc.store.GetSession(r.Context(), c.Value); err != nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		next(w, r)
	}
}

// pageBase carries the fields every layout render needs.
type pageBase struct {
	Title        string
	ProviderName string
	Fingerprint  string
	CSRF         string
	Message      string
	Error        string
	Nav          bool
	// Refresh, when non-zero, adds a meta refresh of that many seconds.
	Refresh int
}

// basePage assembles the shared layout fields: the session-bound request
// token and the message=/error= flash query contract.
func (s *Server) basePage(r *http.Request, title string, nav bool) pageBase {
	b := pageBase{
		Title:        title,
		ProviderName: s.svc.Provider().Name,
		Fingerprint:  s.svc.Provider().ControlPlaneFingerprint,
		Message:      r.URL.Query().Get("message"),
		Error:        r.URL.Query().Get("error"),
		Nav:          nav,
	}
	if c, err := r.Cookie(sessionCookie); err == nil {
		b.CSRF = s.csrfToken(c.Value)
	}
	return b
}

// loginData renders the sign-in page.
type loginData struct {
	pageBase
}

// notFoundData renders the shared not-found page.
type notFoundData struct {
	pageBase
	ErrorText string
	Path      string
}

// renderPage writes a console page. Rendering is buffered so a template
// failure answers 500 without a partially written page.
func (s *Server) renderPage(w http.ResponseWriter, status int, page string, data any) {
	t, ok := s.pages[page]
	if !ok {
		http.Error(w, "unknown console page", http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, data); err != nil {
		http.Error(w, "template rendering failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

// renderNotFound answers with the shared not-found page.
func (s *Server) renderNotFound(w http.ResponseWriter, r *http.Request, msg string) {
	data := notFoundData{pageBase: s.basePage(r, "Not found", true), ErrorText: msg, Path: r.URL.Path}
	s.renderPage(w, http.StatusNotFound, pageNotFound, data)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		s.renderPage(w, http.StatusOK, pageLogin, loginData{pageBase: s.basePage(r, "Sign in", false)})
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// No session exists yet, so the request-token check cannot apply. The
	// origin check still rejects cross-site posts, and sign-in is rate
	// limited.
	if !s.checkOrigin(w, r) {
		return
	}
	ip := r.RemoteAddr
	if h, _, err := splitHostPort(r.RemoteAddr); err == nil {
		ip = h
	}
	if !s.lim.allow("login:"+ip, 10, time.Minute) {
		http.Error(w, "too many login attempts", http.StatusTooManyRequests)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	password := r.Form.Get("password")
	code := r.Form.Get("totp")
	rec := s.svc.provider
	ok := auth.VerifyPassword(rec.AdminPasswordHash, password) && auth.ValidateTOTP(rec.AdminTOTPSecret, code, time.Now())
	if !ok {
		_ = s.svc.store.Audit(r.Context(), "admin", "admin.login", s.svc.provider.ID, map[string]any{"result": "denied", "ip": ip})
		d := loginData{pageBase: s.basePage(r, "Sign in", false)}
		d.Error = "invalid password or code"
		s.renderPage(w, http.StatusUnauthorized, pageLogin, d)
		return
	}
	id := ids.New("sess")
	now := time.Now()
	if err := s.svc.store.CreateSession(r.Context(), Session{ID: id, ProviderID: rec.ID, CreatedAt: now, ExpiresAt: now.Add(12 * time.Hour)}); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: id, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
	_ = s.svc.store.Audit(r.Context(), "admin", "admin.login", rec.ID, map[string]any{"result": "ok", "ip": ip})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		_ = s.svc.store.RevokeSession(r.Context(), c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// handleNotFound answers unknown console paths with the shared page.
func (s *Server) handleNotFound(w http.ResponseWriter, r *http.Request) {
	s.renderNotFound(w, r, "There is no console page at this address.")
}

// handleAsset serves the console's embedded static files. The console must
// render without internet access, so every asset is served from here.
func (s *Server) handleAsset(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	var contentType string
	switch name {
	case "admin.css":
		contentType = "text/css; charset=utf-8"
	case "admin.js":
		contentType = "text/javascript; charset=utf-8"
	default:
		http.NotFound(w, r)
		return
	}
	b, err := fs.ReadFile(admin.FS(), name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(b)
}

// redirectFlash sends a 303 to path carrying the message=/error= flash
// query parameters, preserving the console's existing flash contract.
func redirectFlash(w http.ResponseWriter, r *http.Request, path, message, errMsg string) {
	q := url.Values{}
	if message != "" {
		q.Set("message", message)
	}
	if errMsg != "" {
		q.Set("error", errMsg)
	}
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	http.Redirect(w, r, path, http.StatusSeeOther)
}

// formString returns a trimmed form value. The guard has already parsed
// state-changing request bodies.
func formString(r *http.Request, key string) string {
	return strings.TrimSpace(r.Form.Get(key))
}

// confirmed reports whether a confirmation form carried its expected hidden
// value. Unconfirmed destructive requests must not mutate state.
func confirmed(r *http.Request) bool { return r.Form.Get("confirm") == "revoke" }

func splitCSV(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func parseIntDefault(s string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n <= 0 {
		return def
	}
	return n
}

func splitHostPort(s string) (string, string, error) {
	i := strings.LastIndex(s, ":")
	if i < 0 {
		return "", "", fmt.Errorf("no port")
	}
	return s[:i], s[i+1:], nil
}
