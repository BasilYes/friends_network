package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/auth"
)

// newAdminMux builds the loopback admin UI around a fresh service without
// starting any listener.
func newAdminMux(t *testing.T) (*Service, *http.ServeMux) {
	t.Helper()
	svc := newTestService(t)
	srv := NewServer(svc)
	mux := http.NewServeMux()
	srv.adminRoutes(mux)
	return svc, mux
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
func loginCookie(t *testing.T, mux *http.ServeMux, svc *Service) *http.Cookie {
	t.Helper()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, loginPost("password123", totpFor(t, svc)))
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

func TestAdminRedirectsUnauthenticatedToLogin(t *testing.T) {
	_, mux := newAdminMux(t)
	for _, path := range []string{"/", "/networks", "/invites", "/audit", "/hosts/revoke"} {
		t.Run(path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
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
	svc, mux := newAdminMux(t)
	ctx := context.Background()

	t.Run("wrong password", func(t *testing.T) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, loginPost("not-the-password", totpFor(t, svc)))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "invalid password or code") {
			t.Fatalf("body = %q", rec.Body.String())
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
		mux.ServeHTTP(rec, loginPost("password123", wrongTOTPCode(t, svc)))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", rec.Code)
		}
	})
}

func TestAdminLoginGrantsSession(t *testing.T) {
	svc, mux := newAdminMux(t)
	ctx := context.Background()
	cookie := loginCookie(t, mux, svc)

	// The session is a real store row.
	if _, err := svc.Store().GetSession(ctx, cookie.Value); err != nil {
		t.Fatalf("session missing from store: %v", err)
	}

	// Protected routes succeed with the session cookie.
	for _, path := range []string{"/", "/audit"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie.Value})
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s with session: status %d, want 200", path, rec.Code)
		}
	}

	// A bogus session cookie is rejected.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "sess_bogus"})
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("bogus session status = %d, want 303", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/login" {
		t.Fatalf("location = %q, want /login", loc)
	}
}

func TestAdminLogoutRevokesSession(t *testing.T) {
	svc, mux := newAdminMux(t)
	ctx := context.Background()
	cookie := loginCookie(t, mux, svc)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/logout", nil)
	req.AddCookie(cookie)
	mux.ServeHTTP(rec, req)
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
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(cookie)
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
		t.Fatalf("revoked cookie still works: status %d location %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestAdminLoginRateLimited(t *testing.T) {
	svc, mux := newAdminMux(t)
	correct := totpFor(t, svc)

	// Ten failing attempts are answered, then the limiter refuses any
	// further attempt from the same address, even with correct credentials.
	for i := 0; i < 10; i++ {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, loginPost("wrong-password", correct))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: status %d, want 401", i, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, loginPost("password123", correct))
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "too many login attempts") {
		t.Fatalf("body = %q", rec.Body.String())
	}
}

func TestAdminFormActions(t *testing.T) {
	svc, mux := newAdminMux(t)
	ctx := context.Background()
	cookie := loginCookie(t, mux, svc)
	post := func(path string, form url.Values) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(cookie)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, r)
		return rec
	}

	t.Run("create network", func(t *testing.T) {
		rec := post("/networks", url.Values{"name": {"friends"}, "groups": {"alpha, beta"}})
		if rec.Code != http.StatusSeeOther || !strings.Contains(rec.Header().Get("Location"), "message=") {
			t.Fatalf("status %d location %q", rec.Code, rec.Header().Get("Location"))
		}
		n, err := svc.Store().GetNetworkByName(ctx, "friends")
		if err != nil {
			t.Fatal(err)
		}
		if len(n.Groups) != 2 || n.Groups[0] != "alpha" || n.Groups[1] != "beta" {
			t.Fatalf("groups = %v", n.Groups)
		}
	})

	t.Run("delete host-free network", func(t *testing.T) {
		now := time.Now()
		bare := Network{ID: newID("nw"), ProviderID: svc.provider.ID, Name: "bare",
			PrefixV4: "10.90.0.0/24", PrefixV6: "fd90::/64", Revision: 1, CreatedAt: now}
		if err := svc.Store().CreateNetwork(ctx, bare); err != nil {
			t.Fatal(err)
		}
		rec := post("/networks/delete", url.Values{"id": {bare.ID}})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
		if !strings.Contains(rec.Header().Get("Location"), "message=network+deleted") {
			t.Fatalf("location = %q", rec.Header().Get("Location"))
		}
		if _, err := svc.Store().GetNetwork(ctx, bare.ID); err == nil {
			t.Fatal("network still present after delete")
		}
	})

	t.Run("delete network created through service", func(t *testing.T) {
		n, err := svc.CreateNetwork(ctx, "with-ca", nil)
		if err != nil {
			t.Fatal(err)
		}
		rec := post("/networks/delete", url.Values{"id": {n.ID}})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
		if !strings.Contains(rec.Header().Get("Location"), "message=network+deleted") {
			t.Fatalf("location = %q", rec.Header().Get("Location"))
		}
		if _, err := svc.Store().GetNetwork(ctx, n.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("network still present after delete: %v", err)
		}
	})

	t.Run("invites page renders", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodGet, "/invites?network=friends", nil)
		r.AddCookie(cookie)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, r)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "Invites for friends") {
			t.Fatalf("body = %q", rec.Body.String())
		}
	})

	t.Run("delete unknown network id is idempotent", func(t *testing.T) {
		rec := post("/networks/delete", url.Values{"id": {"nw_nope"}})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
		// Deleting a row that does not exist affects zero rows and is not an
		// error, so the handler reports success.
		if !strings.Contains(rec.Header().Get("Location"), "message=network+deleted") {
			t.Fatalf("location = %q", rec.Header().Get("Location"))
		}
	})

	// The remaining form handlers surface service errors as redirects.
	errorCases := []struct {
		name string
		path string
		form url.Values
	}{
		{"invite create without lighthouse", "/invites", url.Values{"network": {"friends"}, "days": {"7"}}},
		{"invite revoke unknown", "/invites/revoke", url.Values{"id": {"inv_nope"}}},
		{"host revoke unknown", "/hosts/revoke", url.Values{"id": {"host_nope"}}},
		{"host groups unknown", "/hosts/groups", url.Values{"id": {"host_nope"}, "groups": {"admin"}}},
		{"ca rotate unknown network", "/cas/rotate", url.Values{"network": {"nope"}}},
		{"ca retire unknown network", "/cas/retire", url.Values{"network": {"nope"}}},
		{"lighthouse revoke unknown", "/lighthouses/revoke", url.Values{"id": {"lh_nope"}}},
	}
	for _, tt := range errorCases {
		t.Run(tt.name, func(t *testing.T) {
			rec := post(tt.path, tt.form)
			if rec.Code != http.StatusSeeOther {
				t.Fatalf("status = %d, want 303", rec.Code)
			}
			if !strings.Contains(rec.Header().Get("Location"), "error=") {
				t.Fatalf("location = %q, want an error redirect", rec.Header().Get("Location"))
			}
		})
	}
}
