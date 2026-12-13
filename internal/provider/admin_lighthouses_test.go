package provider

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestAdminClaimJobs covers the in-memory claim job store: pending state,
// one pending job per network, terminal removal, and expiry sweeping.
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

	// Terminal state is observable and removed after observation.
	srv.finishClaim(job.ID, &LighthouseRecord{ID: "lh_new"}, nil)
	got := srv.getClaim(job.ID)
	if got == nil || got.State != claimStateDone || got.LighthouseID != "lh_new" {
		t.Fatalf("finished job = %+v", got)
	}
	srv.removeClaim(job.ID)
	if srv.getClaim(job.ID) != nil {
		t.Fatal("observed terminal job was not removed")
	}

	// Jobs expire after the retention window.
	fresh, _ := srv.startClaim("expired", link)
	srv.now = func() time.Time { return time.Now().Add(claimTTL + time.Minute) }
	if srv.getClaim(fresh.ID) != nil {
		t.Fatal("expired job was not swept")
	}
	// The sweep also clears other pending jobs, including "other".
	if srv.getClaim(other.ID) != nil {
		t.Fatal("sweep did not clear remaining pending jobs")
	}
}

// TestAdminLighthouseClaimStart covers the claim form: validation, duplicate
// refusal, the redirect target, and the background job reaching done with a
// stubbed claim function.
func TestAdminLighthouseClaimStart(t *testing.T) {
	f := seedConsole(t)
	link := "friendsnet-lighthouse://claim?host=lh.example&port=9443&pin=sha256%3Aaa&code=one"

	t.Run("unknown network is refused", func(t *testing.T) {
		rec := consolePost(f.h, f.cookie, f.csrf, "/lighthouses/claim", mapForm("network", "nope", "link", link))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
		if !strings.Contains(rec.Header().Get("Location"), "error=") {
			t.Fatalf("location = %q", rec.Header().Get("Location"))
		}
	})

	t.Run("malformed link is refused", func(t *testing.T) {
		rec := consolePost(f.h, f.cookie, f.csrf, "/lighthouses/claim", mapForm("network", "family", "link", "not-a-link"))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
		if !strings.Contains(rec.Header().Get("Location"), "error=") {
			t.Fatalf("location = %q", rec.Header().Get("Location"))
		}
	})

	t.Run("claim runs in background and redirects to progress", func(t *testing.T) {
		proceed := make(chan struct{})
		f.srv.claimFn = func(cctx context.Context, network, l string) (*LighthouseRecord, error) {
			<-proceed
			if network != "family" || l != link {
				return nil, errors.New("stub received unexpected arguments")
			}
			return &LighthouseRecord{ID: "lh_stub", NetworkID: f.net.ID}, nil
		}

		rec := consolePost(f.h, f.cookie, f.csrf, "/lighthouses/claim", mapForm("network", "family", "link", link))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
		loc := rec.Header().Get("Location")
		if !strings.HasPrefix(loc, "/lighthouses/claim/claim_") {
			t.Fatalf("location = %q, want the progress page", loc)
		}

		// While the stub waits, the progress page shows pending.
		rec = consoleGet(f.h, f.cookie, loc)
		if rec.Code != http.StatusOK {
			t.Fatalf("progress status = %d", rec.Code)
		}
		if !strings.Contains(bodyOf(rec), "Claiming lighthouse") {
			t.Fatalf("pending page = %q", bodyOf(rec))
		}

		// A duplicate submission for the same network follows the pending job.
		rec = consolePost(f.h, f.cookie, f.csrf, "/lighthouses/claim", mapForm("network", "family", "link", link))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("duplicate status = %d", rec.Code)
		}
		if !strings.HasPrefix(rec.Header().Get("Location"), loc) {
			t.Fatalf("duplicate location = %q, want %q", rec.Header().Get("Location"), loc)
		}
		if !strings.Contains(rec.Header().Get("Location"), "message=") {
			t.Fatal("duplicate submission lacks the instructive message")
		}

		// The job completes out of band and the page redirects to the
		// lighthouse.
		close(proceed)
		deadline := time.Now().Add(5 * time.Second)
		for {
			rec = consoleGet(f.h, f.cookie, loc)
			if rec.Code == http.StatusSeeOther {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("progress page never completed: status %d body %q", rec.Code, bodyOf(rec))
			}
			time.Sleep(10 * time.Millisecond)
		}
		if rec.Header().Get("Location") != "/lighthouses/lh_stub" {
			t.Fatalf("completion location = %q", rec.Header().Get("Location"))
		}
		if f.srv.getClaim(strings.TrimPrefix(loc, "/lighthouses/claim/")) != nil {
			t.Fatal("completed job was not removed after observation")
		}
	})
}

// TestAdminClaimProgressFailure covers the actionable failure view that
// preserves the submitted values, and the unknown-job page.
func TestAdminClaimProgressFailure(t *testing.T) {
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

	// The claim fails quickly; poll until the failure page renders.
	deadline := time.Now().Add(5 * time.Second)
	for {
		rec = consoleGet(f.h, f.cookie, loc)
		if rec.Code == http.StatusOK && strings.Contains(bodyOf(rec), "Claim rejected") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("failure page never rendered: status %d body %q", rec.Code, bodyOf(rec))
		}
		time.Sleep(10 * time.Millisecond)
	}
	body := bodyOf(rec)
	if !strings.Contains(body, "claim rejected: invalid claim code") {
		t.Fatalf("failure page lacks the actionable error: %q", body)
	}
	// The submitted network and link are preserved for retry. The link
	// renders with escaped ampersands, so match its distinctive prefix.
	if !strings.Contains(body, `value="friendsnet-lighthouse://claim?host=lh.example`) {
		t.Fatalf("failure page does not preserve the submitted link: %q", body)
	}
	if !strings.Contains(body, `value="family" selected`) {
		t.Fatalf("failure page does not preserve the submitted network: %q", body)
	}

	// The failure was terminal: the observed job is gone and a revisit is
	// the unknown-job page.
	rec = consoleGet(f.h, f.cookie, loc)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("revisit status = %d, want 404", rec.Code)
	}
	if !strings.Contains(bodyOf(rec), "no claim in progress") {
		t.Fatalf("unknown job page = %q", bodyOf(rec))
	}

	// An unknown claim id is a missing page, not an error.
	if rec := consoleGet(f.h, f.cookie, "/lighthouses/claim/claim_missing"); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown job status = %d", rec.Code)
	}
}

// TestAdminLighthousePages covers the lighthouse listing linking to detail
// pages, the detail view, and revocation behind confirmation.
func TestAdminLighthousePages(t *testing.T) {
	f := seedConsole(t)
	ctx := context.Background()

	t.Run("listing links to detail", func(t *testing.T) {
		rec := consoleGet(f.h, f.cookie, "/lighthouses")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
		body := bodyOf(rec)
		if !strings.Contains(body, `href="/lighthouses/`+f.lh.ID+`"`) {
			t.Fatalf("listing does not link the detail page: %q", body)
		}
		if !strings.Contains(body, f.lh.TransferAddress) {
			t.Fatal("listing lacks the transfer endpoint")
		}
		if !strings.Contains(body, f.lh.UnderlayAddress) {
			t.Fatal("listing lacks the underlay address")
		}
		// The claim form selects networks instead of free text.
		if !strings.Contains(body, `<select id="network" name="network" required>`) {
			t.Fatal("claim form lacks the network select")
		}
	})

	t.Run("detail shows endpoint, underlay, and status", func(t *testing.T) {
		rec := consoleGet(f.h, f.cookie, "/lighthouses/"+f.lh.ID)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
		body := bodyOf(rec)
		for _, want := range []string{f.lh.TransferAddress, f.lh.UnderlayAddress, f.lh.Status, f.lh.InstanceID} {
			if !strings.Contains(body, want) {
				t.Errorf("lighthouse detail missing %q", want)
			}
		}
		if !strings.Contains(body, `action="/lighthouses/`+f.lh.ID+`/revoke"`) {
			t.Error("detail lacks the revoke form")
		}
	})

	t.Run("unconfirmed revocation does not mutate", func(t *testing.T) {
		rec := consolePost(f.h, f.cookie, f.csrf, "/lighthouses/"+f.lh.ID+"/revoke", mapForm("confirm", "nope"))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
		if !strings.Contains(rec.Header().Get("Location"), "error=") {
			t.Fatalf("location = %q", rec.Header().Get("Location"))
		}
		if _, err := f.svc.store.GetLighthouse(ctx, f.lh.ID); err != nil {
			t.Fatal("lighthouse revoked without confirmation")
		}
	})

	t.Run("confirmed revocation removes the registration", func(t *testing.T) {
		rec := consolePost(f.h, f.cookie, f.csrf, "/lighthouses/"+f.lh.ID+"/revoke", mapForm("confirm", "revoke"))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("status = %d", rec.Code)
		}
		if !strings.HasPrefix(rec.Header().Get("Location"), "/lighthouses") {
			t.Fatalf("location = %q", rec.Header().Get("Location"))
		}
		if _, err := f.svc.store.GetLighthouse(ctx, f.lh.ID); err == nil {
			t.Fatal("lighthouse still registered after confirmed revocation")
		}
	})
}
