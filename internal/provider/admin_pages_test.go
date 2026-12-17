package provider

import (
	"context"
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/provider/admin"
)

// consoleFixture is a provider with one of every object so every console
// area has content to render.
type consoleFixture struct {
	svc    *Service
	srv    *Server
	h      http.Handler
	cookie *http.Cookie
	csrf   string
	net    *Network
	lh     *LighthouseRecord
	host   *Host
	invite *Invite
}

// seedConsole builds a logged-in console over a provider seeded with one
// network, lighthouse, host, invite, and second session.
func seedConsole(t *testing.T) *consoleFixture {
	t.Helper()
	svc, srv, h := newAdminConsole(t)
	cookie := loginCookie(t, h, svc)
	ctx := context.Background()

	net, err := svc.CreateNetwork(ctx, "family", []string{"admin", "friends"})
	if err != nil {
		t.Fatal(err)
	}
	ca, err := svc.store.GetActiveCA(ctx, net.ID)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	lh := LighthouseRecord{ID: newID("lh"), InstanceID: newID("lhi"), NetworkID: net.ID, ProviderID: svc.provider.ID,
		IdentityPubKey: "identity", TLSPin: "pin", TransferPort: 20000, TransferAddress: "lh.example:20000",
		UnderlayAddress: "lh.example:4242", UDPPort: 4242, NebulaIPs: []string{"fd00::1/128"},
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
		Addresses: []string{"fd00::1/128", "10.0.0.1/24"}, CAID: ca.ID, CertFingerprint: "fp",
		Groups: []string{"friends"}, CertNotBefore: now, CertNotAfter: now.Add(90 * 24 * time.Hour),
		LastSeen: now, CreatedAt: now, UpdatedAt: now}
	if err := svc.store.CreateHost(ctx, host); err != nil {
		t.Fatal(err)
	}
	inv := Invite{ID: newID("inv"), NetworkID: net.ID, TokenHash: "hash", ExpiresAt: now.Add(24 * time.Hour), CreatedAt: now}
	if err := svc.store.CreateInvite(ctx, inv); err != nil {
		t.Fatal(err)
	}
	return &consoleFixture{svc: svc, srv: srv, h: h, cookie: cookie, csrf: csrfFor(srv, cookie),
		net: net, lh: &lh, host: &host, invite: &inv}
}

// TestAdminPagesResolve asserts every embedded console page parses through
// the shared layout and that the Server's page set matches.
func TestAdminPagesResolve(t *testing.T) {
	pages, err := admin.Pages()
	if err != nil {
		t.Fatalf("parse embedded pages: %v", err)
	}
	want := []string{"login", "console", "notfound"}
	for _, name := range want {
		if pages[name] == nil {
			t.Errorf("page %q did not resolve", name)
		}
	}
	if len(pages) != len(want) {
		t.Errorf("page count = %d, want %d (extra or missing files)", len(pages), len(want))
	}

	svc := newTestService(t)
	srv, err := NewServer(svc)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range want {
		if srv.pages[name] == nil {
			t.Errorf("server page %q missing", name)
		}
	}
}

// TestAdminBrokenTemplateReturns500WithoutPartialBody injects a broken
// template and asserts the error status with no partially written page.
func TestAdminBrokenTemplateReturns500WithoutPartialBody(t *testing.T) {
	f := seedConsole(t)

	broken := template.Must(f.srv.pages[pageConsole].Clone())
	if _, err := broken.Parse(`{{define "content"}}PARTIAL-THEN-FAIL {{.MissingField}}{{end}}`); err != nil {
		t.Fatal(err)
	}
	orig := f.srv.pages[pageConsole]
	f.srv.pages[pageConsole] = broken
	defer func() { f.srv.pages[pageConsole] = orig }()

	rec := consoleGet(f.h, f.cookie, "/")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if strings.Contains(bodyOf(rec), "PARTIAL-THEN-FAIL") {
		t.Fatalf("partial body written before failure: %q", bodyOf(rec))
	}
	if strings.Contains(bodyOf(rec), "<html") {
		t.Fatalf("page skeleton written before failure: %q", bodyOf(rec))
	}
}

// TestAdminLayoutRendersSectionIndex asserts the shared layout shows the
// provider identity, the fingerprint chip, the scroll-spy section index
// (Overview, one link per network, Audit, Settings), and the sign-out form.
func TestAdminLayoutRendersSectionIndex(t *testing.T) {
	f := seedConsole(t)
	rec := consoleGet(f.h, f.cookie, "/")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := bodyOf(rec)
	for _, target := range []string{
		`href="#overview"`, `href="#network-family"`, `href="#audit"`, `href="#settings"`,
	} {
		if !strings.Contains(body, target) {
			t.Errorf("section index target %s missing from layout", target)
		}
	}
	for _, label := range []string{"Overview", "family", "Audit", "Settings", "Sign out"} {
		if !strings.Contains(body, label) {
			t.Errorf("section index label %q missing from layout", label)
		}
	}
	if !strings.Contains(body, f.svc.Provider().Name) {
		t.Error("provider name missing from layout")
	}
	if !strings.Contains(body, "cp:") {
		t.Error("control-plane fingerprint chip missing from layout")
	}
	if !strings.Contains(body, `action="/logout"`) {
		t.Error("sign-out form missing from layout")
	}
	if !strings.Contains(body, "container") {
		t.Error("layout content container missing")
	}
}

// TestAdminConsoleAnchors asserts the stable in-page anchors the spec
// promises: one per network, host, lighthouse, and invite, plus the audit
// and settings areas.
func TestAdminConsoleAnchors(t *testing.T) {
	f := seedConsole(t)
	rec := consoleGet(f.h, f.cookie, "/")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := bodyOf(rec)
	for _, anchor := range []string{
		`id="overview"`, `id="create-network"`,
		`id="network-family"`, `id="host-` + f.host.ID + `"`,
		`id="lighthouse-` + f.lh.ID + `"`, `id="invite-` + f.invite.ID + `"`,
		`id="audit"`, `id="settings"`,
	} {
		if !strings.Contains(body, anchor) {
			t.Errorf("anchor %s missing from console", anchor)
		}
	}
}

// pageGetWithCookie issues a GET carrying an optional extra cookie (used for
// the theme preference) in addition to the session cookie.
func pageGetWithCookie(h http.Handler, session, extra *http.Cookie, path string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	if session != nil {
		r.AddCookie(session)
	}
	if extra != nil {
		r.AddCookie(extra)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

// TestAdminCenteredLoginLayout asserts the sign-in card is centered in the
// viewport via container-centered, while the console and not-found pages keep
// the normal column layout. The failed-login re-render stays centered too.
func TestAdminCenteredLoginLayout(t *testing.T) {
	f := seedConsole(t)

	login := consoleGet(f.h, nil, "/login")
	if login.Code != http.StatusOK {
		t.Fatalf("login status = %d", login.Code)
	}
	if !strings.Contains(bodyOf(login), `class="container container-centered"`) {
		t.Error("sign-in page does not apply the centered container variant")
	}

	// A failed sign-in re-renders the same centered layout.
	failed := httptest.NewRecorder()
	f.h.ServeHTTP(failed, loginPost("wrong-password", wrongTOTPCode(t, f.svc)))
	if failed.Code != http.StatusUnauthorized {
		t.Fatalf("failed login status = %d, want 401", failed.Code)
	}
	if !strings.Contains(bodyOf(failed), `class="container container-centered"`) {
		t.Error("failed sign-in re-render does not apply the centered container variant")
	}

	console := consoleGet(f.h, f.cookie, "/")
	if console.Code != http.StatusOK {
		t.Fatalf("console status = %d", console.Code)
	}
	if strings.Contains(bodyOf(console), "container-centered") {
		t.Error("console page unexpectedly applies the centered container variant")
	}

	notfound := consoleGet(f.h, f.cookie, "/nowhere")
	if notfound.Code != http.StatusNotFound {
		t.Fatalf("not-found status = %d, want 404", notfound.Code)
	}
	if strings.Contains(bodyOf(notfound), "container-centered") {
		t.Error("not-found page unexpectedly applies the centered container variant")
	}
}

// TestAdminThemeControlPages asserts the theme control is emitted only on the
// console page and carries the server-rendered state, accessible name, and
// three state icons.
func TestAdminThemeControlPages(t *testing.T) {
	f := seedConsole(t)

	console := consoleGet(f.h, f.cookie, "/")
	if console.Code != http.StatusOK {
		t.Fatalf("console status = %d", console.Code)
	}
	body := bodyOf(console)
	for _, marker := range []string{
		`id="theme-toggle"`,
		`class="theme-toggle"`,
		`type="button"`,
		`data-theme-state="system"`,
		`aria-label="Theme: system; switch to light"`,
		`title="Theme: system; switch to light"`,
		`class="theme-icon theme-icon-system"`,
		`class="theme-icon theme-icon-light"`,
		`class="theme-icon theme-icon-dark"`,
		`aria-hidden="true"`,
	} {
		if !strings.Contains(body, marker) {
			t.Errorf("console theme control missing %s", marker)
		}
	}
	for _, icon := range []string{"system", "light", "dark"} {
		tag, hidden, ok := themeIconStatus(body, icon)
		if !ok {
			t.Errorf("console theme icon %s missing or malformed", icon)
			continue
		}
		if wantHidden := icon != "system"; hidden != wantHidden {
			t.Errorf("console theme icon %s tag = %q, hidden = %v, want %v", icon, tag, hidden, wantHidden)
		}
	}

	for name, rec := range map[string]*httptest.ResponseRecorder{
		"login":    consoleGet(f.h, nil, "/login"),
		"notfound": consoleGet(f.h, f.cookie, "/nowhere"),
	} {
		page := bodyOf(rec)
		for _, marker := range []string{`id="theme-toggle"`, "theme-toggle", "data-theme-state"} {
			if strings.Contains(page, marker) {
				t.Errorf("%s page unexpectedly contains theme control marker %q", name, marker)
			}
		}
	}
}

// themeIconStatus extracts the opening tag of a rendered theme state icon and
// reports whether it carries the HTML hidden attribute.
func themeIconStatus(body, icon string) (tag string, hidden, ok bool) {
	marker := `class="theme-icon theme-icon-` + icon + `"`
	i := strings.Index(body, marker)
	if i < 0 {
		return "", false, false
	}
	start := strings.LastIndex(body[:i], "<svg")
	if start < 0 {
		return "", false, false
	}
	end := strings.Index(body[i:], ">")
	if end < 0 {
		return "", false, false
	}
	tag = body[start : i+end+1]
	switch {
	case strings.HasSuffix(tag, `aria-hidden="true" hidden>`):
		return tag, true, true
	case strings.HasSuffix(tag, `aria-hidden="true">`):
		return tag, false, true
	default:
		return tag, false, false
	}
}

// TestAdminThemeCookieRender asserts the theme cookie is validated to the exact
// values light/dark and drives data-theme and the server-rendered control
// state; absent, empty, or invalid values follow the system preference.
func TestAdminThemeCookieRender(t *testing.T) {
	f := seedConsole(t)

	tests := []struct {
		name      string
		cookie    *http.Cookie
		wantTheme string // "" means no data-theme attribute
		wantState string
		wantNext  string
	}{
		{name: "absent", cookie: nil, wantTheme: "", wantState: "system", wantNext: "light"},
		{name: "empty", cookie: &http.Cookie{Name: themeCookie, Value: ""}, wantTheme: "", wantState: "system", wantNext: "light"},
		{name: "invalid", cookie: &http.Cookie{Name: themeCookie, Value: "sepia"}, wantTheme: "", wantState: "system", wantNext: "light"},
		{name: "wrong case", cookie: &http.Cookie{Name: themeCookie, Value: "Light"}, wantTheme: "", wantState: "system", wantNext: "light"},
		{name: "light", cookie: &http.Cookie{Name: themeCookie, Value: "light"}, wantTheme: "light", wantState: "light", wantNext: "dark"},
		{name: "dark", cookie: &http.Cookie{Name: themeCookie, Value: "dark"}, wantTheme: "dark", wantState: "dark", wantNext: "system"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := pageGetWithCookie(f.h, f.cookie, tt.cookie, "/")
			if rec.Code != http.StatusOK {
				t.Fatalf("console status = %d", rec.Code)
			}
			body := bodyOf(rec)
			if tt.wantTheme == "" {
				if strings.Contains(body, `<html lang="en" data-theme=`) {
					t.Errorf("system state must not render data-theme: %q", body)
				}
				if !strings.Contains(body, `<html lang="en">`) {
					t.Error("html tag missing")
				}
			} else {
				want := `<html lang="en" data-theme="` + tt.wantTheme + `">`
				if !strings.Contains(body, want) {
					t.Errorf("html tag missing %s", want)
				}
			}
			wantState := `data-theme-state="` + tt.wantState + `"`
			if !strings.Contains(body, wantState) {
				t.Errorf("theme control missing %s", wantState)
			}
			wantLabel := `aria-label="Theme: ` + tt.wantState + `; switch to ` + tt.wantNext + `"`
			wantTitle := `title="Theme: ` + tt.wantState + `; switch to ` + tt.wantNext + `"`
			for _, want := range []string{wantLabel, wantTitle} {
				if !strings.Contains(body, want) {
					t.Errorf("theme control missing %s", want)
				}
			}
			for _, icon := range []string{"system", "light", "dark"} {
				tag, hidden, ok := themeIconStatus(body, icon)
				if !ok {
					t.Errorf("theme icon %s missing or malformed", icon)
					continue
				}
				if wantHidden := icon != tt.wantState; hidden != wantHidden {
					t.Errorf("theme icon %s tag = %q, hidden = %v, want %v", icon, tag, hidden, wantHidden)
				}
			}
		})
	}

	// The sign-in page shares the layout, so it honors the stored theme but
	// never renders the control.
	login := pageGetWithCookie(f.h, nil, &http.Cookie{Name: themeCookie, Value: "dark"}, "/login")
	if login.Code != http.StatusOK {
		t.Fatalf("login status = %d", login.Code)
	}
	loginBody := bodyOf(login)
	if !strings.Contains(loginBody, `<html lang="en" data-theme="dark">`) {
		t.Error("sign-in page does not honor the explicit theme cookie")
	}
	if strings.Contains(loginBody, "theme-toggle") {
		t.Error("sign-in page must not render the theme control")
	}
}

// TestAdminCSSThemeAndCenteredRules asserts the served stylesheet carries the
// centered sign-in rules and the theme selectors that override the system
// preference, including the 44px theme button target.
func TestAdminCSSThemeAndCenteredRules(t *testing.T) {
	_, _, h := newAdminConsole(t)
	rec := consoleGet(h, nil, "/assets/admin.css")
	if rec.Code != http.StatusOK {
		t.Fatalf("css status = %d", rec.Code)
	}
	css := bodyOf(rec)
	for _, marker := range []string{
		"container-centered",
		"min-height: 100vh",
		"min-height: 100dvh",
		"align-items: center",
		"margin-top: auto",
		"margin-bottom: auto",
		"max-width: 26rem",
		`@media (prefers-color-scheme: dark)`,
		`:root:not([data-theme="light"])`,
		`html[data-theme="dark"]`,
		`html[data-theme="light"]`,
		"color-scheme: dark",
		"color-scheme: light",
		".theme-toggle",
		"width: 44px",
		"height: 44px",
	} {
		if !strings.Contains(css, marker) {
			t.Errorf("admin.css missing %q", marker)
		}
	}
}

// consoleBodies walks the console with seeded content and returns the
// rendered bodies of the authenticated page, the sign-in page, and the
// not-found page.
func consoleBodies(t *testing.T, f *consoleFixture) map[string]string {
	t.Helper()
	ctx := context.Background()

	// A pending claim for the fixture network and a failed claim for a
	// second network exercise both panel states; only one pending claim
	// per network is allowed, so the panels need separate networks.
	f.srv.startClaim("family", "friendsnet-lighthouse://claim?host=lh.example&port=9443&pin=sha256%3Aaa&code=one")
	if _, err := f.svc.CreateNetwork(ctx, "claimfail", nil); err != nil {
		t.Fatal(err)
	}
	failed, _ := f.srv.startClaim("claimfail", "friendsnet-lighthouse://claim?host=lh.example&port=9443&pin=sha256%3Abb&code=two")
	f.srv.finishClaim(failed.ID, nil, context.DeadlineExceeded)

	// A second live session makes the settings listing non-empty.
	sess := Session{ID: newID("sess"), ProviderID: f.svc.provider.ID, CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)}
	if err := f.svc.store.CreateSession(ctx, sess); err != nil {
		t.Fatal(err)
	}

	// Park a fresh invite link so the one-shot panel shows it once.
	f.srv.holdInviteLink(f.invite.ID, "friendsnet://join#example-payload")

	pages := map[string]string{}
	get := func(name, path string, wantStatus int) {
		t.Helper()
		rec := consoleGet(f.h, f.cookie, path)
		if rec.Code != wantStatus {
			t.Fatalf("page %s (%s): status %d, want %d", name, path, rec.Code, wantStatus)
		}
		pages[name] = bodyOf(rec)
	}
	get("login", "/login", http.StatusOK) // unauthenticated sign-in page
	get("console", "/", http.StatusOK)
	get("console-filtered", "/?action=login&actor=admin", http.StatusOK)
	get("notfound", "/nowhere", http.StatusNotFound)
	for name, body := range pages {
		if strings.TrimSpace(body) == "" {
			t.Errorf("page %s rendered empty", name)
		}
	}
	return pages
}

// TestAdminPagesHaveNoInlineStylesOrExternalOrigins scans every rendered
// page: no inline style attributes, no external origins, no inline scripts.
// The served CSP forbids all three, so the console must not use them.
func TestAdminPagesHaveNoInlineStylesOrExternalOrigins(t *testing.T) {
	f := seedConsole(t)
	for name, body := range consoleBodies(t, f) {
		if strings.Contains(body, `style=`) {
			t.Errorf("page %s contains an inline style attribute", name)
		}
		if strings.Contains(body, "http://") || strings.Contains(body, "https://") {
			t.Errorf("page %s references an external origin", name)
		}
		if strings.Contains(body, "<script>") {
			t.Errorf("page %s contains an inline script", name)
		}
		if !strings.Contains(body, `href="/assets/admin.css"`) {
			t.Errorf("page %s does not load the embedded stylesheet", name)
		}
	}
}

// TestAdminClaimPanelAndOneShotRender asserts the composed page carries the
// claim progress panel, the failed-claim panel, and the one-shot invite
// panel in the right network sections.
func TestAdminClaimPanelAndOneShotRender(t *testing.T) {
	f := seedConsole(t)
	pages := consoleBodies(t, f)
	body := pages["console"]
	if !strings.Contains(body, `data-claim-job="claim_`) {
		t.Error("pending claim panel missing from the network section")
	}
	if !strings.Contains(body, "claim rejected") && !strings.Contains(body, "single-use") {
		// The failed job's panel names the retry semantics.
		t.Errorf("failed claim panel missing: %q", body)
	}
	if !strings.Contains(body, "friendsnet://join#example-payload") {
		t.Error("one-shot invite panel missing the held link")
	}
	if !strings.Contains(body, "cannot be shown again") {
		t.Error("one-shot panel lacks the shown-once warning")
	}
}

// TestAdminSecurityHeadersEverywhere asserts the hardening headers on a page,
// a redirect, a static asset, and the sign-in page.
func TestAdminSecurityHeadersEverywhere(t *testing.T) {
	f := seedConsole(t)
	check := func(name string, rec *httptest.ResponseRecorder) {
		t.Helper()
		h := rec.Header()
		csp := h.Get("Content-Security-Policy")
		if !strings.Contains(csp, "default-src 'self'") || !strings.Contains(csp, "frame-ancestors 'none'") {
			t.Errorf("%s: CSP = %q", name, csp)
		}
		if h.Get("X-Frame-Options") != "DENY" {
			t.Errorf("%s: X-Frame-Options = %q", name, h.Get("X-Frame-Options"))
		}
		if h.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: X-Content-Type-Options = %q", name, h.Get("X-Content-Type-Options"))
		}
		if h.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s: Referrer-Policy = %q", name, h.Get("Referrer-Policy"))
		}
	}
	check("page", consoleGet(f.h, f.cookie, "/"))
	check("login page", consoleGet(f.h, nil, "/login"))
	check("redirect", consolePost(f.h, f.cookie, f.csrf, "/networks", mapForm("name", "redirect-net")))
	check("asset", consoleGet(f.h, nil, "/assets/admin.css"))
	check("script asset", consoleGet(f.h, nil, "/assets/admin.js"))
	check("font asset", consoleGet(f.h, nil, "/assets/fonts/inter-400.woff2"))

	css := consoleGet(f.h, nil, "/assets/admin.css")
	if ct := css.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/css") {
		t.Errorf("css content type = %q", ct)
	}
	js := consoleGet(f.h, nil, "/assets/admin.js")
	if ct := js.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/javascript") {
		t.Errorf("js content type = %q", ct)
	}
	font := consoleGet(f.h, nil, "/assets/fonts/inter-400.woff2")
	if ct := font.Header().Get("Content-Type"); ct != "font/woff2" {
		t.Errorf("font content type = %q", ct)
	}
}

// TestAdminPolicyAdmitsConsole loads every page and asset through the
// handler and asserts the served policy admits exactly what the console
// uses: same-origin scripts, styles, forms, and no external references.
func TestAdminPolicyAdmitsConsole(t *testing.T) {
	f := seedConsole(t)
	pages := consoleBodies(t, f)

	// Every page pulls the same two same-origin subresources.
	for name, body := range pages {
		if !strings.Contains(body, `src="/assets/admin.js"`) {
			t.Errorf("page %s does not reference the same-origin script", name)
		}
		// All href/src/action attributes are same-origin paths.
		for _, attr := range []string{`href="`, `src="`, `action="`} {
			for _, part := range strings.Split(body, attr)[1:] {
				ref := part
				if i := strings.Index(ref, `"`); i >= 0 {
					ref = ref[:i]
				}
				if strings.HasPrefix(ref, "//") || strings.Contains(ref, "://") {
					t.Errorf("page %s references non-same-origin %s%q", name, attr, ref)
				}
			}
		}
	}

	// The assets themselves load under the policy.
	for _, asset := range []string{"admin.css", "admin.js", "fonts/inter-400.woff2", "fonts/OFL.txt"} {
		rec := consoleGet(f.h, nil, "/assets/"+asset)
		if rec.Code != http.StatusOK {
			t.Fatalf("asset %s: status %d", asset, rec.Code)
		}
		csp := rec.Header().Get("Content-Security-Policy")
		for _, directive := range []string{"script-src 'self'", "style-src 'self'", "form-action 'self'", "object-src 'none'", "base-uri 'none'"} {
			if !strings.Contains(csp, directive) {
				t.Errorf("asset %s: CSP missing %q: %s", asset, directive, csp)
			}
		}
	}
}

// TestAdminScriptHasNoExternalReferences asserts the console script
// references nothing but same-origin paths.
func TestAdminScriptHasNoExternalReferences(t *testing.T) {
	f := seedConsole(t)
	rec := consoleGet(f.h, nil, "/assets/admin.js")
	body := bodyOf(rec)
	if strings.Contains(body, "http://") || strings.Contains(body, "https://") {
		t.Fatalf("admin.js references an external origin: %q", body)
	}
	for _, part := range strings.Split(body, `"`)[1:] {
		ref := part
		if i := strings.Index(ref, `"`); i >= 0 {
			ref = ref[:i]
		}
		if strings.HasPrefix(ref, "//") || strings.Contains(ref, "://") {
			t.Fatalf("admin.js references non-same-origin %q", ref)
		}
	}
}

// TestAdminScriptWiresConsoleBehaviors asserts the console script still
// carries the wiring for the client-side behaviors its manual loopback
// verification covers: expanding the <details> row a deep link points at,
// the scroll-spy section index, and the same-origin claim poll. These are
// static markers, not a JS engine; they catch removal or accidental
// breakage of wiring the Go handler tests cannot execute.
func TestAdminScriptWiresConsoleBehaviors(t *testing.T) {
	_, _, h := newAdminConsole(t)
	rec := consoleGet(h, nil, "/assets/admin.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := bodyOf(rec)
	for _, tt := range []struct {
		behavior string
		markers  []string
	}{
		{"deep-link row expansion", []string{"location.hash", "DETAILS", "open = true", "scrollIntoView"}},
		{"scroll-spy section index", []string{"data-target", "aria-current", `addEventListener("scroll"`}},
		{"claim progress poll", []string{"data-claim-job", `fetch("/claims/"`, "lighthouse_id", "location.assign"}},
		{"theme toggle cycle", []string{
			"friendsnet_theme",
			"theme-toggle",
			"data-theme",
			`system: "light"`,
			`light: "dark"`,
			`dark: "system"`,
			"document.cookie",
			`removeAttribute("data-theme")`,
			"Max-Age=0",
			"aria-label",
		}},
		{"script boot", []string{"DOMContentLoaded"}},
	} {
		for _, marker := range tt.markers {
			if !strings.Contains(body, marker) {
				t.Errorf("%s: admin.js lost the %q wiring", tt.behavior, marker)
			}
		}
	}
}

// mapForm is a test convenience for single-value forms.
func mapForm(kv ...string) url.Values {
	form := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		form.Set(kv[i], kv[i+1])
	}
	return form
}
