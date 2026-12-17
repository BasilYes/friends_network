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

const (
	sessionCookie = "friendsnet_session"
	themeCookie   = "friendsnet_theme"
)

// Console page names. Each maps to one embedded template file.
const (
	pageLogin    = "login"
	pageConsole  = "console"
	pageNotFound = "notfound"
)

// adminRoutes registers the console's route table on mux. The console is the
// only listener the provider owns; its bind address and transport are
// configured in config.json. All authenticated rendering happens on the single
// console page; the other authenticated routes are the form POST endpoints.
func (s *Server) adminRoutes(mux *http.ServeMux) {
	// Public: sign-in and the self-contained console assets.
	mux.HandleFunc("GET /login", s.handleLogin)
	mux.HandleFunc("POST /login", s.handleLogin)
	mux.HandleFunc("GET /assets/{file...}", s.handleAsset)

	// Authenticated console. guard enforces the session plus the origin and
	// request-token checks on every state-changing route.
	mux.HandleFunc("POST /logout", s.guard(s.handleLogout))
	mux.HandleFunc("GET /{$}", s.guard(s.handleConsole))
	mux.HandleFunc("GET /", s.guard(s.handleNotFound))
	mux.HandleFunc("GET /claims/{id}/status", s.guard(s.handleClaimStatus))
	mux.HandleFunc("POST /networks", s.guard(s.handleNetworkCreate))
	mux.HandleFunc("POST /networks/{name}/delete", s.guard(s.handleNetworkDelete))
	mux.HandleFunc("POST /networks/{name}/ca/rotate", s.guard(s.handleCARotate))
	mux.HandleFunc("POST /networks/{name}/ca/retire", s.guard(s.handleCARetire))
	mux.HandleFunc("POST /lighthouses/claim", s.guard(s.handleLighthouseClaimStart))
	mux.HandleFunc("POST /lighthouses/{id}/revoke", s.guard(s.handleLighthouseRevoke))
	mux.HandleFunc("POST /hosts/{id}/groups", s.guard(s.handleHostGroups))
	mux.HandleFunc("POST /hosts/{id}/revoke", s.guard(s.handleHostRevoke))
	mux.HandleFunc("POST /invites", s.guard(s.handleInviteCreate))
	mux.HandleFunc("POST /invites/{id}/revoke", s.guard(s.handleInviteRevoke))
	mux.HandleFunc("POST /settings/identity/rotate", s.guard(s.handleIdentityRotate))
	mux.HandleFunc("POST /settings/sessions/{id}/revoke", s.guard(s.handleSessionRevoke))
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
	// Centered renders the sign-in card centered in the viewport.
	Centered bool
	// Theme is the validated explicit theme ("light" or "dark"), or empty
	// when following the system preference.
	Theme string
	// ThemeState is the initial theme control state: "system", "light", or
	// "dark".
	ThemeState string
	// ThemeControl renders the console-only topbar theme button.
	ThemeControl bool
	// Sections is the topbar's section index; each entry links to an
	// in-page anchor on the console page.
	Sections []navSection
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
	b.ThemeState = "system"
	if c, err := r.Cookie(themeCookie); err == nil && (c.Value == "light" || c.Value == "dark") {
		b.Theme = c.Value
		b.ThemeState = c.Value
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
		d := loginData{pageBase: s.basePage(r, "Sign in", false)}
		d.Centered = true
		s.renderPage(w, http.StatusOK, pageLogin, d)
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
		d.Centered = true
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
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: id, Path: "/", HttpOnly: true, Secure: s.effectiveHTTPS(), SameSite: http.SameSiteStrictMode})
	_ = s.svc.store.Audit(r.Context(), "admin", "admin.login", rec.ID, map[string]any{"result": "ok", "ip": ip})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		_ = s.svc.store.RevokeSession(r.Context(), c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: s.effectiveHTTPS(), SameSite: http.SameSiteStrictMode})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// handleNotFound answers unknown console paths with the shared page.
func (s *Server) handleNotFound(w http.ResponseWriter, r *http.Request) {
	s.renderNotFound(w, r, "There is no console page at this address.")
}

// assetTypes is the allowlist of embedded static files served under
// /assets/, with each file's content type. The console must render without
// internet access, so every asset is served from here.
var assetTypes = map[string]string{
	"admin.css":             "text/css; charset=utf-8",
	"admin.js":              "text/javascript; charset=utf-8",
	"fonts/inter-400.woff2": "font/woff2",
	"fonts/inter-500.woff2": "font/woff2",
	"fonts/inter-600.woff2": "font/woff2",
	"fonts/OFL.txt":         "text/plain; charset=utf-8",
}

// handleAsset serves the console's embedded static files.
func (s *Server) handleAsset(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	contentType, ok := assetTypes[name]
	if !ok {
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

// redirectFlash sends a 303 to the console page carrying the message=/error=
// flash in the query and positioning the page at the section anchor. The
// at= copy lets the render place the flash next to the anchor; browsers do
// not send fragments, so the server cannot read the hash.
func redirectFlash(w http.ResponseWriter, r *http.Request, anchor, message, errMsg string) {
	q := url.Values{}
	if message != "" {
		q.Set("message", message)
	}
	if errMsg != "" {
		q.Set("error", errMsg)
	}
	if anchor != "" {
		q.Set("at", anchor)
	}
	path := "/"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	if anchor != "" {
		path += "#" + anchor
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
