package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/auth"
)

// newAdminConsole builds the loopback console around a fresh service without
// starting any listener. Console tests that are not about TLS model the
// explicit plaintext loopback opt-out; transport tests configure a separate
// console with newAdminConsoleWithConfig.
func newAdminConsole(t *testing.T) (*Service, *Server, http.Handler) {
	t.Helper()
	return newAdminConsoleWithConfig(t, func(c *Config) {
		c.AdminTLS = boolRef(false)
		c.AdminPublicURL = ""
	})
}

func newAdminConsoleWithConfig(t *testing.T, configure func(*Config)) (*Service, *Server, http.Handler) {
	t.Helper()
	svc := newTestService(t)
	if configure != nil {
		configure(svc.Config())
	}
	srv, err := NewServer(svc)
	if err != nil {
		t.Fatal(err)
	}
	return svc, srv, srv.AdminHandler()
}

// totpFor returns the currently valid TOTP code for the service's admin.
func totpFor(t *testing.T, svc *Service) string {
	t.Helper()
	rec, err := svc.Store().GetProvider(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	code, err := auth.TOTPCode(rec.AdminTOTPSecret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// wrongTOTPCode returns a code that matches none of the accepted TOTP steps.
func wrongTOTPCode(t *testing.T, svc *Service) string {
	t.Helper()
	rec, err := svc.Store().GetProvider(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	valid := map[string]bool{}
	for _, delta := range []int64{-1, 0, 1} {
		if code, err := auth.TOTPCode(rec.AdminTOTPSecret, time.Now().Add(time.Duration(delta)*30*time.Second)); err == nil {
			valid[code] = true
		}
	}
	for i := 0; i < 1000000; i++ {
		candidate := fmt.Sprintf("%06d", i)
		if !valid[candidate] {
			return candidate
		}
	}
	t.Fatal("could not construct an invalid TOTP code")
	return ""
}

// loginPost builds a form login request from one address.
func loginPost(password, totp string) *http.Request {
	form := url.Values{"password": {password}, "totp": {totp}}
	r := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.RemoteAddr = "127.0.0.7:4444"
	return r
}

// loginCookie performs a correct login and returns the session cookie.
func loginCookie(t *testing.T, h http.Handler, svc *Service) *http.Cookie {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, loginPost("password123", totpFor(t, svc)))
	res := rec.Result()
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("login status = %d", res.StatusCode)
	}
	for _, c := range res.Cookies() {
		if c.Name == sessionCookie && c.Value != "" {
			return c
		}
	}
	t.Fatal("login did not set a session cookie")
	return nil
}

// csrfFor returns the session-bound request token for a session cookie.
func csrfFor(srv *Server, cookie *http.Cookie) string {
	return srv.csrfToken(cookie.Value)
}

// withCSRF returns a copy of form carrying the session's request token.
func withCSRF(form url.Values, csrf string) url.Values {
	out := url.Values{}
	for k, v := range form {
		out[k] = v
	}
	out.Set("csrf", csrf)
	return out
}

// consoleGet issues an authenticated GET. A nil cookie requests anonymously.
// Fragments are client-side only; httptest.NewRequest does not split them
// from the raw target, so they are dropped before routing.
func consoleGet(h http.Handler, cookie *http.Cookie, path string) *httptest.ResponseRecorder {
	if i := strings.Index(path, "#"); i >= 0 {
		path = path[:i]
	}
	r := httptest.NewRequest(http.MethodGet, path, nil)
	if cookie != nil {
		r.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

// consolePost issues an authenticated form POST carrying the request token.
func consolePost(h http.Handler, cookie *http.Cookie, csrf string, path string, form url.Values) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(withCSRF(form, csrf).Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(cookie)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

// bodyOf reads a recorded response body.
func bodyOf(rec *httptest.ResponseRecorder) string { return rec.Body.String() }

// flashOf decodes the message and error flash from a redirect location.
func flashOf(t *testing.T, loc string) (message, errMsg string) {
	t.Helper()
	u, err := url.Parse(loc)
	if err != nil {
		t.Fatalf("bad redirect location %q: %v", loc, err)
	}
	q := u.Query()
	return q.Get("message"), q.Get("error")
}

// anchorOf returns the in-page fragment a redirect targets.
func anchorOf(t *testing.T, loc string) string {
	t.Helper()
	u, err := url.Parse(loc)
	if err != nil {
		t.Fatalf("bad redirect location %q: %v", loc, err)
	}
	return u.Fragment
}

func TestAdminRedirectsUnauthenticatedToLogin(t *testing.T) {
	_, _, h := newAdminConsole(t)
	for _, path := range []string{"/", "/networks", "/hosts/host_x", "/invites/inv_x", "/lighthouses/lh_x", "/claims/claim_x/status", "/unknown/path"} {
		t.Run(path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			res := rec.Result()
			if res.StatusCode != http.StatusSeeOther {
				t.Fatalf("status = %d, want 303", res.StatusCode)
			}
			loc, _ := res.Location()
			if loc == nil || loc.Path != "/login" {
				t.Fatalf("location = %v, want /login", loc)
			}
		})
	}
}

func TestAdminLoginRejectsBadCredentials(t *testing.T) {
	svc, _, h := newAdminConsole(t)
	ctx := context.Background()

	t.Run("wrong password", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, loginPost("not-the-password", totpFor(t, svc)))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", rec.Code)
		}
		if !strings.Contains(bodyOf(rec), "invalid password or code") {
			t.Fatalf("body = %q", bodyOf(rec))
		}
		entries, err := svc.Store().ListAudit(ctx, 20)
		if err != nil {
			t.Fatal(err)
		}
		denied := false
		for _, a := range entries {
			if a.Action == "admin.login" && a.Details["result"] == "denied" {
				denied = true
			}
		}
		if !denied {
			t.Fatal("denied login was not audited")
		}
	})

	t.Run("wrong totp", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, loginPost("password123", wrongTOTPCode(t, svc)))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", rec.Code)
		}
	})
}

func TestAdminLoginGrantsSession(t *testing.T) {
	svc, _, h := newAdminConsole(t)
	ctx := context.Background()
	cookie := loginCookie(t, h, svc)

	// The session is a real store row.
	if _, err := svc.Store().GetSession(ctx, cookie.Value); err != nil {
		t.Fatalf("session missing from store: %v", err)
	}

	// Protected routes succeed with the session cookie.
	for _, path := range []string{"/", "/claims/claim_missing/status"} {
		rec := consoleGet(h, cookie, path)
		if rec.Code != http.StatusOK && rec.Code != http.StatusNotFound {
			t.Fatalf("GET %s with session: status %d, want 200 or 404", path, rec.Code)
		}
	}

	// A bogus session cookie is rejected.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "sess_bogus"})
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("bogus session status = %d, want 303", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/login" {
		t.Fatalf("location = %q, want /login", loc)
	}
}

func TestAdminLogoutRevokesSession(t *testing.T) {
	svc, srv, h := newAdminConsole(t)
	ctx := context.Background()
	cookie := loginCookie(t, h, svc)

	rec := consolePost(h, cookie, csrfFor(srv, cookie), "/logout", url.Values{})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("logout status = %d, want 303", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/login" {
		t.Fatalf("location = %q, want /login", loc)
	}
	// The browser cookie is cleared.
	cleared := false
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookie && c.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Fatal("logout did not clear the session cookie")
	}
	// The store row is revoked.
	if _, err := svc.Store().GetSession(ctx, cookie.Value); err == nil {
		t.Fatal("session still valid after logout")
	}
	// The old cookie no longer grants access.
	rec = consoleGet(h, cookie, "/")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
		t.Fatalf("revoked cookie still works: status %d location %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestAdminLoginRateLimited(t *testing.T) {
	svc, _, h := newAdminConsole(t)
	correct := totpFor(t, svc)

	// Ten failing attempts are answered, then the limiter refuses any
	// further attempt from the same address, even with correct credentials.
	for i := 0; i < 10; i++ {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, loginPost("wrong-password", correct))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: status %d, want 401", i, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, loginPost("password123", correct))
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", rec.Code)
	}
	if !strings.Contains(bodyOf(rec), "too many login attempts") {
		t.Fatalf("body = %q", bodyOf(rec))
	}
}

// TestAdminRouteTable enumerates the console's route table: the single
// authenticated page, the claim-status endpoint, static assets, mutations
// answering 303 or 4xx, and every removed page route served by the
// not-found handler.
func TestAdminRouteTable(t *testing.T) {
	svc, srv, h := newAdminConsole(t)
	cookie := loginCookie(t, h, svc)
	csrf := csrfFor(srv, cookie)
	ctx := context.Background()

	// Seed one object of each kind so sections render with content.
	net, err := svc.CreateNetwork(ctx, "family", nil)
	if err != nil {
		t.Fatal(err)
	}
	ca, err := svc.store.GetActiveCA(ctx, net.ID)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	lh := LighthouseRecord{ID: newID("lh"), NetworkID: net.ID, ProviderID: svc.provider.ID,
		IdentityPubKey: "identity", TLSPin: "pin", TransferPort: 20000, TransferAddress: "lh.example:20000",
		Status: "claimed", CreatedAt: now}
	if err := svc.store.CreateLighthouse(ctx, lh); err != nil {
		t.Fatal(err)
	}
	dev, err := svc.store.UpsertDevice(ctx, Device{ID: newID("dev"), ProviderID: svc.provider.ID,
		APIPubKey: "device-key", Name: "laptop", OS: "linux", Arch: "amd64", AgentVersion: "test",
		CreatedAt: now, LastSeen: now})
	if err != nil {
		t.Fatal(err)
	}
	host := Host{ID: newID("host"), NetworkID: net.ID, DeviceID: dev.ID, Name: "laptop",
		Addresses: []string{"10.0.0.1/24"}, CAID: ca.ID, CertNotBefore: now, CertNotAfter: now.Add(90 * 24 * time.Hour),
		LastSeen: now, CreatedAt: now, UpdatedAt: now}
	if err := svc.store.CreateHost(ctx, host); err != nil {
		t.Fatal(err)
	}
	inv := Invite{ID: newID("inv"), NetworkID: net.ID, TokenHash: "hash", ExpiresAt: now.Add(24 * time.Hour), CreatedAt: now}
	if err := svc.store.CreateInvite(ctx, inv); err != nil {
		t.Fatal(err)
	}
	sess := Session{ID: newID("sess"), ProviderID: svc.provider.ID, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	if err := svc.store.CreateSession(ctx, sess); err != nil {
		t.Fatal(err)
	}

	gets := []struct {
		path   string
		status int
	}{
		{"/", 200},
		{"/assets/admin.css", 200},
		{"/assets/admin.js", 200},
		{"/assets/fonts/inter-400.woff2", 200},
		{"/assets/fonts/inter-500.woff2", 200},
		{"/assets/fonts/inter-600.woff2", 200},
		{"/assets/fonts/OFL.txt", 200},
		{"/assets/nope.js", 404},
		{"/assets/fonts/inter-700.woff2", 404},
		// Every removed page route is the not-found page now.
		{"/networks", 404},
		{"/networks/family", 404},
		{"/hosts", 404},
		{"/hosts/" + host.ID, 404},
		{"/lighthouses", 404},
		{"/lighthouses/" + lh.ID, 404},
		{"/lighthouses/claim/claim_x", 404},
		{"/invites", 404},
		{"/invites/" + inv.ID, 404},
		{"/settings", 404},
		{"/audit", 404},
		{"/nowhere/at/all", 404},
	}
	for _, tt := range gets {
		t.Run("GET "+tt.path, func(t *testing.T) {
			rec := consoleGet(h, cookie, tt.path)
			if rec.Code != tt.status {
				t.Fatalf("status = %d, want %d", rec.Code, tt.status)
			}
		})
	}
	// The removed routes answer with the not-found page, not a bare 404.
	rec := consoleGet(h, cookie, "/networks/family")
	if !strings.Contains(bodyOf(rec), "no console page at this address") {
		t.Fatalf("removed route did not render the not-found page: %q", bodyOf(rec))
	}

	// Path traversal never serves a file: the mux cleans dirty paths with
	// a redirect and the cleaned path is not an asset.
	for _, dirty := range []string{"/assets/../../master.key", "/assets/fonts/../../../master.key"} {
		t.Run("GET "+dirty, func(t *testing.T) {
			rec := consoleGet(h, cookie, dirty)
			if rec.Code == http.StatusOK || strings.Contains(bodyOf(rec), "PRIVATE KEY") {
				t.Fatalf("dirty asset path %s served content: status %d", dirty, rec.Code)
			}
		})
	}

	// Unknown claim jobs answer 404 from the status endpoint.
	if rec := consoleGet(h, cookie, "/claims/claim_missing/status"); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown claim job status = %d, want 404", rec.Code)
	}

	// Mutations redirect or refuse; nothing here should 500.
	mutations := []struct {
		path   string
		form   url.Values
		status int
	}{
		{"/networks", url.Values{"name": {"second"}, "groups": {""}}, http.StatusSeeOther},
		{"/networks/family/delete", url.Values{"confirm": {"wrong"}}, http.StatusSeeOther},
		{"/networks/family/ca/rotate", url.Values{}, http.StatusSeeOther},
		{"/networks/family/ca/retire", url.Values{}, http.StatusSeeOther},
		{"/lighthouses/claim", url.Values{"network": {"family"}, "link": {"not-a-link"}}, http.StatusSeeOther},
		{"/lighthouses/" + lh.ID + "/revoke", url.Values{"confirm": {"revoke"}}, http.StatusSeeOther},
		{"/hosts/" + host.ID + "/groups", url.Values{"groups": {"admin"}}, http.StatusSeeOther},
		{"/hosts/" + host.ID + "/revoke", url.Values{"confirm": {"revoke"}}, http.StatusSeeOther},
		{"/invites", url.Values{"network": {"family"}, "days": {"1"}}, http.StatusBadRequest},
		{"/invites/" + inv.ID + "/revoke", url.Values{"confirm": {"revoke"}}, http.StatusSeeOther},
		{"/settings/identity/rotate", url.Values{"confirm": {"nope"}}, http.StatusSeeOther},
		{"/settings/sessions/" + sess.ID + "/revoke", url.Values{"confirm": {"revoke"}}, http.StatusSeeOther},
		{"/logout", url.Values{}, http.StatusSeeOther},
	}
	for _, tt := range mutations {
		t.Run("POST "+tt.path, func(t *testing.T) {
			rec := consolePost(h, cookie, csrf, tt.path, tt.form)
			if rec.Code != tt.status {
				t.Fatalf("status = %d, want %d (location %q)", rec.Code, tt.status, rec.Header().Get("Location"))
			}
		})
	}
}

// TestAdminFlashSurvivesRedirect checks the message=/error= flash contract:
// a redirect carries the flash with an anchor positioning the page, and the
// console renders the message next to that anchor.
func TestAdminFlashSurvivesRedirect(t *testing.T) {
	svc, srv, h := newAdminConsole(t)
	cookie := loginCookie(t, h, svc)
	csrf := csrfFor(srv, cookie)

	rec := consolePost(h, cookie, csrf, "/networks", url.Values{"name": {"family"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d", rec.Code)
	}
	loc := rec.Header().Get("Location")
	if !strings.Contains(loc, "message=") {
		t.Fatalf("location = %q, want a message flash", loc)
	}
	if anchorOf(t, loc) != "network-family" {
		t.Fatalf("location = %q, want the network-family anchor", loc)
	}

	rec = consoleGet(h, cookie, loc)
	if rec.Code != http.StatusOK {
		t.Fatalf("follow-up status = %d", rec.Code)
	}
	body := bodyOf(rec)
	if !strings.Contains(body, "network &#34;family&#34; created") {
		t.Fatalf("flash message not rendered in page: %q", body)
	}
	if !strings.Contains(body, "flash-ok") {
		t.Fatal("flash message not rendered inside the anchored section")
	}
}
