package integration

import (
	"context"
	"encoding/json"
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
	cfg := lighthouse.DefaultConfig(fmt.Sprintf("lh%d", len(s.lights)+1), "127.0.0.1")
	cfg.ClaimPort = claimPort
	cfg.ClaimAddr = fmt.Sprintf("127.0.0.1:%d", claimPort)
	cfg.AdminAddr = fmt.Sprintf("127.0.0.1:%d", ladminPort)
	cfg.TransferPortStart, cfg.TransferPortEnd = transferPort, transferPort+3
	cfg.UDPPortStart, cfg.UDPPortEnd = 4246, 4249
	if err := cfg.Save(lighthouse.Layout(ldir).ConfigPath); err != nil {
		t.Fatal(err)
	}
	inst, err := lighthouse.OpenOrInitialize(ldir)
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
	claimJobRE = regexp.MustCompile(`data-claim-job="(claim_[A-Za-z0-9]+)"`)
	hostIDRE   = regexp.MustCompile(`id="host-(host_[A-Za-z0-9]+)"`)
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

// consolePost submits a form and follows redirects like a browser. Console
// responses mandate Referrer-Policy: no-referrer, so browsers send an opaque
// Origin: null with Sec-Fetch-Site: same-origin on same-origin form posts.
func consolePost(t *testing.T, c *http.Client, base, path string, form url.Values) (string, *http.Response) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, base+path, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "null")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	res, err := c.Do(req)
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

// claimStatus polls the console's same-origin claim-status endpoint the way
// the console script does and reports the terminal state, the claimed
// lighthouse id, or the rejection message.
func claimStatus(t *testing.T, c *http.Client, base, job string) (state, lighthouseID, errMsg string) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		res, err := c.Get(base + "/claims/" + job + "/status")
		if err != nil {
			t.Fatalf("claim status: %v", err)
		}
		b, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil {
			t.Fatalf("claim status body: %v", err)
		}
		var st struct {
			State        string `json:"state"`
			Error        string `json:"error"`
			LighthouseID string `json:"lighthouse_id"`
		}
		if err := json.Unmarshal(b, &st); err != nil {
			t.Fatalf("claim status %s: %v (%s)", res.Status, err, b)
		}
		if st.State != "pending" {
			return st.State, st.LighthouseID, st.Error
		}
		if time.Now().After(deadline) {
			t.Fatalf("claim never completed: %s", b)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// TestConsoleProvisioningWalk drives the single-page console over real HTTP
// the way an administrator's browser would: TOTP sign-in, CSRF-carrying
// forms, the guided overview, an asynchronous claim against a real
// lighthouse polled in place, the one-shot invite link, enrollment of a
// real agent, a group change, and revocation — every step on one page, with
// mutations landing back at their anchors.
func TestConsoleProvisioningWalk(t *testing.T) {
	s := newStack(t)
	ctx := context.Background()
	base := "http://" + s.adminAddr

	claimLink := addAutoAcceptLighthouse(t, s)

	// The unauthenticated console redirects to sign-in.
	c := consoleBrowser(t)
	body, res := consoleGet(t, c, base, "/")
	if !strings.Contains(res.Request.URL.Path, "/login") {
		t.Fatalf("unauthenticated console landed on %s", res.Request.URL.Path)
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
		t.Fatalf("signed-in console = %q", body)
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

	// Create the network through the explicit form. The redirect lands at
	// the new network's section anchor.
	csrf := csrfFrom(t, overview())
	body, res = consolePost(t, c, base, "/networks", url.Values{"name": {"family"}, "groups": {"admin, friends"}, "csrf": {csrf}})
	if !strings.Contains(body, ">family<") || !strings.Contains(res.Request.URL.Fragment, "network-family") {
		t.Fatalf("console after create = %q (at %s)", body, res.Request.URL.String())
	}

	// With a network but no lighthouse, the overview blocks visibly.
	if b := overview(); !strings.Contains(b, "Claim a lighthouse for family") || !strings.Contains(b, "unavailable until a lighthouse is claimed") {
		t.Fatalf("no-lighthouse overview = %q", b)
	}

	// Claim the lighthouse through the console's asynchronous form. The
	// redirect lands at the network's section with the in-place progress
	// panel; the claim is polled like the console script does.
	csrf = csrfFrom(t, overview())
	body, res = consolePost(t, c, base, "/lighthouses/claim", url.Values{"network": {"family"}, "link": {claimLink}, "csrf": {csrf}})
	if !strings.Contains(res.Request.URL.Fragment, "network-family") {
		t.Fatalf("claim redirect landed at %s", res.Request.URL.String())
	}
	jm := claimJobRE.FindStringSubmatch(body)
	if jm == nil {
		t.Fatalf("claim progress panel missing from the section:\n%s", body)
	}
	state, lhID, errMsg := claimStatus(t, c, base, jm[1])
	if state != "done" {
		t.Fatalf("claim state = %s, error = %q", state, errMsg)
	}
	// The claimed lighthouse renders as an expandable row in the section.
	waitFor(t, "claimed lighthouse row", func() bool {
		b, _ := consoleGet(t, c, base, "/")
		return strings.Contains(b, `id="lighthouse-`+lhID+`"`)
	})
	page, _ := consoleGet(t, c, base, "/")
	if !strings.Contains(page, "Transfer endpoint") || !strings.Contains(page, "Underlay address") {
		t.Fatalf("console after claim = %q", page)
	}

	// With a lighthouse and no invite, the overview prompts for an invite.
	if b := overview(); !strings.Contains(b, "Create an invite for family") {
		t.Fatalf("lighthouse-only overview = %q", b)
	}

	// Create the invite; the console presents its link exactly once in the
	// creating network's invites area.
	csrf = csrfFrom(t, overview())
	body, res = consolePost(t, c, base, "/invites", url.Values{"network": {"family"}, "name": {"laptop"}, "groups": {"friends"}, "days": {"1"}, "csrf": {csrf}})
	if !strings.Contains(body, "Share this invite link now") || !strings.Contains(body, "cannot be shown again") {
		t.Fatalf("one-shot invite panel = %q (at %s)", body, res.Request.URL.String())
	}
	m := inviteRE.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("invite panel lacks the link:\n%s", body)
	}
	joinLink := html.UnescapeString(m[1])

	// A reload never shows the link again.
	page, _ = consoleGet(t, c, base, "/")
	if strings.Contains(page, joinLink) {
		t.Fatal("invite link leaked on reload")
	}
	if !strings.Contains(page, "cannot be retrieved later") {
		t.Fatalf("reloaded console lacks the one-shot notice: %q", page)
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

	// The enrolled host appears in its network section with active status
	// and the guided step returns to inviting (the invite was consumed).
	waitFor(t, "host in section", func() bool {
		b, _ := consoleGet(t, c, base, "/")
		return strings.Contains(b, ">laptop<")
	})
	b := overview()
	if !strings.Contains(b, "Active hosts") || !strings.Contains(b, "Create an invite for family") {
		t.Fatalf("overview after enrollment = %q", b)
	}
	hm := hostIDRE.FindStringSubmatch(b)
	if hm == nil {
		t.Fatalf("console does not anchor the host row:\n%s", b)
	}
	hostID := hm[1]

	// Change the groups; the console confirms the reissue at the host's
	// anchor.
	csrf = csrfFrom(t, overview())
	body, res = consolePost(t, c, base, "/hosts/"+hostID+"/groups", url.Values{"groups": {"admin, friends"}, "csrf": {csrf}})
	if !strings.Contains(body, "certificate reissued") {
		t.Fatalf("groups change did not announce the reissue (at %s):\n%s", res.Request.URL.String(), body)
	}
	if !strings.Contains(body, `value="admin, friends"`) {
		t.Fatalf("groups change did not stick:\n%s", body)
	}

	// Revoke the host behind the confirmation step.
	csrf = csrfFrom(t, overview())
	body, _ = consolePost(t, c, base, "/hosts/"+hostID+"/revoke", url.Values{"confirm": {"revoke"}, "csrf": {csrf}})
	if !strings.Contains(body, "network blocklist") {
		t.Fatalf("revocation did not state the blocklist consequence:\n%s", body)
	}
	page, _ = consoleGet(t, c, base, "/")
	if !strings.Contains(page, ">revoked<") {
		t.Fatalf("host row after revoke = %q", page)
	}

	// The overview counts the revoked host.
	if b := overview(); !strings.Contains(b, "Revoked hosts") {
		t.Fatalf("overview after revocation = %q", b)
	}
}
