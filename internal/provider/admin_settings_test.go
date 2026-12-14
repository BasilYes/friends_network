package provider

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestAdminSettingsArea covers the fingerprint display and the live-session
// listing in the console's settings section.
func TestAdminSettingsArea(t *testing.T) {
	f := seedConsole(t)
	ctx := context.Background()
	now := time.Now()

	// A second live session, an expired one, and a revoked one.
	live := Session{ID: newID("sess"), ProviderID: f.svc.provider.ID, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	expired := Session{ID: newID("sess"), ProviderID: f.svc.provider.ID, CreatedAt: now.Add(-2 * time.Hour), ExpiresAt: now.Add(-time.Hour)}
	revoked := Session{ID: newID("sess"), ProviderID: f.svc.provider.ID, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	for _, sess := range []Session{live, expired, revoked} {
		if err := f.svc.store.CreateSession(ctx, sess); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.svc.store.RevokeSession(ctx, revoked.ID); err != nil {
		t.Fatal(err)
	}

	rec := consoleGet(f.h, f.cookie, "/")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	settings := sectionOf(t, bodyOf(rec), "settings")

	// The fingerprint matches the service identity.
	fp, _ := f.svc.Identity()
	if !strings.Contains(settings, fp) {
		t.Fatalf("settings section lacks the control-plane fingerprint %q", fp)
	}

	// Only live sessions are listed; the current one is marked.
	if !strings.Contains(settings, live.ID) {
		t.Fatal("live session missing from the listing")
	}
	if !strings.Contains(settings, f.cookie.Value) || !strings.Contains(settings, "this session") {
		t.Fatal("current session not marked in the listing")
	}
	if strings.Contains(settings, expired.ID) {
		t.Fatal("expired session listed as active")
	}
	if strings.Contains(settings, revoked.ID) {
		t.Fatal("revoked session listed as active")
	}

	// The identity rotation form names its consequences and requires typing.
	if !strings.Contains(settings, "invalidates every unused invite") {
		t.Fatal("rotation form does not name the invite consequence")
	}
	if !strings.Contains(settings, "must be re-claimed") {
		t.Fatal("rotation form does not name the lighthouse consequence")
	}
	if !strings.Contains(settings, `action="/settings/identity/rotate"`) {
		t.Fatal("rotation form missing")
	}
}

// TestAdminIdentityRotation covers the typed confirmation, the new
// fingerprint in the success message, and unused-invite invalidation.
func TestAdminIdentityRotation(t *testing.T) {
	f := seedConsole(t)
	ctx := context.Background()

	oldFP, _ := f.svc.Identity()

	t.Run("wrong typed value is refused", func(t *testing.T) {
		rec := consolePost(f.h, f.cookie, f.csrf, "/settings/identity/rotate", mapForm("confirm", "maybe"))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
		loc := rec.Header().Get("Location")
		if anchorOf(t, loc) != "settings" {
			t.Fatalf("location = %q, want the settings anchor", loc)
		}
		_, errMsg := flashOf(t, loc)
		if errMsg == "" || !strings.Contains(errMsg, "rotate") {
			t.Fatalf("location = %q", loc)
		}
		if fp, _ := f.svc.Identity(); fp != oldFP {
			t.Fatal("identity rotated despite a wrong typed value")
		}
	})

	t.Run("rotation names the new fingerprint and invalidates invites", func(t *testing.T) {
		// An unused invite must be invalidated by the rotation.
		inv := Invite{ID: newID("inv"), NetworkID: f.net.ID, TokenHash: "hash-rotation",
			ExpiresAt: time.Now().Add(24 * time.Hour), CreatedAt: time.Now()}
		if err := f.svc.store.CreateInvite(ctx, inv); err != nil {
			t.Fatal(err)
		}

		rec := consolePost(f.h, f.cookie, f.csrf, "/settings/identity/rotate", mapForm("confirm", "rotate"))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
		loc := rec.Header().Get("Location")
		if anchorOf(t, loc) != "settings" {
			t.Fatalf("location = %q, want the settings anchor", loc)
		}
		msg, errMsg := flashOf(t, loc)
		if errMsg != "" {
			t.Fatalf("rotation failed: %q", errMsg)
		}
		newFP, _ := f.svc.Identity()
		if newFP == oldFP {
			t.Fatal("identity was not rotated")
		}
		if !strings.Contains(msg, newFP) {
			t.Fatalf("success message lacks the new fingerprint: %q", msg)
		}
		if !strings.Contains(msg, "unused invites are invalidated") {
			t.Fatalf("success message lacks the consequences: %q", msg)
		}
		after, err := f.svc.store.GetInviteByID(ctx, inv.ID)
		if err != nil {
			t.Fatal(err)
		}
		if after.RevokedAt == nil {
			t.Fatal("unused invite survived the identity rotation")
		}
		// The settings area shows the new fingerprint.
		rec = consoleGet(f.h, f.cookie, "/")
		if !strings.Contains(sectionOf(t, bodyOf(rec), "settings"), newFP) {
			t.Fatal("settings area does not show the rotated fingerprint")
		}
	})
}

// TestAdminSessionRevocation covers revoking another session and revoking
// the current session, which signs the administrator out.
func TestAdminSessionRevocation(t *testing.T) {
	f := seedConsole(t)
	ctx := context.Background()

	t.Run("revoking another session", func(t *testing.T) {
		other := Session{ID: newID("sess"), ProviderID: f.svc.provider.ID,
			CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)}
		if err := f.svc.store.CreateSession(ctx, other); err != nil {
			t.Fatal(err)
		}
		rec := consolePost(f.h, f.cookie, f.csrf, "/settings/sessions/"+other.ID+"/revoke", mapForm("confirm", "revoke"))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
		loc := rec.Header().Get("Location")
		if anchorOf(t, loc) != "settings" {
			t.Fatalf("location = %q, want the settings anchor", loc)
		}
		if msg, _ := flashOf(t, loc); msg != "session revoked" {
			t.Fatalf("location = %q", loc)
		}
		// The revoked session no longer grants access.
		if _, err := f.svc.store.GetSession(ctx, other.ID); err == nil {
			t.Fatal("revoked session still live in the store")
		}
		// The current session still works.
		if rec := consoleGet(f.h, f.cookie, "/"); rec.Code != http.StatusOK {
			t.Fatalf("current session broken after revoking another: %d", rec.Code)
		}
	})

	t.Run("self-revocation signs out", func(t *testing.T) {
		rec := consolePost(f.h, f.cookie, f.csrf, "/settings/sessions/"+f.cookie.Value+"/revoke", mapForm("confirm", "revoke"))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
		if loc := rec.Header().Get("Location"); loc != "/login" {
			t.Fatalf("location = %q, want /login", loc)
		}
		cleared := false
		for _, c := range rec.Result().Cookies() {
			if c.Name == sessionCookie && c.MaxAge < 0 {
				cleared = true
			}
		}
		if !cleared {
			t.Fatal("self-revocation did not clear the session cookie")
		}
		if _, err := f.svc.store.GetSession(ctx, f.cookie.Value); err == nil {
			t.Fatal("self-revoked session still live")
		}
		if rec := consoleGet(f.h, f.cookie, "/"); rec.Code != http.StatusSeeOther {
			t.Fatalf("revoked session still works: %d", rec.Code)
		}
	})
}

// TestAdminAuditFiltering covers the action and actor filters, the visible
// active filters, and the retained window in the console's audit area.
func TestAdminAuditFiltering(t *testing.T) {
	f := seedConsole(t)
	ctx := context.Background()

	// Distinct entries to filter on. The targets are unique strings so the
	// assertions cannot be satisfied by page furniture (the action filter's
	// placeholder mentions an example action).
	if err := f.svc.store.Audit(ctx, "admin", "host.revoke", "target-host-a", map[string]any{"marker": "targeted"}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.store.Audit(ctx, "system", "network.create", "target-nw-b", nil); err != nil {
		t.Fatal(err)
	}

	auditOf := func(query string) string {
		t.Helper()
		rec := consoleGet(f.h, f.cookie, "/"+query)
		if rec.Code != http.StatusOK {
			t.Fatalf("audit view %q: status %d", query, rec.Code)
		}
		return sectionOf(t, bodyOf(rec), "audit")
	}

	t.Run("unfiltered view shows retained entries", func(t *testing.T) {
		audit := auditOf("")
		if !strings.Contains(audit, "target-host-a") || !strings.Contains(audit, "target-nw-b") {
			t.Fatalf("unfiltered view missing entries: %q", audit)
		}
		if strings.Contains(audit, "action: ") {
			t.Fatal("inactive filter shown as active")
		}
	})

	t.Run("action filter narrows and stays visible", func(t *testing.T) {
		audit := auditOf("?action=host.revoke")
		if !strings.Contains(audit, "target-host-a") {
			t.Fatal("filtered view missing the matching entry")
		}
		if strings.Contains(audit, "target-nw-b") {
			t.Fatal("filtered view shows a non-matching action")
		}
		if !strings.Contains(audit, "action: host.revoke") {
			t.Fatal("active action filter not visible")
		}
		// The filter survives in the form for adjustment.
		if !strings.Contains(audit, `value="host.revoke"`) {
			t.Fatal("filter value not preserved in the form")
		}
	})

	t.Run("actor filter narrows", func(t *testing.T) {
		audit := auditOf("?actor=system")
		if !strings.Contains(audit, "target-nw-b") {
			t.Fatal("actor filter missing the matching entry")
		}
		if strings.Contains(audit, "target-host-a") {
			t.Fatal("actor filter shows a non-matching entry")
		}
	})

	t.Run("entries outside the retained window are not shown", func(t *testing.T) {
		// Overflow the retained window; the oldest entries fall out.
		if err := f.svc.store.Audit(ctx, "system", "old.marker", "target-gone", nil); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < auditWindow; i++ {
			if err := f.svc.store.Audit(ctx, "system", "window.fill", "target-fill", nil); err != nil {
				t.Fatal(err)
			}
		}
		audit := auditOf("")
		if strings.Contains(audit, "target-gone") {
			t.Fatal("entry outside the retained window is shown")
		}
		if !strings.Contains(audit, "target-fill") {
			t.Fatal("entries inside the retained window are missing")
		}
	})
}
