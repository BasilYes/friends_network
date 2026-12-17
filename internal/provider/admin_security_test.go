package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// TestAdminCSRFProtection covers the session-bound request token: a missing
// token, a token from another session, and a valid token.
func TestAdminCSRFProtection(t *testing.T) {
	svc, srv, h := newAdminConsole(t)
	ctx := context.Background()
	cookie := loginCookie(t, h, svc)

	mutate := func(csrf string) *httptest.ResponseRecorder {
		form := url.Values{"name": {"csrf-net"}}
		if csrf != "" {
			form.Set("csrf", csrf)
		}
		r := httptest.NewRequest(http.MethodPost, "/networks", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(cookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}

	t.Run("missing token is rejected", func(t *testing.T) {
		rec := mutate("")
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", rec.Code)
		}
		if !strings.Contains(bodyOf(rec), "invalid request token") {
			t.Fatalf("body = %q", bodyOf(rec))
		}
		if _, err := svc.Store().GetNetworkByName(ctx, "csrf-net"); err == nil {
			t.Fatal("rejected request still mutated state")
		}
	})

	t.Run("token from another session is rejected", func(t *testing.T) {
		// A second login gets a different session and therefore a
		// different token.
		other := loginCookie(t, h, svc)
		if other.Value == cookie.Value {
			t.Fatal("second login produced the same session")
		}
		rec := mutate(csrfFor(srv, other))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", rec.Code)
		}
		if _, err := svc.Store().GetNetworkByName(ctx, "csrf-net"); err == nil {
			t.Fatal("cross-session token still mutated state")
		}
	})

	t.Run("valid token proceeds", func(t *testing.T) {
		rec := mutate(csrfFor(srv, cookie))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303", rec.Code)
		}
		if _, err := svc.Store().GetNetworkByName(ctx, "csrf-net"); err != nil {
			t.Fatalf("valid token did not create the network: %v", err)
		}
	})

	t.Run("token is stable for the session and bound to it", func(t *testing.T) {
		if csrfFor(srv, cookie) != csrfFor(srv, cookie) {
			t.Fatal("token is not stable for a session")
		}
		other := loginCookie(t, h, svc)
		if csrfFor(srv, cookie) == csrfFor(srv, other) {
			t.Fatal("token is not session-bound")
		}
	})

	t.Run("GET requests do not need a token", func(t *testing.T) {
		if rec := consoleGet(h, cookie, "/"); rec.Code != http.StatusOK {
			t.Fatalf("GET with no token: status %d", rec.Code)
		}
	})
}

// TestAdminOriginCheck covers the defense-in-depth origin rejection: a
// state-changing request with a foreign Origin is rejected even with a valid
// token, while an opaque Origin: null proceeds only with same-origin Fetch
// Metadata.
func TestAdminOriginCheck(t *testing.T) {
	svc, srv, h := newAdminConsole(t)
	ctx := context.Background()
	cookie := loginCookie(t, h, svc)
	csrf := csrfFor(srv, cookie)

	post := func(name, origin, secFetchSite string) *httptest.ResponseRecorder {
		form := url.Values{"name": {name}}
		form.Set("csrf", csrf)
		r := httptest.NewRequest(http.MethodPost, "/networks", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if secFetchSite != "" {
			r.Header.Set("Sec-Fetch-Site", secFetchSite)
		}
		r.AddCookie(cookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}

	t.Run("foreign origin is rejected", func(t *testing.T) {
		rec := post("foreign-net", "http://evil.example", "")
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", rec.Code)
		}
		if _, err := svc.Store().GetNetworkByName(ctx, "foreign-net"); err == nil {
			t.Fatal("foreign-origin request still mutated state")
		}
	})

	t.Run("matching origin proceeds", func(t *testing.T) {
		rec := post("matching-net", "http://example.com", "")
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303 (body %q)", rec.Code, bodyOf(rec))
		}
		if _, err := svc.Store().GetNetworkByName(ctx, "matching-net"); err != nil {
			t.Fatalf("same-origin request was rejected: %v", err)
		}
	})

	t.Run("absent origin proceeds", func(t *testing.T) {
		rec := post("absent-net", "", "")
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303 (body %q)", rec.Code, bodyOf(rec))
		}
		if _, err := svc.Store().GetNetworkByName(ctx, "absent-net"); err != nil {
			t.Fatalf("absent-origin request was rejected: %v", err)
		}
	})

	t.Run("opaque origin with same-origin metadata proceeds", func(t *testing.T) {
		rec := post("opaque-net", "null", "same-origin")
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303 (body %q)", rec.Code, bodyOf(rec))
		}
		if _, err := svc.Store().GetNetworkByName(ctx, "opaque-net"); err != nil {
			t.Fatalf("opaque origin with same-origin metadata was rejected: %v", err)
		}
	})

	for _, tc := range []struct {
		name    string
		meta    string
		network string
	}{
		{"missing metadata", "", "opaque-missing-net"},
		{"same-site metadata", "same-site", "opaque-same-site-net"},
		{"cross-site metadata", "cross-site", "opaque-cross-site-net"},
		{"none metadata", "none", "opaque-none-net"},
	} {
		t.Run("opaque origin with "+tc.name+" is rejected", func(t *testing.T) {
			rec := post(tc.network, "null", tc.meta)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403 (body %q)", rec.Code, bodyOf(rec))
			}
			if _, err := svc.Store().GetNetworkByName(ctx, tc.network); err == nil {
				t.Fatal("rejected opaque-origin request still mutated state")
			}
		})
	}

	t.Run("login with opaque origin and same-origin metadata succeeds", func(t *testing.T) {
		r := loginPost("password123", totpFor(t, svc))
		r.Header.Set("Origin", "null")
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		res := rec.Result()
		if res.StatusCode != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303 (body %q)", res.StatusCode, bodyOf(rec))
		}
		for _, c := range res.Cookies() {
			if c.Name == sessionCookie && c.Value != "" {
				return
			}
		}
		t.Fatal("opaque-origin login did not set a session cookie")
	})
}

func findCookie(cookies []*http.Cookie, name string) *http.Cookie {
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// TestAdminTransportHardening covers effective-origin checks, HSTS, Secure
// cookies, and relative console URLs/redirects across direct HTTPS, an HTTPS
// reverse proxy (admin_public_url), and plaintext loopback.
func TestAdminTransportHardening(t *testing.T) {
	cases := []struct {
		name             string
		configure        func(*Config)
		requestHost      string
		wantHTTPS        bool
		wantHSTS         bool
		wantSecureCookie bool
		matchOrigin      string
		foreignOrigin    string
	}{
		{
			name: "direct HTTPS",
			configure: func(c *Config) {
				c.AdminTLS = boolRef(true)
				c.AdminPublicURL = ""
			},
			requestHost:      "example.com",
			wantHTTPS:        true,
			wantHSTS:         true,
			wantSecureCookie: true,
			matchOrigin:      "https://example.com",
			foreignOrigin:    "http://example.com",
		},
		{
			name: "HTTPS reverse proxy",
			configure: func(c *Config) {
				c.AdminTLS = boolRef(false)
				c.AdminPublicURL = "https://Console.Example.Test/"
			},
			requestHost:      "127.0.0.1:8444",
			wantHTTPS:        true,
			wantHSTS:         true,
			wantSecureCookie: true,
			matchOrigin:      "https://console.example.test",
			foreignOrigin:    "http://127.0.0.1:8444",
		},
		{
			name: "loopback plaintext",
			configure: func(c *Config) {
				c.AdminTLS = boolRef(false)
				c.AdminPublicURL = ""
			},
			requestHost:      "example.com",
			wantHTTPS:        false,
			wantHSTS:         false,
			wantSecureCookie: false,
			matchOrigin:      "http://example.com",
			foreignOrigin:    "https://example.com",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, srv, h := newAdminConsoleWithConfig(t, tc.configure)
			if got := srv.effectiveHTTPS(); got != tc.wantHTTPS {
				t.Fatalf("effectiveHTTPS() = %v, want %v", got, tc.wantHTTPS)
			}

			// The sign-in page and static assets carry HSTS on effective HTTPS.
			for _, path := range []string{"/login", "/assets/admin.css"} {
				r := httptest.NewRequest(http.MethodGet, path, nil)
				r.Host = tc.requestHost
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, r)
				if rec.Code != http.StatusOK {
					t.Fatalf("GET %s status = %d", path, rec.Code)
				}
				if got := rec.Header().Get("Strict-Transport-Security"); tc.wantHSTS && got != "max-age=31536000" {
					t.Fatalf("GET %s Strict-Transport-Security = %q", path, got)
				} else if !tc.wantHSTS && got != "" {
					t.Fatalf("GET %s sent HSTS %q on plaintext", path, got)
				}
				if rec.Header().Get("Content-Security-Policy") == "" {
					t.Fatalf("GET %s missing CSP", path)
				}
			}

			// Login with the effective origin succeeds and sets a Secure cookie
			// only when the effective connection is HTTPS. The redirect is
			// relative.
			login := loginPost("password123", totpFor(t, svc))
			login.Host = tc.requestHost
			login.Header.Set("Origin", tc.matchOrigin)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, login)
			if rec.Code != http.StatusSeeOther {
				t.Fatalf("login status = %d, want 303 (body %q)", rec.Code, bodyOf(rec))
			}
			if loc := rec.Header().Get("Location"); loc != "/" {
				t.Fatalf("login Location = %q, want relative /", loc)
			}
			if got := rec.Header().Get("Strict-Transport-Security"); tc.wantHSTS && got != "max-age=31536000" {
				t.Fatalf("login Strict-Transport-Security = %q", got)
			}
			cookie := findCookie(rec.Result().Cookies(), sessionCookie)
			if cookie == nil || cookie.Value == "" {
				t.Fatal("login did not set a session cookie")
			}
			if cookie.Secure != tc.wantSecureCookie {
				t.Fatalf("session cookie Secure = %v, want %v", cookie.Secure, tc.wantSecureCookie)
			}
			if !cookie.HttpOnly {
				t.Fatal("session cookie is not HttpOnly")
			}

			// A foreign origin is rejected before credentials or state change.
			bad := loginPost("password123", totpFor(t, svc))
			bad.Host = tc.requestHost
			bad.Header.Set("Origin", tc.foreignOrigin)
			badRec := httptest.NewRecorder()
			h.ServeHTTP(badRec, bad)
			if badRec.Code != http.StatusForbidden {
				t.Fatalf("foreign origin status = %d, want 403", badRec.Code)
			}
			if c := findCookie(badRec.Result().Cookies(), sessionCookie); c != nil && c.Value != "" {
				t.Fatal("rejected origin set a session cookie")
			}

			// State-changing requests accept the effective origin and redirect
			// relatively.
			csrf := csrfFor(srv, cookie)
			form := url.Values{"name": {"transport-net"}, "csrf": {csrf}}
			post := httptest.NewRequest(http.MethodPost, "/networks", strings.NewReader(form.Encode()))
			post.Host = tc.requestHost
			post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			post.Header.Set("Origin", tc.matchOrigin)
			post.AddCookie(cookie)
			postRec := httptest.NewRecorder()
			h.ServeHTTP(postRec, post)
			if postRec.Code != http.StatusSeeOther {
				t.Fatalf("mutation status = %d, want 303 (body %q)", postRec.Code, bodyOf(postRec))
			}
			loc := postRec.Header().Get("Location")
			if loc == "" || !strings.HasPrefix(loc, "/") || strings.Contains(loc, "://") {
				t.Fatalf("mutation Location = %q, want relative path", loc)
			}
			if _, err := svc.Store().GetNetworkByName(context.Background(), "transport-net"); err != nil {
				t.Fatalf("effective origin did not allow mutation: %v", err)
			}

			// Console pages keep relative URLs and do not embed the configured
			// scheme or host.
			page := httptest.NewRequest(http.MethodGet, "/", nil)
			page.Host = tc.requestHost
			page.AddCookie(cookie)
			pageRec := httptest.NewRecorder()
			h.ServeHTTP(pageRec, page)
			if pageRec.Code != http.StatusOK {
				t.Fatalf("console status = %d", pageRec.Code)
			}
			body := bodyOf(pageRec)
			if strings.Contains(body, "http://") || strings.Contains(body, "https://") {
				t.Fatalf("console page embeds an absolute origin")
			}
			if strings.Contains(body, tc.requestHost) || strings.Contains(body, "console.example.test") {
				t.Fatalf("console page embeds its host")
			}

			// Clearing the cookie on logout keeps the same Secure policy.
			logoutForm := url.Values{"csrf": {csrf}}
			logout := httptest.NewRequest(http.MethodPost, "/logout", strings.NewReader(logoutForm.Encode()))
			logout.Host = tc.requestHost
			logout.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			logout.Header.Set("Origin", tc.matchOrigin)
			logout.AddCookie(cookie)
			logoutRec := httptest.NewRecorder()
			h.ServeHTTP(logoutRec, logout)
			if logoutRec.Code != http.StatusSeeOther || logoutRec.Header().Get("Location") != "/login" {
				t.Fatalf("logout = %d %q", logoutRec.Code, logoutRec.Header().Get("Location"))
			}
			cleared := findCookie(logoutRec.Result().Cookies(), sessionCookie)
			if cleared == nil || cleared.MaxAge >= 0 {
				t.Fatal("logout did not clear the session cookie")
			}
			if cleared.Secure != tc.wantSecureCookie {
				t.Fatalf("cleared cookie Secure = %v, want %v", cleared.Secure, tc.wantSecureCookie)
			}
		})
	}
}

// TestAdminOpaqueOriginUnderEffectiveHTTPS keeps the opaque-origin Fetch
// Metadata rule unchanged for both direct HTTPS and proxy HTTPS.
func TestAdminOpaqueOriginUnderEffectiveHTTPS(t *testing.T) {
	modes := []struct {
		name      string
		configure func(*Config)
	}{
		{
			name: "direct HTTPS",
			configure: func(c *Config) {
				c.AdminTLS = boolRef(true)
				c.AdminPublicURL = ""
			},
		},
		{
			name: "HTTPS reverse proxy",
			configure: func(c *Config) {
				c.AdminTLS = boolRef(false)
				c.AdminPublicURL = "https://console.example.test"
			},
		},
	}
	for _, mode := range modes {
		t.Run(mode.name, func(t *testing.T) {
			t.Run("same-origin metadata proceeds", func(t *testing.T) {
				svc, _, h := newAdminConsoleWithConfig(t, mode.configure)
				r := loginPost("password123", totpFor(t, svc))
				r.Header.Set("Origin", "null")
				r.Header.Set("Sec-Fetch-Site", "same-origin")
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, r)
				if rec.Code != http.StatusSeeOther {
					t.Fatalf("status = %d, want 303 (body %q)", rec.Code, bodyOf(rec))
				}
				cookie := findCookie(rec.Result().Cookies(), sessionCookie)
				if cookie == nil || cookie.Value == "" || !cookie.Secure {
					t.Fatalf("opaque-origin login cookie = %+v, want Secure session", cookie)
				}
			})
			t.Run("missing metadata is rejected", func(t *testing.T) {
				svc, _, h := newAdminConsoleWithConfig(t, mode.configure)
				r := loginPost("password123", totpFor(t, svc))
				r.Header.Set("Origin", "null")
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, r)
				if rec.Code != http.StatusForbidden {
					t.Fatalf("status = %d, want 403", rec.Code)
				}
			})
		})
	}
}

// TestAdminSelfRevocationClearsSecureCookie covers the self-revocation cookie
// clearing path across transport modes.
func TestAdminSelfRevocationClearsSecureCookie(t *testing.T) {
	modes := []struct {
		name       string
		tls        *bool
		publicURL  string
		wantSecure bool
	}{
		{name: "direct HTTPS", tls: boolRef(true), wantSecure: true},
		{name: "HTTPS reverse proxy", tls: boolRef(false), publicURL: "https://console.example.test", wantSecure: true},
		{name: "loopback plaintext", tls: boolRef(false), wantSecure: false},
	}
	for _, mode := range modes {
		t.Run(mode.name, func(t *testing.T) {
			svc, srv, h := newAdminConsoleWithConfig(t, func(c *Config) {
				c.AdminTLS = mode.tls
				c.AdminPublicURL = mode.publicURL
			})
			cookie := loginCookie(t, h, svc)
			if cookie.Secure != mode.wantSecure {
				t.Fatalf("login cookie Secure = %v, want %v", cookie.Secure, mode.wantSecure)
			}
			rec := consolePost(h, cookie, csrfFor(srv, cookie),
				"/settings/sessions/"+cookie.Value+"/revoke", url.Values{"confirm": {"revoke"}})
			if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
				t.Fatalf("self-revocation = %d %q", rec.Code, rec.Header().Get("Location"))
			}
			cleared := findCookie(rec.Result().Cookies(), sessionCookie)
			if cleared == nil || cleared.MaxAge >= 0 {
				t.Fatal("self-revocation did not clear the session cookie")
			}
			if cleared.Secure != mode.wantSecure {
				t.Fatalf("cleared cookie Secure = %v, want %v", cleared.Secure, mode.wantSecure)
			}
		})
	}
}
