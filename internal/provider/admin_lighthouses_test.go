package provider

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestAdminClaimJobs covers the in-memory claim job store: pending state,
// one pending job per network, terminal observation, and expiry sweeping.
func TestAdminClaimJobs(t *testing.T) {
	svc := newTestService(t)
	srv, err := NewServer(svc)
	if err != nil {
		t.Fatal(err)
	}

	link := "friendsnet-lighthouse://claim?host=lh.example&port=9443&pin=sha256%3Aaa&code=one"

	job, existing := srv.startClaim("family", link)
	if existing != nil {
		t.Fatalf("first claim reported an existing job %q", existing.ID)
	}
	if job.State != claimStatePending {
		t.Fatalf("job state = %q, want pending", job.State)
	}

	// A second submission for the same network is refused with the
	// existing pending job.
	dup, existing := srv.startClaim("family", link)
	if dup != nil || existing == nil || existing.ID != job.ID {
		t.Fatalf("duplicate submission not refused: dup=%v existing=%v", dup, existing)
	}

	// A different network can still start a claim.
	other, existing := srv.startClaim("friends", link)
	if existing != nil || other == nil {
		t.Fatal("second network claim blocked by unrelated pending job")
	}

	// Terminal state is observable; a failed job coexists with new claims.
	srv.finishClaim(job.ID, &LighthouseRecord{ID: "lh_new"}, nil)
	got := srv.getClaim(job.ID)
	if got == nil || got.State != claimStateDone || got.LighthouseID != "lh_new" {
		t.Fatalf("finished job = %+v", got)
	}

	// claimForNetwork skips done jobs: a network whose only job finished
	// has nothing left to show.
	if sel := srv.claimForNetwork("family"); sel != nil {
		t.Fatalf("claimForFamily returned a finished job: %+v", sel)
	}
	srv.finishClaim(other.ID, nil, errors.New("rejected"))
	if sel := srv.claimForNetwork("friends"); sel == nil || sel.State != claimStateFailed || sel.Err != "rejected" {
		t.Fatalf("failed job not surfaced by claimForNetwork: %+v", sel)
	}

	// Jobs expire after the retention window.
	fresh, _ := srv.startClaim("expired", link)
	srv.now = func() time.Time { return time.Now().Add(claimTTL + time.Minute) }
	if srv.getClaim(fresh.ID) != nil {
		t.Fatal("expired job was not swept")
	}
	// The sweep also clears remaining jobs, including the failed one.
	if srv.getClaim(other.ID) != nil {
		t.Fatal("sweep did not clear remaining jobs")
	}
}

// TestAdminClaimStatus covers the guarded claim-status endpoint: pending
// progress, completion with the claimed lighthouse id, rejection with the
// actionable message, and the unknown/expired job that a restart leaves
// behind (nothing persisted).
func TestAdminClaimStatus(t *testing.T) {
	svc, srv, h := newAdminConsole(t)
	cookie := loginCookie(t, h, svc)
	link := "friendsnet-lighthouse://claim?host=lh.example&port=9443&pin=sha256%3Aaa&code=one"

	// Start a job and report its state through the endpoint.
	job, _ := srv.startClaim("family", link)
	status := func(id string) (int, claimStatus) {
		t.Helper()
		rec := consoleGet(h, cookie, "/claims/"+id+"/status")
		var st claimStatus
		if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil && rec.Code != http.StatusNotFound {
			t.Fatalf("bad status body: %v (%q)", err, bodyOf(rec))
		}
		return rec.Code, st
	}

	// Progress while the claim runs.
	code, st := status(job.ID)
	if code != http.StatusOK || st.State != claimStatePending {
		t.Fatalf("pending status = %d %+v", code, st)
	}

	// Completion names the claimed lighthouse.
	srv.finishClaim(job.ID, &LighthouseRecord{ID: "lh_done"}, nil)
	code, st = status(job.ID)
	if code != http.StatusOK || st.State != claimStateDone || st.LighthouseID != "lh_done" {
		t.Fatalf("done status = %d %+v", code, st)
	}

	// Rejection carries the actionable message.
	failed, _ := srv.startClaim("family2", link)
	srv.finishClaim(failed.ID, nil, errors.New("claim rejected: invalid claim code"))
	code, st = status(failed.ID)
	if code != http.StatusOK || st.State != claimStateFailed || st.Error != "claim rejected: invalid claim code" {
		t.Fatalf("failed status = %d %+v", code, st)
	}

	// An unknown job answers 404, which is also the after-rerestart
	// semantics: a fresh server's claims map is empty and nothing was
	// persisted.
	code, st = status("claim_missing")
	if code != http.StatusNotFound || st.State != "unknown" {
		t.Fatalf("unknown status = %d %+v", code, st)
	}
	fresh, err := NewServer(svc)
	if err != nil {
		t.Fatal(err)
	}
	fh := fresh.AdminHandler()
	rec := consoleGet(fh, cookie, "/claims/"+job.ID+"/status")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("after-restart status = %d, want 404 (nothing persisted)", rec.Code)
	}
}

// TestAdminLighthouseClaimStart covers the claim form: validation, duplicate
// refusal, the anchored redirect, and the in-place progress panel with a
// stubbed claim function.
func TestAdminLighthouseClaimStart(t *testing.T) {
	f := seedConsole(t)
	link := "friendsnet-lighthouse://claim?host=lh.example&port=9443&pin=sha256%3Aaa&code=one"

	t.Run("unknown network is refused", func(t *testing.T) {
		rec := consolePost(f.h, f.cookie, f.csrf, "/lighthouses/claim", mapForm("network", "nope", "link", link))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
		loc := rec.Header().Get("Location")
		if _, errMsg := flashOf(t, loc); errMsg == "" {
			t.Fatalf("location = %q", loc)
		}
		if anchorOf(t, loc) != "overview" {
			t.Fatalf("unknown-network refusal anchored at %q, want overview", anchorOf(t, loc))
		}
	})

	t.Run("malformed link is refused at the network section", func(t *testing.T) {
		rec := consolePost(f.h, f.cookie, f.csrf, "/lighthouses/claim", mapForm("network", "family", "link", "not-a-link"))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
		loc := rec.Header().Get("Location")
		if _, errMsg := flashOf(t, loc); errMsg == "" {
			t.Fatalf("location = %q", loc)
		}
		if anchorOf(t, loc) != "network-family" {
			t.Fatalf("refusal anchored at %q, want the network section", anchorOf(t, loc))
		}
	})

	t.Run("claim runs in background and renders the progress panel", func(t *testing.T) {
		proceed := make(chan struct{})
		f.srv.claimFn = func(cctx context.Context, network, l string) (*LighthouseRecord, error) {
			<-proceed
			if network != "family" || l != link {
				return nil, errors.New("stub received unexpected arguments")
			}
			lh := &LighthouseRecord{ID: "lh_stub", NetworkID: f.net.ID, ProviderID: f.svc.provider.ID,
				IdentityPubKey: "identity", TLSPin: "pin", TransferPort: 20002, TransferAddress: "lh.example:20002",
				Status: "claimed", CreatedAt: time.Now()}
			// Store the registration the way the real claim does, so the
			// claimed row renders on the console.
			if err := f.svc.store.CreateLighthouse(cctx, *lh); err != nil {
				return nil, err
			}
			return lh, nil
		}

		rec := consolePost(f.h, f.cookie, f.csrf, "/lighthouses/claim", mapForm("network", "family", "link", link))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
		loc := rec.Header().Get("Location")
		if anchorOf(t, loc) != "network-family" {
			t.Fatalf("location = %q, want the network-family anchor", loc)
		}
		if msg, _ := flashOf(t, loc); !strings.Contains(msg, "started") {
			t.Fatalf("location = %q, want a started message", loc)
		}

		// The console shows the in-place progress panel in the network
		// section while the stub waits.
		rec = consoleGet(f.h, f.cookie, loc)
		if rec.Code != http.StatusOK {
			t.Fatalf("console status = %d", rec.Code)
		}
		family := sectionOf(t, bodyOf(rec), "network-family")
		if !strings.Contains(family, `data-claim-job="claim_`) {
			t.Fatalf("progress panel missing from the network section: %q", family)
		}
		// The submitted link is preserved in the form below the panel.
		if !strings.Contains(family, `value="friendsnet-lighthouse://claim?host=lh.example`) {
			t.Fatalf("claim form does not preserve the submitted link: %q", family)
		}

		// A duplicate submission for the same network follows the pending
		// job's message back to the section.
		rec = consolePost(f.h, f.cookie, f.csrf, "/lighthouses/claim", mapForm("network", "family", "link", link))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("duplicate status = %d", rec.Code)
		}
		if anchorOf(t, rec.Header().Get("Location")) != "network-family" {
			t.Fatalf("duplicate location = %q", rec.Header().Get("Location"))
		}
		if msg, _ := flashOf(t, rec.Header().Get("Location")); !strings.Contains(msg, "already in progress") {
			t.Fatal("duplicate submission lacks the instructive message")
		}

		// The job completes out of band and the endpoint reports it.
		pendingJob := f.srv.claimForNetwork("family")
		if pendingJob == nil {
			t.Fatal("pending claim job missing before completion")
		}
		close(proceed)
		deadline := time.Now().Add(5 * time.Second)
		var st claimStatus
		for {
			rec = consoleGet(f.h, f.cookie, "/claims/"+pendingJob.ID+"/status")
			if rec.Code == http.StatusOK {
				if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
					t.Fatalf("bad status body: %v", err)
				}
				if st.State == claimStateDone {
					break
				}
			}
			if time.Now().After(deadline) {
				t.Fatalf("claim never completed: %+v", st)
			}
			time.Sleep(10 * time.Millisecond)
		}
		if st.LighthouseID != "lh_stub" {
			t.Fatalf("completion lighthouse = %q, want lh_stub", st.LighthouseID)
		}
		// The claimed lighthouse renders as an expandable row in the
		// section, like any stored registration.
		rec = consoleGet(f.h, f.cookie, "/")
		family = sectionOf(t, bodyOf(rec), "network-family")
		if !strings.Contains(family, `<details class="row" id="lighthouse-lh_stub"`) {
			t.Fatalf("claimed lighthouse row missing from the section: %q", family)
		}
	})
}

// TestAdminClaimRejectionKeepsFormUsable covers the actionable failure
// panel: the rejection message is shown in the network section with the
// submitted network and link preserved for retry, and the memory-only
// state disappears when the retention window passes.
func TestAdminClaimRejectionKeepsFormUsable(t *testing.T) {
	f := seedConsole(t)
	link := "friendsnet-lighthouse://claim?host=lh.example&port=9443&pin=sha256%3Abb&code=two"

	f.srv.claimFn = func(ctx context.Context, network, l string) (*LighthouseRecord, error) {
		return nil, errors.New("claim rejected: invalid claim code")
	}
	rec := consolePost(f.h, f.cookie, f.csrf, "/lighthouses/claim", mapForm("network", "family", "link", link))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d", rec.Code)
	}
	loc := rec.Header().Get("Location")
	if anchorOf(t, loc) != "network-family" {
		t.Fatalf("location = %q, want the network-family anchor", loc)
	}

	// The claim fails quickly; poll until the failure panel renders.
	deadline := time.Now().Add(5 * time.Second)
	var family string
	for {
		rec = consoleGet(f.h, f.cookie, loc)
		family = sectionOf(t, bodyOf(rec), "network-family")
		if strings.Contains(family, "claim rejected: invalid claim code") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("failure panel never rendered: %q", family)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(family, `claim-failed`) {
		t.Fatalf("failure panel lacks its class: %q", family)
	}
	// The submitted network and link are preserved for retry. The link
	// renders with escaped ampersands, so match its distinctive prefix.
	if !strings.Contains(family, `value="friendsnet-lighthouse://claim?host=lh.example`) {
		t.Fatalf("failure panel does not preserve the submitted link: %q", family)
	}
	if !strings.Contains(family, `value="family" selected`) {
		t.Fatalf("failure panel does not preserve the submitted network: %q", family)
	}

	// Nothing is persisted: after the retention window, the panel, the
	// job, and its status endpoint are all gone.
	f.srv.now = func() time.Time { return time.Now().Add(claimTTL + time.Minute) }
	rec = consoleGet(f.h, f.cookie, "/")
	if strings.Contains(bodyOf(rec), "claim rejected: invalid claim code") {
		t.Fatal("expired failure panel still rendered")
	}
}

// TestAdminLighthouseRows covers the expandable lighthouse rows in the
// network section and revocation behind confirmation.
func TestAdminLighthouseRows(t *testing.T) {
	f := seedConsole(t)
	ctx := context.Background()

	t.Run("rows show endpoint, underlay, and status", func(t *testing.T) {
		rec := consoleGet(f.h, f.cookie, "/")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
		family := sectionOf(t, bodyOf(rec), "network-family")
		if !strings.Contains(family, `<details class="row" id="lighthouse-`+f.lh.ID+`"`) {
			t.Fatalf("lighthouse row missing or not expandable: %q", family)
		}
		for _, want := range []string{f.lh.TransferAddress, f.lh.UnderlayAddress, f.lh.Status, f.lh.InstanceID} {
			if !strings.Contains(family, want) {
				t.Errorf("lighthouse row missing %q", want)
			}
		}
		if !strings.Contains(family, `action="/lighthouses/`+f.lh.ID+`/revoke"`) {
			t.Error("row detail lacks the revoke form")
		}
		// The claim form selects networks instead of free text.
		if !strings.Contains(family, `<select id="claim-network-family" name="network" required>`) {
			t.Fatal("claim form lacks the network select")
		}
	})

	t.Run("unconfirmed revocation does not mutate", func(t *testing.T) {
		rec := consolePost(f.h, f.cookie, f.csrf, "/lighthouses/"+f.lh.ID+"/revoke", mapForm("confirm", "nope"))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
		loc := rec.Header().Get("Location")
		if anchorOf(t, loc) != "lighthouse-"+f.lh.ID {
			t.Fatalf("location = %q, want the lighthouse anchor", loc)
		}
		if _, errMsg := flashOf(t, loc); errMsg == "" {
			t.Fatalf("location = %q", loc)
		}
		if _, err := f.svc.store.GetLighthouse(ctx, f.lh.ID); err != nil {
			t.Fatal("lighthouse revoked without confirmation")
		}
	})

	t.Run("confirmed revocation lands at the network section", func(t *testing.T) {
		rec := consolePost(f.h, f.cookie, f.csrf, "/lighthouses/"+f.lh.ID+"/revoke", mapForm("confirm", "revoke"))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
		loc := rec.Header().Get("Location")
		if anchorOf(t, loc) != "network-family" {
			t.Fatalf("location = %q, want the network-family anchor", loc)
		}
		if msg, _ := flashOf(t, loc); msg != "lighthouse revoked" {
			t.Fatalf("location = %q, want the revoked message", loc)
		}
		if _, err := f.svc.store.GetLighthouse(ctx, f.lh.ID); err == nil {
			t.Fatal("lighthouse still registered after confirmed revocation")
		}
	})
}
