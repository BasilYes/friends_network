package provider

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"strings"
)

// consoleCSP is the console's content security policy: same-origin scripts,
// styles, images, and form submissions only; no framing, no external bases
// or objects. The policy forbids inline styles and scripts by construction,
// which is why every console asset is embedded and served from /assets/.
const consoleCSP = "default-src 'self'; script-src 'self'; style-src 'self'; " +
	"img-src 'self' data:; form-action 'self'; frame-ancestors 'none'; " +
	"base-uri 'none'; object-src 'none'"

// secureHeaders wraps the whole console, including sign-in and static
// assets, with the administrative response hardening headers. HSTS is sent
// only when the effective connection is HTTPS.
func (s *Server) secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", consoleCSP)
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		if s.effectiveHTTPS() {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

// checkOrigin rejects a state-changing request whose Origin header names
// another origin. Requests without an Origin header proceed. A present
// Origin is compared against the effective console origin: the configured
// admin_public_url when set, otherwise the effective scheme and request Host.
// The console mandates a no-referrer policy, so browsers send the opaque
// origin "null" on same-origin form posts; that is accepted only when Fetch
// Metadata confirms Sec-Fetch-Site: same-origin.
func (s *Server) checkOrigin(w http.ResponseWriter, r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	if got, ok := normalizeOriginHeader(origin); ok && got == s.effectiveOrigin(r) {
		return true
	}
	if strings.EqualFold(origin, "null") && strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "same-origin") {
		return true
	}
	http.Error(w, "request origin rejected", http.StatusForbidden)
	return false
}

// csrfToken derives the session-bound request token:
// base64(HMAC-SHA256(masterKey, "csrf:" + sessionID)). The master key never
// leaves the process, and the token is bound to the session by construction.
func (s *Server) csrfToken(sessionID string) string {
	mac := hmac.New(sha256.New, s.svc.MasterKey())
	mac.Write([]byte("csrf:" + sessionID))
	return base64.RawStdEncoding.EncodeToString(mac.Sum(nil))
}

// checkCSRF verifies the session-bound token on a state-changing request.
// It runs after the session check, so a cookie is present.
func (s *Server) checkCSRF(w http.ResponseWriter, r *http.Request) bool {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		http.Error(w, "missing request token", http.StatusForbidden)
		return false
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return false
	}
	want := s.csrfToken(c.Value)
	got := r.PostForm.Get("csrf")
	if subtle.ConstantTimeCompare([]byte(want), []byte(got)) != 1 {
		http.Error(w, "invalid request token", http.StatusForbidden)
		return false
	}
	return true
}
