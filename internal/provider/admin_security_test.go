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

