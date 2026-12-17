package integration

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/auth"
	"github.com/basilyes/friends_network/internal/provider"
)

type adminTransportProvider struct {
	svc  *provider.Service
	srv  *provider.Server
	addr string
}

func startAdminTransportProvider(t *testing.T, configure func(*provider.Config)) *adminTransportProvider {
	t.Helper()
	dir := t.TempDir()
	port := freePort(t)
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	if _, err := provider.Init(context.Background(), provider.InitOptions{
		Dir: dir, ProviderName: "Alice", AdminPassword: "password123", AdminAddr: addr,
	}); err != nil {
		t.Fatal(err)
	}
	if configure != nil {
		cfgPath := provider.Layout(dir).ConfigPath
		cfg, err := provider.LoadConfig(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		configure(cfg)
		if err := cfg.Save(cfgPath); err != nil {
			t.Fatal(err)
		}
	}
	svc, err := provider.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := provider.NewServer(svc)
	if err != nil {
		svc.Close()
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("provider server: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Errorf("provider server did not stop")
		}
		if err := svc.Close(); err != nil {
			t.Errorf("close provider: %v", err)
		}
	})
	waitPort(t, port)
	return &adminTransportProvider{svc: svc, srv: srv, addr: addr}
}

func adminTOTP(t *testing.T, svc *provider.Service) string {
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

func adminResponseBody(t *testing.T, res *http.Response) string {
	t.Helper()
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAdminTransportHTTPSByDefault(t *testing.T) {
	ctx := context.Background()
	p := startAdminTransportProvider(t, nil)
	info, err := p.srv.PrepareAdmin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !info.HTTPS || !strings.HasPrefix(info.Fingerprint, "sha256:") || len(info.SANs) == 0 {
		t.Fatalf("prepared admin transport = %+v", info)
	}

	client := &http.Client{
		Transport: &http.Transport{TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true, // self-signed admin certificate under test
			MinVersion:         tls.VersionTLS12,
		}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       10 * time.Second,
	}
	defer client.CloseIdleConnections()
	base := "https://" + p.addr

	res, err := client.Get(base + "/login")
	if err != nil {
		t.Fatalf("GET /login over HTTPS: %v", err)
	}
	body := adminResponseBody(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET /login status = %d", res.StatusCode)
	}
	if res.TLS == nil {
		t.Fatal("provider admin response was not TLS")
	}
	if got := res.Header.Get("Strict-Transport-Security"); got != "max-age=31536000" {
		t.Fatalf("Strict-Transport-Security = %q", got)
	}
	if !strings.Contains(body, "Sign in") {
		t.Fatalf("sign-in page body = %q", body)
	}

	form := url.Values{"password": {"password123"}, "totp": {adminTOTP(t, p.svc)}}
	req, err := http.NewRequest(http.MethodPost, base+"/login", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", base)
	res, err = client.Do(req)
	if err != nil {
		t.Fatalf("POST /login over HTTPS: %v", err)
	}
	loginBody := adminResponseBody(t, res)
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("login status = %d, want 303 (body %q)", res.StatusCode, loginBody)
	}
	if loc := res.Header.Get("Location"); loc != "/" {
		t.Fatalf("login Location = %q, want relative /", loc)
	}
	if got := res.Header.Get("Strict-Transport-Security"); got != "max-age=31536000" {
		t.Fatalf("login Strict-Transport-Security = %q", got)
	}
	var session *http.Cookie
	for _, c := range res.Cookies() {
		if c.Name == "friendsnet_session" && c.Value != "" {
			session = c
		}
	}
	if session == nil || !session.Secure || !session.HttpOnly {
		t.Fatalf("session cookie = %+v, want Secure HttpOnly", session)
	}

	req, err = http.NewRequest(http.MethodGet, base+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(session)
	res, err = client.Do(req)
	if err != nil {
		t.Fatalf("GET console over HTTPS: %v", err)
	}
	consoleBody := adminResponseBody(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("console status = %d", res.StatusCode)
	}
	if !strings.Contains(consoleBody, "Overview") {
		t.Fatalf("authenticated console body = %q", consoleBody)
	}
}

func TestAdminTransportHTTPProxyPublicURL(t *testing.T) {
	p := startAdminTransportProvider(t, func(c *provider.Config) {
		off := false
		c.AdminTLS = &off
		c.AdminPublicURL = "https://console.example.test"
	})

	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       10 * time.Second,
	}
	defer client.CloseIdleConnections()
	base := "http://" + p.addr

	res, err := client.Get(base + "/login")
	if err != nil {
		t.Fatalf("GET /login over HTTP: %v", err)
	}
	body := adminResponseBody(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET /login status = %d", res.StatusCode)
	}
	if res.TLS != nil {
		t.Fatal("plaintext proxy listener unexpectedly negotiated TLS")
	}
	if got := res.Header.Get("Strict-Transport-Security"); got != "max-age=31536000" {
		t.Fatalf("Strict-Transport-Security = %q", got)
	}
	if !strings.Contains(body, "Sign in") {
		t.Fatalf("sign-in page body = %q", body)
	}

	login := func(origin string) *http.Response {
		t.Helper()
		form := url.Values{"password": {"password123"}, "totp": {adminTOTP(t, p.svc)}}
		req, err := http.NewRequest(http.MethodPost, base+"/login", strings.NewReader(form.Encode()))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", origin)
		res, err := client.Do(req)
		if err != nil {
			t.Fatalf("POST /login with Origin %q: %v", origin, err)
		}
		return res
	}

	res = login("https://console.example.test")
	loginBody := adminResponseBody(t, res)
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("proxy-origin login status = %d, want 303 (body %q)", res.StatusCode, loginBody)
	}
	if loc := res.Header.Get("Location"); loc != "/" {
		t.Fatalf("login Location = %q, want relative /", loc)
	}
	if got := res.Header.Get("Strict-Transport-Security"); got != "max-age=31536000" {
		t.Fatalf("login Strict-Transport-Security = %q", got)
	}
	var session *http.Cookie
	for _, c := range res.Cookies() {
		if c.Name == "friendsnet_session" && c.Value != "" {
			session = c
		}
	}
	if session == nil || !session.Secure || !session.HttpOnly {
		t.Fatalf("session cookie = %+v, want Secure HttpOnly", session)
	}

	// The request-host origin and a foreign origin are both rejected because
	// admin_public_url is the effective console origin.
	for _, origin := range []string{base, "https://evil.example.test"} {
		res = login(origin)
		_ = adminResponseBody(t, res)
		if res.StatusCode != http.StatusForbidden {
			t.Fatalf("origin %q status = %d, want 403", origin, res.StatusCode)
		}
	}
}
