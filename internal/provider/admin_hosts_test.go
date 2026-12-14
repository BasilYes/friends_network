package provider

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestAdminHostsInNetworkSections covers status visibility, expiry
// warnings, and last-seen and applied-revision columns on the console's
// per-network host rows. Every network's hosts are visible by scrolling;
// a host never appears in another network's section.
func TestAdminHostsInNetworkSections(t *testing.T) {
	f := seedConsole(t)
	ctx := context.Background()
	now := time.Now()
	ca, err := f.svc.store.GetActiveCA(ctx, f.net.ID)
	if err != nil {
		t.Fatal(err)
	}
	dev, err := f.svc.store.UpsertDevice(ctx, Device{ID: newID("dev"), ProviderID: f.svc.provider.ID,
		APIPubKey: "listing-device-key", Name: "inventory", OS: "linux", Arch: "amd64", AgentVersion: "test",
		CreatedAt: now, LastSeen: now})
	if err != nil {
		t.Fatal(err)
	}

	mkHost := func(name string, lastSeen time.Time, notAfter time.Time, revoked bool) Host {
		h := Host{ID: newID("host"), NetworkID: f.net.ID, DeviceID: dev.ID, Name: name,
			CAID: ca.ID, CertFingerprint: "fp-" + name, CertNotBefore: now.Add(-time.Hour), CertNotAfter: notAfter,
			LastSeen: lastSeen, CreatedAt: now, UpdatedAt: now}
		if revoked {
			r := now.Add(-time.Minute)
			h.RevokedAt = &r
		}
		return h
	}
	hosts := []Host{
		mkHost("fresh-laptop", now, now.Add(90*24*time.Hour), false),
		mkHost("quiet-nas", now.Add(-3*time.Hour), now.Add(90*24*time.Hour), false),
		mkHost("ending-tab", now.Add(-3*time.Hour), now.Add(5*24*time.Hour), false),
		mkHost("banned-iot", now, now.Add(90*24*time.Hour), false),
	}
	for _, h := range hosts {
		if err := f.svc.store.CreateHost(ctx, h); err != nil {
			t.Fatal(err)
		}
	}
	// CreateHost starts every host live; revoke one through the store the
	// way the service does.
	if err := f.svc.store.RevokeHost(ctx, hosts[len(hosts)-1].ID); err != nil {
		t.Fatal(err)
	}

	rec := consoleGet(f.h, f.cookie, "/")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := bodyOf(rec)
	family := sectionOf(t, body, "network-family")
	// Stale and revoked rows are distinguishable from active ones.
	for _, status := range []string{"active", "stale", "revoked"} {
		if !strings.Contains(family, ">"+status+"<") {
			t.Errorf("status %q not visible in the section", status)
		}
	}
	if !strings.Contains(family, "expiring") {
		t.Error("expiry warning not visible in the section")
	}
	if !strings.Contains(family, "Applied revision") || !strings.Contains(family, "Last seen") {
		t.Error("section lacks last-seen or applied-revision detail")
	}
	if !strings.Contains(family, "fresh-laptop") {
		t.Error("section lacks a seeded host row")
	}

	// Another network's host appears only in its own section.
	other, err := f.svc.CreateNetwork(ctx, "othernet", nil)
	if err != nil {
		t.Fatal(err)
	}
	otherCA, err := f.svc.store.GetActiveCA(ctx, other.ID)
	if err != nil {
		t.Fatal(err)
	}
	otherHost := Host{ID: newID("host"), NetworkID: other.ID, DeviceID: dev.ID, Name: "other-box",
		CAID: otherCA.ID, CertNotBefore: now, CertNotAfter: now.Add(90 * 24 * time.Hour), LastSeen: now, CreatedAt: now, UpdatedAt: now}
	if err := f.svc.store.CreateHost(ctx, otherHost); err != nil {
		t.Fatal(err)
	}

	rec = consoleGet(f.h, f.cookie, "/")
	if rec.Code != http.StatusOK {
		t.Fatalf("refreshed status = %d", rec.Code)
	}
	body = bodyOf(rec)
	if !strings.Contains(sectionOf(t, body, "network-othernet"), "other-box") {
		t.Error("other network's section misses its own host")
	}
	for _, name := range []string{"fresh-laptop", "quiet-nas", "laptop"} {
		if strings.Contains(sectionOf(t, body, "network-othernet"), name) {
			t.Errorf("other network's section still shows %q", name)
		}
	}
}

// TestAdminHostRowDetailAndGroups covers the expandable host row and the
// groups editor, which must confirm the certificate reissue and show the
// new expiry.
func TestAdminHostRowDetailAndGroups(t *testing.T) {
	f := seedConsole(t)
	ctx := context.Background()

	// Enroll a real host so its Nebula key is valid for a groups reissue.
	tok, _ := newStoreInvite(t, f.svc, f.net.ID, time.Now().Add(time.Hour))
	st, _ := mustEnroll(t, f.svc, f.net.ID, tok)
	hostID := st.Membership.HostID

	rec := consoleGet(f.h, f.cookie, "/")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := bodyOf(rec)
	family := sectionOf(t, body, "network-family")
	host, err := f.svc.store.GetHost(ctx, hostID)
	if err != nil {
		t.Fatal(err)
	}
	// The row is an expandable details element anchored at its id.
	if !strings.Contains(family, `<details class="row" id="host-`+hostID+`"`) {
		t.Fatalf("host row missing or not expandable: %q", family)
	}
	for _, want := range []string{
		host.CertFingerprint, "Overlay addresses", "Applied revision", "Transfer endpoint",
		"Groups", "Revoke host",
	} {
		if !strings.Contains(family, want) {
			t.Errorf("host row detail missing %q", want)
		}
	}
	for _, addr := range host.Addresses {
		if !strings.Contains(family, addr) {
			t.Errorf("host row detail missing address %q", addr)
		}
	}
	// The groups editor posts to the host's own route.
	if !strings.Contains(family, `action="/hosts/`+hostID+`/groups"`) {
		t.Error("groups editor missing or misrouted")
	}

	// Change the groups through the console; the redirect lands expanded
	// at the host's row.
	rec = consolePost(f.h, f.cookie, f.csrf, "/hosts/"+hostID+"/groups", mapForm("groups", "admin, friends"))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("groups status = %d", rec.Code)
	}
	loc := rec.Header().Get("Location")
	if anchorOf(t, loc) != "host-"+hostID {
		t.Fatalf("groups redirect = %q, want the host anchor", loc)
	}
	msg, errMsg := flashOf(t, loc)
	if errMsg != "" {
		t.Fatalf("groups change failed: %q", errMsg)
	}
	if !strings.Contains(msg, "certificate reissued") || !strings.Contains(msg, "new expiry 2") {
		t.Fatalf("groups change does not announce the reissue and new expiry: %q", msg)
	}

	// The reissued certificate carries the new groups and a new fingerprint.
	updated, err := f.svc.store.GetHost(ctx, hostID)
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.Groups) != 2 || updated.Groups[0] != "admin" {
		t.Fatalf("updated groups = %v", updated.Groups)
	}
	if updated.CertFingerprint == host.CertFingerprint {
		t.Fatal("certificate was not reissued: fingerprint unchanged")
	}

	// Following the redirect renders the outcome message next to the
	// host's section.
	rec = consoleGet(f.h, f.cookie, loc)
	family = sectionOf(t, bodyOf(rec), "network-family")
	if !strings.Contains(family, "certificate reissued") {
		t.Fatalf("reissue confirmation not visible at the host's section: %q", family)
	}
}

// TestAdminHostRevokeConfirmation covers the confirmation step: an
// unconfirmed request does not mutate, a confirmed one revokes and states
// the blocklist consequence at the host's row.
func TestAdminHostRevokeConfirmation(t *testing.T) {
	f := seedConsole(t)
	ctx := context.Background()
	tok, _ := newStoreInvite(t, f.svc, f.net.ID, time.Now().Add(time.Hour))
	st, _ := mustEnroll(t, f.svc, f.net.ID, tok)
	hostID := st.Membership.HostID

	t.Run("unconfirmed request does not mutate", func(t *testing.T) {
		rec := consolePost(f.h, f.cookie, f.csrf, "/hosts/"+hostID+"/revoke", mapForm("confirm", "nope"))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
		loc := rec.Header().Get("Location")
		if anchorOf(t, loc) != "host-"+hostID {
			t.Fatalf("location = %q, want the host anchor", loc)
		}
		if _, errMsg := flashOf(t, loc); errMsg == "" {
			t.Fatalf("unconfirmed revocation not flashed: %q", loc)
		}
		host, err := f.svc.store.GetHost(ctx, hostID)
		if err != nil {
			t.Fatal(err)
		}
		if host.RevokedAt != nil {
			t.Fatal("unconfirmed revocation mutated the host")
		}
	})

	t.Run("confirmed request revokes and states the blocklist", func(t *testing.T) {
		rec := consolePost(f.h, f.cookie, f.csrf, "/hosts/"+hostID+"/revoke", mapForm("confirm", "revoke"))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
		loc := rec.Header().Get("Location")
		if anchorOf(t, loc) != "host-"+hostID {
			t.Fatalf("location = %q, want the host anchor", loc)
		}
		msg, errMsg := flashOf(t, loc)
		if errMsg != "" {
			t.Fatalf("revocation failed: %q", errMsg)
		}
		if !strings.Contains(msg, "network blocklist") {
			t.Fatalf("revocation message lacks the blocklist consequence: %q", msg)
		}
		host, err := f.svc.store.GetHost(ctx, hostID)
		if err != nil {
			t.Fatal(err)
		}
		if host.RevokedAt == nil {
			t.Fatal("confirmed revocation did not revoke the host")
		}
		blocklist, err := f.svc.store.ListBlocklist(ctx, f.net.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(blocklist) == 0 {
			t.Fatal("revoked fingerprint missing from the network blocklist")
		}
	})
}
