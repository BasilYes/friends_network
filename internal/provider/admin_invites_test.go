package provider

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestAdminInvitesInNetworkSections covers the per-network invite listings
// with their status badges, and the create form's network select.
func TestAdminInvitesInNetworkSections(t *testing.T) {
	f := seedConsole(t)
	ctx := context.Background()
	now := time.Now()

	// A second network with its own invite exercises the section split.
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

	rec := consoleGet(f.h, f.cookie, "/")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := bodyOf(rec)
	family := sectionOf(t, body, "network-family")
	friends := sectionOf(t, body, "network-friends")

	// Only the network's own invites are listed in its section.
	if !strings.Contains(family, used.ID) {
		t.Fatalf("family section misses its invite: %q", family)
	}
	if strings.Contains(family, otherInv.ID) || strings.Contains(family, revoked.ID) {
		t.Fatal("family section shows another network's invite")
	}
	if !strings.Contains(friends, otherInv.ID) || !strings.Contains(friends, revoked.ID) {
		t.Fatalf("friends section misses its invites: %q", friends)
	}
	if strings.Contains(friends, used.ID) {
		t.Fatal("friends section shows the family invite")
	}
	// Status badges across both sections.
	for _, status := range []string{"used", "revoked", "usable"} {
		if !strings.Contains(body, ">"+status+"<") {
			t.Errorf("status %q not shown in a section", status)
		}
	}

	// Creation is scoped to a network select listing every network, never
	// free text.
	for _, sec := range []string{family, friends} {
		if !strings.Contains(sec, `<select id="invite-network-`) || !strings.Contains(sec, `name="network" required>`) {
			t.Fatal("invite creation lacks the network select")
		}
		if !strings.Contains(sec, `value="family"`) || !strings.Contains(sec, `value="friends"`) {
			t.Fatal("network select does not list the existing networks")
		}
	}
	// Listings do not imply that a link can be retrieved later.
	if !strings.Contains(body, "cannot be retrieved later") {
		t.Fatal("listing lacks the one-shot link notice")
	}
}

// TestAdminInviteCreateValidation covers the inline error rendering for the
// invite form: the error renders in the target network's invites area with
// the submitted values preserved.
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
	family := sectionOf(t, body, "network-family")
	if !strings.Contains(family, "flash-err") {
		t.Fatalf("create error not rendered in the section: %q", family)
	}
	// The submitted values survive for correction.
	if !strings.Contains(family, `value="laptop"`) || !strings.Contains(family, `value="friends"`) {
		t.Fatalf("submitted values not preserved: %q", family)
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

// TestAdminInviteOneShotPanel covers the one-shot presentation: the link
// shows once in the creating network's invites area with the warning and
// copy affordance, and any later load shows no link and no retrieval
// affordance.
func TestAdminInviteOneShotPanel(t *testing.T) {
	f := seedConsole(t)
	link := "friendsnet://join#example-payload"
	f.srv.holdInviteLink(f.invite.ID, link)

	// The creating load lands at the invite's anchor and shows the link in
	// the one-shot panel inside the network's invites area.
	rec := consoleGet(f.h, f.cookie, "/#invite-"+f.invite.ID)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := bodyOf(rec)
	family := sectionOf(t, body, "network-family")
	if !strings.Contains(family, "Share this invite link now") {
		t.Fatalf("one-shot panel missing from the invites area: %q", family)
	}
	if !strings.Contains(family, link) {
		t.Fatalf("creating load does not show the link: %q", family)
	}
	if !strings.Contains(family, "cannot be shown again") {
		t.Fatalf("panel lacks the one-shot warning: %q", family)
	}
	if !strings.Contains(family, `data-copy="#invite-link-`) {
		t.Fatalf("panel lacks the copy affordance: %q", family)
	}
	if !strings.Contains(family, `>usable<`) {
		t.Fatalf("section lacks the invite status: %q", family)
	}

	// A reload shows no link and no retrieval affordance.
	rec = consoleGet(f.h, f.cookie, "/")
	if rec.Code != http.StatusOK {
		t.Fatalf("reload status = %d", rec.Code)
	}
	body = bodyOf(rec)
	family = sectionOf(t, body, "network-family")
	if strings.Contains(body, link) {
		t.Fatal("reload leaked the invite link")
	}
	if strings.Contains(family, `data-copy="#invite-link-`) {
		t.Fatal("reload still offers a copy affordance for the link")
	}
	if strings.Contains(family, "Share this invite link now") {
		t.Fatal("reload still shows the one-shot panel")
	}
	// Identity, expiry, proposed name, groups, and status remain.
	for _, want := range []string{f.invite.ID, "Expires", "Status"} {
		if !strings.Contains(family, want) {
			t.Errorf("reload missing %q", want)
		}
	}
}

// TestAdminInviteRevokeConfirmation covers invite revocation behind
// confirmation, landing back at the invite's row.
func TestAdminInviteRevokeConfirmation(t *testing.T) {
	f := seedConsole(t)
	ctx := context.Background()

	t.Run("unconfirmed request does not mutate", func(t *testing.T) {
		rec := consolePost(f.h, f.cookie, f.csrf, "/invites/"+f.invite.ID+"/revoke", mapForm("confirm", "nope"))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
		loc := rec.Header().Get("Location")
		if anchorOf(t, loc) != "invite-"+f.invite.ID {
			t.Fatalf("location = %q, want the invite anchor", loc)
		}
		if _, errMsg := flashOf(t, loc); errMsg == "" {
			t.Fatalf("unconfirmed revocation not flashed: %q", loc)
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
		loc := rec.Header().Get("Location")
		if anchorOf(t, loc) != "invite-"+f.invite.ID {
			t.Fatalf("location = %q, want the invite anchor", loc)
		}
		if msg, _ := flashOf(t, loc); msg != "invite revoked" {
			t.Fatalf("location = %q, want the invite revoked message", loc)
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
