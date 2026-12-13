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
// page has content to render.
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
	want := []string{
		"login", "overview", "networks", "network", "hosts", "host",
		"lighthouses", "lighthouse", "claim", "invites", "invite",
		"settings", "audit", "notfound",
	}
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

	broken := template.Must(f.srv.pages[pageOverview].Clone())
	if _, err := broken.Parse(`{{define "content"}}PARTIAL-THEN-FAIL {{.MissingField}}{{end}}`); err != nil {
		t.Fatal(err)
	}
	orig := f.srv.pages[pageOverview]
	f.srv.pages[pageOverview] = broken
	defer func() { f.srv.pages[pageOverview] = orig }()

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

// TestAdminLayoutRendersNavigation asserts the shared layout shows the
// provider identity, the fingerprint chip, every navigation target, the flash
// region, and the sign-out form.
func TestAdminLayoutRendersNavigation(t *testing.T) {
	f := seedConsole(t)
	rec := consoleGet(f.h, f.cookie, "/")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := bodyOf(rec)
	for _, target := range []string{
		`href="/"`, `href="/networks"`, `href="/hosts"`, `href="/lighthouses"`,
		`href="/invites"`, `href="/audit"`, `href="/settings"`,
	} {
		if !strings.Contains(body, target) {
			t.Errorf("navigation target %s missing from layout", target)
		}
	}
	for _, label := range []string{"Overview", "Networks", "Hosts", "Lighthouses", "Invites", "Audit", "Settings", "Sign out"} {
		if !strings.Contains(body, label) {
			t.Errorf("navigation label %q missing from layout", label)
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
	// The flash region is part of the layout even when empty.
	if !strings.Contains(body, "container") {
		t.Error("layout content container missing")
	}
}

// allConsolePages walks every console page with seeded content and returns
// the rendered bodies.
func allConsolePages(t *testing.T, f *consoleFixture) map[string]string {
	t.Helper()
	ctx := context.Background()

	// A pending and a failed claim job exercise both claim-page states.
	pending, _ := f.srv.startClaim("family", "friendsnet-lighthouse://claim?host=lh.example&port=9443&pin=sha256%3Aaa&code=one")
	failed, _ := f.srv.startClaim("family-two", "friendsnet-lighthouse://claim?host=lh.example&port=9443&pin=sha256%3Abb&code=two")
	f.srv.finishClaim(failed.ID, nil, context.DeadlineExceeded)

	// A second live session makes the settings listing non-empty.
	sess := Session{ID: newID("sess"), ProviderID: f.svc.provider.ID, CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)}
	if err := f.svc.store.CreateSession(ctx, sess); err != nil {
		t.Fatal(err)
	}

	// Park a fresh invite link so the one-shot view shows it once.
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
	get("overview", "/", http.StatusOK)
	get("networks", "/networks", http.StatusOK)
	get("network", "/networks/family", http.StatusOK)
	get("hosts", "/hosts", http.StatusOK)
	get("host", "/hosts/"+f.host.ID, http.StatusOK)
	get("lighthouses", "/lighthouses", http.StatusOK)
	get("lighthouse", "/lighthouses/"+f.lh.ID, http.StatusOK)
	get("claim-pending", "/lighthouses/claim/"+pending.ID, http.StatusOK)
	get("claim-failed", "/lighthouses/claim/"+failed.ID, http.StatusOK)
	get("invites", "/invites", http.StatusOK)
	get("invite", "/invites/"+f.invite.ID, http.StatusOK)
	get("settings", "/settings", http.StatusOK)
	get("audit", "/audit?action=login&actor=admin", http.StatusOK)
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
	for name, body := range allConsolePages(t, f) {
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

	css := consoleGet(f.h, nil, "/assets/admin.css")
	if ct := css.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/css") {
		t.Errorf("css content type = %q", ct)
	}
	js := consoleGet(f.h, nil, "/assets/admin.js")
	if ct := js.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/javascript") {
		t.Errorf("js content type = %q", ct)
	}
}

// TestAdminPolicyAdmitsConsole loads every page and asset through the
// handler and asserts the served policy admits exactly what the console
// uses: same-origin scripts, styles, forms, and no external references.
func TestAdminPolicyAdmitsConsole(t *testing.T) {
	f := seedConsole(t)
	pages := allConsolePages(t, f)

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
	for _, asset := range []string{"admin.css", "admin.js"} {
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

// mapForm is a test convenience for single-value forms.
func mapForm(kv ...string) url.Values {
	form := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		form.Set(kv[i], kv[i+1])
	}
	return form
}
