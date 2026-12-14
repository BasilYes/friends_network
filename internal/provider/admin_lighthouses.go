package provider

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/basilyes/friends_network/internal/claimurl"
)

// Claim-job states. Claim progress lives in memory only; nothing about an
// in-flight claim is persisted, so a restart leaves no partial record.
const (
	claimStatePending = "pending"
	claimStateDone    = "done"
	claimStateFailed  = "failed"
)

// claimJob is one asynchronous lighthouse claim started from the console.
type claimJob struct {
	ID           string
	Network      string
	Link         string
	State        string
	Err          string
	LighthouseID string
	CreatedAt    time.Time
}

// claimTTL is how long a claim job survives without being observed. The
// deadline bounds the background claim call itself.
const (
	claimTTL      = 10 * time.Minute
	claimDeadline = 6 * time.Minute
)

// sweepClaimsLocked drops jobs older than the retention window. It is called
// with claimMu held.
func (s *Server) sweepClaimsLocked(now time.Time) {
	for id, job := range s.claims {
		if now.Sub(job.CreatedAt) > claimTTL {
			delete(s.claims, id)
		}
	}
}

// startClaim records a pending job. It returns the existing pending job for
// the network when one is already running; only one pending claim per
// network is allowed.
func (s *Server) startClaim(network, link string) (job *claimJob, existing *claimJob) {
	s.claimMu.Lock()
	defer s.claimMu.Unlock()
	now := s.now()
	s.sweepClaimsLocked(now)
	for _, pending := range s.claims {
		if pending.Network == network && pending.State == claimStatePending {
			return nil, pending
		}
	}
	job = &claimJob{ID: newID("claim"), Network: network, Link: link, State: claimStatePending, CreatedAt: now}
	s.claims[job.ID] = job
	return job, nil
}

// getClaim returns a copy of a job by ID, sweeping expired entries first.
func (s *Server) getClaim(id string) *claimJob {
	s.claimMu.Lock()
	defer s.claimMu.Unlock()
	s.sweepClaimsLocked(s.now())
	job := s.claims[id]
	if job == nil {
		return nil
	}
	cp := *job
	return &cp
}

// finishClaim records a job's terminal state from the background claim.
func (s *Server) finishClaim(id string, lh *LighthouseRecord, err error) {
	s.claimMu.Lock()
	defer s.claimMu.Unlock()
	job := s.claims[id]
	if job == nil {
		return
	}
	if err != nil {
		job.State = claimStateFailed
		job.Err = err.Error()
		return
	}
	job.State = claimStateDone
	if lh != nil {
		job.LighthouseID = lh.ID
	}
}

// claimForNetwork returns the claim job a network section should show: the
// pending job when one runs, otherwise the most recent failed job still
// inside the retention window. Done jobs are skipped; the claimed
// lighthouse renders from the store like any other row.
func (s *Server) claimForNetwork(network string) *claimJob {
	s.claimMu.Lock()
	defer s.claimMu.Unlock()
	s.sweepClaimsLocked(s.now())
	var pending, failed *claimJob
	for _, job := range s.claims {
		if job.Network != network || job.State == claimStateDone {
			continue
		}
		if job.State == claimStatePending {
			pending = job
			continue
		}
		if failed == nil || job.CreatedAt.After(failed.CreatedAt) {
			failed = job
		}
	}
	if pending != nil {
		cp := *pending
		return &cp
	}
	if failed != nil {
		cp := *failed
		return &cp
	}
	return nil
}

// handleLighthouseClaimStart validates the submitted network and claim link,
// starts the claim in the background, and lands the console at the network's
// section, where the in-place progress panel polls the claim. The claim
// dials out with a multi-minute timeout, so it must never block the form
// submission.
func (s *Server) handleLighthouseClaimStart(w http.ResponseWriter, r *http.Request) {
	network := formString(r, "network")
	link := formString(r, "link")
	if _, err := s.svc.store.GetNetworkByName(r.Context(), network); err != nil {
		redirectFlash(w, r, "overview", "", fmt.Sprintf("network %q: %v", network, err))
		return
	}
	if _, err := claimurl.Parse(link); err != nil {
		redirectFlash(w, r, "network-"+network, "", fmt.Sprintf("claim link: %v", err))
		return
	}
	job, existing := s.startClaim(network, link)
	if existing != nil {
		redirectFlash(w, r, "network-"+network,
			fmt.Sprintf("a claim for network %q is already in progress; its progress is shown in the section below", network), "")
		return
	}
	// Detach from the request lifetime so the browser redirect does not
	// cancel the dial-out, and bound the whole claim.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), claimDeadline)
	go func() {
		defer cancel()
		lh, err := s.claimFn(ctx, job.Network, job.Link)
		s.finishClaim(job.ID, lh, err)
	}()
	redirectFlash(w, r, "network-"+network, fmt.Sprintf("claim for network %q started; its progress is shown in the section below", network), "")
}

// claimStatus is the claim-status endpoint's reply: pending progress, the
// actionable rejection message, or the claimed lighthouse's id.
type claimStatus struct {
	State        string `json:"state"`
	Error        string `json:"error,omitempty"`
	LighthouseID string `json:"lighthouse_id,omitempty"`
}

// handleClaimStatus reports an in-memory claim job's state for the console's
// same-origin poll. Nothing is persisted, so an unknown or expired job —
// including every job after a restart — answers 404.
func (s *Server) handleClaimStatus(w http.ResponseWriter, r *http.Request) {
	job := s.getClaim(r.PathValue("id"))
	if job == nil {
		writeJSON(w, http.StatusNotFound, claimStatus{State: "unknown", Error: "no claim in progress at this address"})
		return
	}
	st := claimStatus{State: job.State}
	switch job.State {
	case claimStateDone:
		st.LighthouseID = job.LighthouseID
	case claimStateFailed:
		st.Error = job.Err
	}
	writeJSON(w, http.StatusOK, st)
}

// handleLighthouseRevoke revokes a lighthouse behind a confirmation step.
// The row disappears, so a successful revocation lands at the owning
// network's section.
func (s *Server) handleLighthouseRevoke(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ctx := r.Context()
	lh, err := s.svc.store.GetLighthouse(ctx, id)
	if err != nil {
		redirectFlash(w, r, "overview", "", err.Error())
		return
	}
	anchor := "lighthouse-" + id
	if !confirmed(r) {
		redirectFlash(w, r, anchor, "", "revocation requires confirmation; no change was made")
		return
	}
	section := "overview"
	if n, nerr := s.svc.store.GetNetwork(ctx, lh.NetworkID); nerr == nil {
		section = "network-" + n.Name
	}
	if err := s.svc.RemoveLighthouse(r.Context(), id); err != nil {
		redirectFlash(w, r, anchor, "", err.Error())
		return
	}
	redirectFlash(w, r, section, "lighthouse revoked", "")
}
