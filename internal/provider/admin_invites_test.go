package provider

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestAdminInvitesListing covers the global invite listing, the network
// filter, and the previously broken empty-network case: it must return a
// page, not an error redirect.
func TestAdminInvitesListing(t *testing.T) {
	f := seedConsole(t)
	ctx := context.Background()
	now := time.Now()

	// A second network with its own invite exercises the global listing.
	other, err := f.svc.CreateNetwork(ctx, "friends", nil)
	if err != nil {
		t.Fatal(err)
	}
	otherInv := Invite{ID: newID("inv"), NetworkID: other.ID, TokenHash: "hash2",
		ExpiresAt: now.Add(2 * 24 * time.Hour), CreatedAt: now}
	if err := f.svc.store.CreateInvite(ctx, otherInv); err != nil {
		t.Fatal(err)
	}
	// A used and a revoked invite exercise the status column.
	used := f.invite
	if _, err := f.svc.store.MarkInviteUsed(ctx, used.ID, "host_x"); err != nil {
		t.Fatal(err)
	}
	revoked := Invite{ID: newID("inv"), NetworkID: other.ID, TokenHash: "hash3",
		ExpiresAt: now.Add(2 * 24 * time.Hour), CreatedAt: now}
	if err := f.svc.store.CreateInvite(ctx, revoked); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.store.RevokeInvite(ctx, revoked.ID); err != nil {
		t.Fatal(err)
	}

	t.Run("empty network listing returns a page", func(t *testing.T) {
		rec := consoleGet(f.h, f.cookie, "/invites")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if loc := rec.Header().Get("Location"); loc != "" {
			t.Fatalf("listing redirected to %q", loc)
		}
		body := bodyOf(rec)
		// Invites from both networks are listed.
		if !strings.Contains(body, used.ID) || !strings.Contains(body, otherInv.ID) {
			t.Fatalf("global listing misses invites: %q", body)
		}
		for _, status := range []string{"used", "revoked", "usable"} {
			if !strings.Contains(body, ">"+status+"<") {
				t.Errorf("status %q not shown in listing", status)
			}
		}
	})

	t.Run("network filter narrows", func(t *testing.T) {
		rec := consoleGet(f.h, f.cookie, "/invites?network=friends")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
		body := bodyOf(rec)
		if !strings.Contains(body, otherInv.ID) {
			t.Fatal("filtered listing misses the friends invite")
		}
		if strings.Contains(body, used.ID) {
			t.Fatal("filtered listing still shows the family invite")
		}
	})

	t.Run("creation is scoped to a network select", func(t *testing.T) {
		rec := consoleGet(f.h, f.cookie, "/invites")
		body := bodyOf(rec)
		// The create form offers the existing networks, never free text.
		if !strings.Contains(body, `<select id="network" name="network" required>`) {
			t.Fatal("invite creation lacks the network select")
		}
		if !strings.Contains(body, `value="family"`) || !strings.Contains(body, `value="friends"`) {
			t.Fatal("network select does not list the existing networks")
		}
		// Listings do not imply that a link can be retrieved later.
		if !strings.Contains(body, "cannot be retrieved later") {
			t.Fatal("listing lacks the one-shot link notice")
		}
	})
}

// TestAdminInviteCreateValidation covers the inline error rendering for the
// invite form.
func TestAdminInviteCreateValidation(t *testing.T) {
	f := seedConsole(t)

	// Creating an invite for a network whose lighthouse is unreachable
	// fails; the error must render inline with the submitted values.
	rec := consolePost(f.h, f.cookie, f.csrf, "/invites", mapForm("network", "family", "name", "laptop", "groups", "friends", "days", "3"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "" {
		t.Fatalf("create error redirected to %q; must render inline", loc)
	}
	body := bodyOf(rec)
	if !strings.Contains(body, "flash-err") {
		t.Fatalf("create error not rendered: %q", body)
	}
	// The submitted values survive for correction.
	if !strings.Contains(body, `value="laptop"`) || !strings.Contains(body, `value="friends"`) {
		t.Fatalf("submitted values not preserved: %q", body)
	}

	// An invite requires a lighthouse at all: a network without one is
	// refused with the actionable message.
	if _, err := f.svc.CreateNetwork(context.Background(), "lonely", nil); err != nil {
		t.Fatal(err)
	}
	rec = consolePost(f.h, f.cookie, f.csrf, "/invites", mapForm("network", "lonely", "days", "1"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if !strings.Contains(bodyOf(rec), "no registered lighthouse") {
		t.Fatalf("missing-lighthouse error not rendered: %q", bodyOf(rec))
	}
}

// TestAdminInviteOneShotView covers the one-shot presentation: the link
// shows once with the warning and copy affordance, and any later view shows
// only the unavailable notice.
func TestAdminInviteOneShotView(t *testing.T) {
	f := seedConsole(t)
	link := "friendsnet://join#example-payload"
	f.srv.holdInviteLink(f.invite.ID, link)

	rec := consoleGet(f.h, f.cookie, "/invites/"+f.invite.ID)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := bodyOf(rec)
	if !strings.Contains(body, link) {
		t.Fatalf("first view does not show the link: %q", body)
	}
	if !strings.Contains(body, "cannot be shown again") {
		t.Fatalf("first view lacks the one-shot warning: %q", body)
	}
	if !strings.Contains(body, `data-copy="#invite-link"`) {
		t.Fatalf("first view lacks the copy affordance: %q", body)
	}
	if !strings.Contains(body, `>usable<`) {
		t.Fatalf("first view lacks the invite status: %q", body)
	}

	// A refresh or direct revisit never shows the link again.
	rec = consoleGet(f.h, f.cookie, "/invites/"+f.invite.ID)
	if rec.Code != http.StatusOK {
		t.Fatalf("revisit status = %d", rec.Code)
	}
	body = bodyOf(rec)
	if strings.Contains(body, link) {
		t.Fatal("revisit leaked the invite link")
	}
	if !strings.Contains(body, "cannot be shown again") {
		t.Fatalf("revisit lacks the unavailable notice: %q", body)
	}
	// Identity, expiry, proposed name, groups, and status remain.
	for _, want := range []string{f.invite.ID, "Expires", "Status"} {
		if !strings.Contains(body, want) {
			t.Errorf("revisit missing %q", want)
		}
	}
}

// TestAdminInviteRevokeConfirmation covers invite revocation behind
// confirmation.
func TestAdminInviteRevokeConfirmation(t *testing.T) {
	f := seedConsole(t)
	ctx := context.Background()

	t.Run("unconfirmed request does not mutate", func(t *testing.T) {
		rec := consolePost(f.h, f.cookie, f.csrf, "/invites/"+f.invite.ID+"/revoke", mapForm("confirm", "nope"))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
		if !strings.Contains(rec.Header().Get("Location"), "error=") {
			t.Fatalf("location = %q", rec.Header().Get("Location"))
		}
		inv, err := f.svc.store.GetInviteByID(ctx, f.invite.ID)
		if err != nil {
			t.Fatal(err)
		}
		if inv.RevokedAt != nil {
			t.Fatal("unconfirmed revocation mutated the invite")
		}
	})

	t.Run("confirmed request revokes", func(t *testing.T) {
		rec := consolePost(f.h, f.cookie, f.csrf, "/invites/"+f.invite.ID+"/revoke", mapForm("confirm", "revoke"))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
		if !strings.Contains(rec.Header().Get("Location"), "message=invite+revoked") {
			t.Fatalf("location = %q", rec.Header().Get("Location"))
		}
		inv, err := f.svc.store.GetInviteByID(ctx, f.invite.ID)
		if err != nil {
			t.Fatal(err)
		}
		if inv.RevokedAt == nil {
			t.Fatal("confirmed revocation did not revoke the invite")
		}
	})
}
