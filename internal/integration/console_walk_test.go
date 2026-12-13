package integration

import (
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/agent"
	"github.com/basilyes/friends_network/internal/auth"
	"github.com/basilyes/friends_network/internal/invite"
	"github.com/basilyes/friends_network/internal/lighthouse"
)

// addAutoAcceptLighthouse starts a lighthouse that approves claims without
// an operator decision, so the console walk can complete its claim alone.
func addAutoAcceptLighthouse(t *testing.T, s *stack) string {
	t.Helper()
	claimPort := freePort(t)
	transferPort := freePortBlock(t, 4)
	ladminPort := freePort(t)
	ldir := t.TempDir()
	if _, err := lighthouse.Init(lighthouse.InitOptions{
		Dir: ldir, Name: fmt.Sprintf("lh%d", len(s.lights)+1), PublicHost: "127.0.0.1", ClaimPort: claimPort,
		ClaimAddr:         fmt.Sprintf("127.0.0.1:%d", claimPort),
		AdminAddr:         fmt.Sprintf("127.0.0.1:%d", ladminPort),
		TransferPortStart: transferPort, TransferPortEnd: transferPort + 3, UDPPortStart: 4246, UDPPortEnd: 4249,
	}); err != nil {
		t.Fatal(err)
	}
	inst, err := lighthouse.Open(ldir)
	if err != nil {
		t.Fatal(err)
	}
	link, _, err := inst.MintClaimCode(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(inst.Close)
	s.startTracked(func(ctx context.Context) { inst.Run(ctx) })
	waitPort(t, claimPort)
	s.lights = append(s.lights, inst)
	s.claimURLs = append(s.claimURLs, link)
	return link
}

var (
	csrfRE     = regexp.MustCompile(`name="csrf" value="([^"]+)"`)
	hostHrefRE = regexp.MustCompile(`href="/hosts/(host_[A-Za-z0-9]+)"`)
	inviteRE   = regexp.MustCompile(`value="(friendsnet://join#[^"]+)"`)
)

// consoleBrowser is an HTTP client that behaves like a signed-in browser:
// it keeps the session cookie jar and follows redirects.
func consoleBrowser(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Jar: jar, Timeout: 30 * time.Second}
}

// consoleGet fetches a page and returns its body.
func consoleGet(t *testing.T, c *http.Client, base, path string) (string, *http.Response) {
	t.Helper()
	res, err := c.Get(base + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	return string(b), res
}

// consolePost submits a form and follows redirects like a browser.
func consolePost(t *testing.T, c *http.Client, base, path string, form url.Values) (string, *http.Response) {
	t.Helper()
	res, err := c.PostForm(base+path, form)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	return string(b), res
}

// csrfFrom scrapes the session-bound request token out of a rendered page,
// exactly like a browser resubmitting a form would. The captured attribute
// value is HTML-unescaped because the template escapes base64 characters
// such as "+".
func csrfFrom(t *testing.T, body string) string {
	t.Helper()
	m := csrfRE.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no request token in page:\n%s", body)
	}
	return html.UnescapeString(m[1])
}

// TestConsoleProvisioningWalk drives the admin console over real HTTP the
// way an administrator's browser would: TOTP sign-in, CSRF-carrying forms,
// the guided overview, an asynchronous claim against a real lighthouse, the
// one-shot invite link, enrollment of a real agent, a group change, and
// revocation. The overview's guided step is checked at every stage.
func TestConsoleProvisioningWalk(t *testing.T) {
	s := newStack(t)
	ctx := context.Background()
	base := "http://" + s.adminAddr

	claimLink := addAutoAcceptLighthouse(t, s)

	// The unauthenticated console redirects to sign-in.
	c := consoleBrowser(t)
	body, res := consoleGet(t, c, base, "/")
	if !strings.Contains(res.Request.URL.Path, "/login") {
		t.Fatalf("unauthenticated overview landed on %s", res.Request.URL.Path)
	}
	if !strings.Contains(body, "Sign in") {
		t.Fatalf("login page = %q", body)
	}

	// Sign in with the admin password and a current TOTP code.
	rec, err := s.provider.Store().GetProvider(ctx)
	if err != nil {
		t.Fatal(err)
	}
	code, err := auth.TOTPCode(rec.AdminTOTPSecret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	body, _ = consolePost(t, c, base, "/login", url.Values{"password": {"password123"}, "totp": {code}})
	if !strings.Contains(body, "Overview") {
		t.Fatalf("signed-in overview = %q", body)
	}

	overview := func() string {
		t.Helper()
		b, _ := consoleGet(t, c, base, "/")
		return b
	}

	// Fresh provider: the overview guides to network creation.
	if b := overview(); !strings.Contains(b, "Create your first network") {
		t.Fatalf("fresh overview step = %q", b)
	}

	// Create the network through the explicit form. Validation errors
	// would render inline; a success lands in the list.
	page, _ := consoleGet(t, c, base, "/networks")
	csrf := csrfFrom(t, page)
	body, _ = consolePost(t, c, base, "/networks", url.Values{"name": {"family"}, "groups": {"admin, friends"}, "csrf": {csrf}})
	if !strings.Contains(body, ">family<") {
		t.Fatalf("network list after create = %q", body)
	}

	// With a network but no lighthouse, the overview blocks visibly.
	if b := overview(); !strings.Contains(b, "Claim a lighthouse for family") || !strings.Contains(b, "unavailable until a lighthouse is claimed") {
		t.Fatalf("no-lighthouse overview = %q", b)
	}

	// Claim the lighthouse through the console's asynchronous form.
	page, _ = consoleGet(t, c, base, "/lighthouses")
	csrf = csrfFrom(t, page)
	body, cres := consolePost(t, c, base, "/lighthouses/claim", url.Values{"network": {"family"}, "link": {claimLink}, "csrf": {csrf}})
	progress := cres.Request.URL.Path
	if !strings.Contains(body, "Claiming lighthouse") {
		t.Fatalf("claim progress page = %q (from %s)", body, progress)
	}
	// The progress page redirects to the lighthouse page on success; the
	// browser follows it.
	lhPath := ""
	deadline := time.Now().Add(30 * time.Second)
	for {
		pb, pres := consoleGet(t, c, base, progress)
		if strings.HasPrefix(pres.Request.URL.Path, "/lighthouses/lh_") {
			lhPath = pres.Request.URL.Path
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("claim never completed; stuck at %s:\n%s", pres.Request.URL.Path, pb)
		}
		time.Sleep(100 * time.Millisecond)
	}
	page, _ = consoleGet(t, c, base, lhPath)
	if !strings.Contains(page, "Transfer endpoint") || !strings.Contains(page, "claimed") {
		t.Fatalf("lighthouse page after claim = %q", page)
	}

	// With a lighthouse and no invite, the overview prompts for an invite.
	if b := overview(); !strings.Contains(b, "Create an invite for family") {
		t.Fatalf("lighthouse-only overview = %q", b)
	}

	// Create the invite; the console presents its link exactly once.
	page, _ = consoleGet(t, c, base, "/invites")
	csrf = csrfFrom(t, page)
	body, ires := consolePost(t, c, base, "/invites", url.Values{"network": {"family"}, "name": {"laptop"}, "groups": {"friends"}, "days": {"1"}, "csrf": {csrf}})
	if !strings.Contains(body, "Share this link now") || !strings.Contains(body, "cannot be shown again") {
		t.Fatalf("one-shot invite view = %q", body)
	}
	m := inviteRE.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("invite view lacks the link:\n%s", body)
	}
	joinLink := html.UnescapeString(m[1])

	// A refresh never shows the link again.
	page, _ = consoleGet(t, c, base, ires.Request.URL.Path)
	if strings.Contains(page, joinLink) {
		t.Fatal("invite link leaked on refresh")
	}
	if !strings.Contains(page, "cannot be shown again") {
		t.Fatalf("refreshed invite view = %q", page)
	}

	// The overview moved past the invite step.
	if b := overview(); !strings.Contains(b, "Provisioning is complete") {
		t.Fatalf("provisioned overview = %q", b)
	}

	// Enroll a real device with the one-shot link.
	inv, err := invite.Parse(joinLink, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.agent.Join(ctx, joinLink, agent.JoinOptions{
		Yes: true, ExpectedControlPlane: inv.ControlPlaneFingerprint, ExpectedCA: inv.CAFingerprint,
	}); err != nil {
		t.Fatalf("agent join with the console link: %v", err)
	}

	// The enrolled host appears in the inventory with active status and
	// the guided step returns to inviting (the invite was consumed).
	waitFor(t, "host in listing", func() bool {
		b, _ := consoleGet(t, c, base, "/hosts")
		return strings.Contains(b, ">laptop<")
	})
	b := overview()
	if !strings.Contains(b, "Active hosts") || !strings.Contains(b, "Create an invite for family") {
		t.Fatalf("overview after enrollment = %q", b)
	}
	page, _ = consoleGet(t, c, base, "/hosts")
	hm := hostHrefRE.FindStringSubmatch(page)
	if hm == nil {
		t.Fatalf("hosts listing does not link the host detail:\n%s", page)
	}
	hostID := hm[1]

	// Change the groups; the console confirms the reissue.
	page, _ = consoleGet(t, c, base, "/hosts/"+hostID)
	csrf = csrfFrom(t, page)
	body, _ = consolePost(t, c, base, "/hosts/"+hostID+"/groups", url.Values{"groups": {"admin, friends"}, "csrf": {csrf}})
	if !strings.Contains(body, "certificate reissued") {
		t.Fatalf("groups change did not announce the reissue:\n%s", body)
	}
	if !strings.Contains(body, "value=\"admin, friends\"") {
		t.Fatalf("groups change did not stick:\n%s", body)
	}

	// Revoke the host behind the confirmation step.
	page, _ = consoleGet(t, c, base, "/hosts/"+hostID)
	csrf = csrfFrom(t, page)
	body, _ = consolePost(t, c, base, "/hosts/"+hostID+"/revoke", url.Values{"confirm": {"revoke"}, "csrf": {csrf}})
	if !strings.Contains(body, "network blocklist") {
		t.Fatalf("revocation did not state the blocklist consequence:\n%s", body)
	}
	page, _ = consoleGet(t, c, base, "/hosts/"+hostID)
	if !strings.Contains(page, ">revoked<") {
		t.Fatalf("host page after revoke = %q", page)
	}

	// The overview counts the revoked host.
	if b := overview(); !strings.Contains(b, "Revoked hosts") {
		t.Fatalf("overview after revocation = %q", b)
	}
}
