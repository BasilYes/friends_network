package provider

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestAdminNextProvisioningStep is the table-driven derivation test: every
// provisioning state transitions to the right guided step.
func TestAdminNextProvisioningStep(t *testing.T) {
	nw := func(id, name string) Network { return Network{ID: id, Name: name} }
	cases := []struct {
		name string
		sum  provisioningSummary
		want string
	}{
		{
			name: "fresh provider",
			sum:  provisioningSummary{},
			want: stepCreateNetwork,
		},
		{
			name: "network without a lighthouse",
			sum: provisioningSummary{Networks: []Network{nw("nw1", "family")},
				LighthouseSet: map[string]int{}, UsableInvites: map[string]int{}},
			want: stepClaimLighthouse,
		},
		{
			name: "network with a lighthouse and no invite",
			sum: provisioningSummary{Networks: []Network{nw("nw1", "family")},
				LighthouseSet: map[string]int{"nw1": 1}, UsableInvites: map[string]int{}},
			want: stepCreateInvite,
		},
		{
			name: "network with a usable invite",
			sum: provisioningSummary{Networks: []Network{nw("nw1", "family")},
				LighthouseSet: map[string]int{"nw1": 1}, UsableInvites: map[string]int{"nw1": 1}},
			want: stepInventory,
		},
		{
			name: "second network without a lighthouse blocks",
			sum: provisioningSummary{Networks: []Network{nw("nw1", "family"), nw("nw2", "friends")},
				LighthouseSet: map[string]int{"nw1": 1}, UsableInvites: map[string]int{"nw1": 1}},
			want: stepClaimLighthouse,
		},
		{
			name: "second network without an invite blocks",
			sum: provisioningSummary{Networks: []Network{nw("nw1", "family"), nw("nw2", "friends")},
				LighthouseSet: map[string]int{"nw1": 1, "nw2": 1}, UsableInvites: map[string]int{"nw1": 1}},
			want: stepCreateInvite,
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			got := nextProvisioningStep(tt.sum)
			if got.Kind != tt.want {
				t.Fatalf("step = %q (%s), want %q", got.Kind, got.Heading, tt.want)
			}
		})
	}
}

// TestAdminOverviewGuidesProvisioning walks a provider through the
// provisioning chain and asserts the overview's guided step and inventory
// badges change at each stage.
func TestAdminOverviewGuidesProvisioning(t *testing.T) {
	svc, srv, h := newAdminConsole(t)
	cookie := loginCookie(t, h, svc)
	ctx := context.Background()
	now := time.Now()

	overview := func() string {
		rec := consoleGet(h, cookie, "/")
		if rec.Code != http.StatusOK {
			t.Fatalf("overview status = %d", rec.Code)
		}
		return bodyOf(rec)
	}

	// Fresh provider: create a network.
	body := overview()
	if !strings.Contains(body, "Create your first network") {
		t.Fatalf("fresh overview step = %q", body)
	}

	// Network without a lighthouse: claim, and invites are visibly blocked.
	net, err := svc.CreateNetwork(ctx, "family", nil)
	if err != nil {
		t.Fatal(err)
	}
	body = overview()
	if !strings.Contains(body, "Claim a lighthouse for family") {
		t.Fatalf("no-lighthouse overview step = %q", body)
	}
	if !strings.Contains(body, "unavailable until a lighthouse is claimed") {
		t.Fatal("overview does not state that invites are unavailable")
	}

	// Network with a lighthouse and no invite: create an invite.
	lh := LighthouseRecord{ID: newID("lh"), NetworkID: net.ID, ProviderID: svc.provider.ID,
		IdentityPubKey: "identity", TLSPin: "pin", TransferPort: 20000, TransferAddress: "lh.example:20000",
		Status: "claimed", CreatedAt: now}
	if err := svc.store.CreateLighthouse(ctx, lh); err != nil {
		t.Fatal(err)
	}
	body = overview()
	if !strings.Contains(body, "Create an invite for family") {
		t.Fatalf("lighthouse-only overview step = %q", body)
	}

	// Usable invite: inventory becomes the step, with counts and badges.
	inv := Invite{ID: newID("inv"), NetworkID: net.ID, TokenHash: "hash", ExpiresAt: now.Add(24 * time.Hour), CreatedAt: now}
	if err := svc.store.CreateInvite(ctx, inv); err != nil {
		t.Fatal(err)
	}
	body = overview()
	if !strings.Contains(body, "Provisioning is complete") {
		t.Fatalf("provisioned overview step = %q", body)
	}

	// Enrolled hosts show up as counts with stale and expiring indicators.
	ca, err := svc.store.GetActiveCA(ctx, net.ID)
	if err != nil {
		t.Fatal(err)
	}
	dev, err := svc.store.UpsertDevice(ctx, Device{ID: newID("dev"), ProviderID: svc.provider.ID,
		APIPubKey: "device-key", Name: "inventory", OS: "linux", Arch: "amd64", AgentVersion: "test",
		CreatedAt: now, LastSeen: now})
	if err != nil {
		t.Fatal(err)
	}
	mkHost := func(name string, lastSeen time.Time, notAfter time.Time) Host {
		return Host{ID: newID("host"), NetworkID: net.ID, DeviceID: dev.ID, Name: name,
			CAID: ca.ID, CertNotBefore: now.Add(-time.Hour), CertNotAfter: notAfter,
			LastSeen: lastSeen, CreatedAt: now, UpdatedAt: now}
	}
	if err := svc.store.CreateHost(ctx, mkHost("laptop", now, now.Add(90*24*time.Hour))); err != nil {
		t.Fatal(err)
	}
	if err := svc.store.CreateHost(ctx, mkHost("stale-phone", now.Add(-3*time.Hour), now.Add(90*24*time.Hour))); err != nil {
		t.Fatal(err)
	}
	if err := svc.store.CreateHost(ctx, mkHost("old-tab", now.Add(-3*time.Hour), now.Add(5*24*time.Hour))); err != nil {
		t.Fatal(err)
	}
	gone := mkHost("gone", now, now.Add(90*24*time.Hour))
	if err := svc.store.CreateHost(ctx, gone); err != nil {
		t.Fatal(err)
	}
	// CreateHost starts every host live; revoke through the store.
	if err := svc.store.RevokeHost(ctx, gone.ID); err != nil {
		t.Fatal(err)
	}
	_ = srv
	body = overview()
	if !strings.Contains(body, "Stale hosts") || !strings.Contains(body, "Expiring certs") {
		t.Fatalf("overview lacks stale/expiring indicators: %q", body)
	}
	if !strings.Contains(body, "provisioned") {
		t.Fatal("overview network badges missing")
	}
}

// TestAdminNetworksCreate covers the explicit create form: validation errors
// render inline without redirect loops, and a success lands in the list.
func TestAdminNetworksCreate(t *testing.T) {
	svc, srv, h := newAdminConsole(t)
	cookie := loginCookie(t, h, svc)
	csrf := csrfFor(srv, cookie)

	t.Run("validation error renders inline", func(t *testing.T) {
		rec := consolePost(h, cookie, csrf, "/networks", mapForm("name", "   ", "groups", ""))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", rec.Code)
		}
		if loc := rec.Header().Get("Location"); loc != "" {
			t.Fatalf("validation error redirected to %q; must render inline", loc)
		}
		if !strings.Contains(bodyOf(rec), "network name is required") {
			t.Fatalf("validation error not rendered: %q", bodyOf(rec))
		}
	})

	t.Run("duplicate name renders inline and preserves input", func(t *testing.T) {
		if _, err := svc.CreateNetwork(context.Background(), "family", nil); err != nil {
			t.Fatal(err)
		}
		rec := consolePost(h, cookie, csrf, "/networks", mapForm("name", "family", "groups", "alpha, beta"))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", rec.Code)
		}
		if loc := rec.Header().Get("Location"); loc != "" {
			t.Fatalf("duplicate error redirected to %q; must render inline", loc)
		}
		body := bodyOf(rec)
		if !strings.Contains(body, "already exists") {
			t.Fatalf("duplicate error not rendered: %q", body)
		}
		// The submitted values survive for correction.
		if !strings.Contains(body, `value="family"`) || !strings.Contains(body, `value="alpha, beta"`) {
			t.Fatalf("submitted values not preserved: %q", body)
		}
	})

	t.Run("success appears in the list", func(t *testing.T) {
		rec := consolePost(h, cookie, csrf, "/networks", mapForm("name", "friends", "groups", "alpha, beta"))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
		if !strings.Contains(rec.Header().Get("Location"), "message=") {
			t.Fatalf("location = %q", rec.Header().Get("Location"))
		}
		rec = consoleGet(h, cookie, "/networks")
		if rec.Code != http.StatusOK {
			t.Fatalf("list status = %d", rec.Code)
		}
		body := bodyOf(rec)
		if !strings.Contains(body, ">friends<") {
			t.Fatalf("created network missing from list: %q", body)
		}
		// The explicit create form is a form, not free-text dashboard input.
		if !strings.Contains(body, `action="/networks"`) {
			t.Fatal("networks page lacks the explicit create form")
		}
	})
}

// TestAdminNetworkDetail covers the network page's sections and the
// not-found page for unknown names.
func TestAdminNetworkDetail(t *testing.T) {
	f := seedConsole(t)

	rec := consoleGet(f.h, f.cookie, "/networks/family")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := bodyOf(rec)
	for _, section := range []string{
		"Certificate authorities", "Lighthouses", "Hosts", "Invites", "Delete network",
	} {
		if !strings.Contains(body, section) {
			t.Errorf("network page missing section %q", section)
		}
	}
	for _, want := range []string{f.net.PrefixV6, f.net.PrefixV4, "admin"} {
		if !strings.Contains(body, want) {
			t.Errorf("network page missing %q", want)
		}
	}

	rec = consoleGet(f.h, f.cookie, "/networks/does-not-exist")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown network status = %d, want 404", rec.Code)
	}
	if !strings.Contains(bodyOf(rec), "no network named") {
		t.Fatalf("unknown network page = %q", bodyOf(rec))
	}
}

// TestAdminNetworkDelete covers typed confirmation, the backend refusal
// naming active hosts, and successful deletion.
func TestAdminNetworkDelete(t *testing.T) {
	f := seedConsole(t)

	t.Run("wrong typed value is refused", func(t *testing.T) {
		rec := consolePost(f.h, f.cookie, f.csrf, "/networks/family/delete", mapForm("confirm", "wrong"))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
		loc := rec.Header().Get("Location")
		if !strings.HasPrefix(loc, "/networks/family") || !strings.Contains(loc, "error=") {
			t.Fatalf("location = %q", loc)
		}
		if _, err := f.svc.store.GetNetworkByName(context.Background(), "family"); err != nil {
			t.Fatal("network deleted despite wrong typed value")
		}
	})

	t.Run("refusal names active hosts", func(t *testing.T) {
		rec := consolePost(f.h, f.cookie, f.csrf, "/networks/family/delete", mapForm("confirm", "family"))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
		loc := rec.Header().Get("Location")
		if !strings.Contains(loc, "error=") {
			t.Fatalf("refusal not flashed: %q", loc)
		}
		// The flash names the hosts that block the deletion.
		if !strings.Contains(loc, "laptop") {
			t.Fatalf("refusal does not name the active host: %q", loc)
		}
		if _, err := f.svc.store.GetNetworkByName(context.Background(), "family"); err != nil {
			t.Fatal("network deleted despite active hosts")
		}
	})

	t.Run("host-free network deletes", func(t *testing.T) {
		// Remove the blocking host, then delete with the typed name.
		if err := f.svc.store.RevokeHost(context.Background(), f.host.ID); err != nil {
			t.Fatal(err)
		}
		// Revoked hosts still count as active for deletion; drop them via a
		// host-free second network instead.
		net, err := f.svc.CreateNetwork(context.Background(), "second", nil)
		if err != nil {
			t.Fatal(err)
		}
		rec := consolePost(f.h, f.cookie, f.csrf, "/networks/second/delete", mapForm("confirm", "second"))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
		loc := rec.Header().Get("Location")
		if !strings.HasPrefix(loc, "/networks") || !strings.Contains(loc, "message=") {
			t.Fatalf("location = %q", loc)
		}
		if _, err := f.svc.store.GetNetwork(context.Background(), net.ID); err == nil {
			t.Fatal("network still present after delete")
		}
	})
}

// TestAdminCALifecycle covers CA visibility on the network page, rotation
// messages naming the successor and trust bundle, and retirement refusals
// naming the dependent hosts.
func TestAdminCALifecycle(t *testing.T) {
	f := seedConsole(t)
	ctx := context.Background()

	// Two-CA fixture: rotate once so the network has an active CA and a
	// predecessor.
	old, err := f.svc.store.GetActiveCA(ctx, f.net.ID)
	if err != nil {
		t.Fatal(err)
	}
	successor, err := f.svc.RotateCA(ctx, "family")
	if err != nil {
		t.Fatal(err)
	}

	t.Run("both CAs render with labels", func(t *testing.T) {
		rec := consoleGet(f.h, f.cookie, "/networks/family")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
		body := bodyOf(rec)
		if !strings.Contains(body, old.Fingerprint) || !strings.Contains(body, successor.Fingerprint) {
			t.Fatal("network page does not show both CA fingerprints")
		}
		if !strings.Contains(body, ">active<") {
			t.Fatal("active CA label missing")
		}
		if !strings.Contains(body, ">predecessor<") {
			t.Fatal("predecessor CA label missing")
		}
	})

	t.Run("rotate message names successor and trust bundle", func(t *testing.T) {
		// Rotate a separate network through the console route so family's
		// predecessor chain stays single.
		if _, err := f.svc.CreateNetwork(ctx, "rotating", nil); err != nil {
			t.Fatal(err)
		}
		rec := consolePost(f.h, f.cookie, f.csrf, "/networks/rotating/ca/rotate", mapForm())
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
		msg, errMsg := flashOf(t, rec.Header().Get("Location"))
		if errMsg != "" {
			t.Fatalf("rotate failed: %q", errMsg)
		}
		if !strings.Contains(msg, "trust bundle now contains both CAs") {
			t.Fatalf("rotate message lacks the trust-bundle note: %q", msg)
		}
		rotNet, err := f.svc.store.GetNetworkByName(ctx, "rotating")
		if err != nil {
			t.Fatal(err)
		}
		cas, err := f.svc.store.ListCAs(ctx, rotNet.ID)
		if err != nil {
			t.Fatal(err)
		}
		var successor CARecord
		for _, ca := range cas {
			if ca.Status == CAStatusActive {
				successor = ca
			}
		}
		if successor.ID == "" {
			t.Fatalf("rotating network has no active CA: %+v", cas)
		}
		if !strings.Contains(msg, successor.Fingerprint) {
			t.Fatalf("rotate message lacks the successor fingerprint %q: %q", successor.Fingerprint, msg)
		}
	})

	t.Run("retire refusal names dependent hosts", func(t *testing.T) {
		// Sign a live host by the predecessor CA and attempt retirement.
		dev, err := f.svc.store.UpsertDevice(ctx, Device{ID: newID("dev"), ProviderID: f.svc.provider.ID,
			APIPubKey: "dependent-device-key", Name: "old-box", OS: "linux", Arch: "amd64", AgentVersion: "test",
			CreatedAt: time.Now(), LastSeen: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
		dependent := Host{ID: newID("host"), NetworkID: f.net.ID, DeviceID: dev.ID, Name: "old-box",
			CAID: old.ID, CertNotBefore: time.Now().Add(-time.Hour), CertNotAfter: time.Now().Add(90 * 24 * time.Hour),
			LastSeen: time.Now(), CreatedAt: time.Now(), UpdatedAt: time.Now()}
		if err := f.svc.store.CreateHost(ctx, dependent); err != nil {
			t.Fatal(err)
		}
		rec := consolePost(f.h, f.cookie, f.csrf, "/networks/family/ca/retire", mapForm())
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
		_, errMsg := flashOf(t, rec.Header().Get("Location"))
		if errMsg == "" {
			t.Fatalf("retire refusal not flashed: %q", rec.Header().Get("Location"))
		}
		if !strings.Contains(errMsg, "old-box") {
			t.Fatalf("retire refusal does not name the dependent host: %q", errMsg)
		}
		// The predecessor is still in the bundle.
		rec = consoleGet(f.h, f.cookie, "/networks/family")
		if !strings.Contains(bodyOf(rec), ">predecessor<") {
			t.Fatal("predecessor retired despite live dependents")
		}
	})

	t.Run("retire succeeds without dependents", func(t *testing.T) {
		net2, err := f.svc.CreateNetwork(ctx, "clean", nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.svc.RotateCA(ctx, "clean"); err != nil {
			t.Fatal(err)
		}
		rec := consolePost(f.h, f.cookie, f.csrf, "/networks/clean/ca/retire", mapForm())
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
		loc := rec.Header().Get("Location")
		if !strings.Contains(loc, "message=") || !strings.Contains(loc, "retired") {
			t.Fatalf("retire success message missing: %q", loc)
		}
		cas, err := f.svc.store.ListCAs(ctx, net2.ID)
		if err != nil {
			t.Fatal(err)
		}
		states := map[string]bool{}
		for _, ca := range cas {
			states[ca.Status] = true
		}
		if !states[CAStatusRetired] {
			t.Fatalf("predecessor not retired: %+v", cas)
		}
	})
}
