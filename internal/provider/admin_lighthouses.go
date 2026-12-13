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

// removeClaim deletes a job after its terminal state has been observed.
func (s *Server) removeClaim(id string) {
	s.claimMu.Lock()
	defer s.claimMu.Unlock()
	delete(s.claims, id)
}

// lighthouseRow is one lighthouse on the list page.
type lighthouseRow struct {
	LighthouseRecord
	NetworkName string
}

// lighthousesData renders the lighthouses page.
type lighthousesData struct {
	pageBase
	Lighthouses []lighthouseRow
	Networks    []Network
	FormNetwork string
	FormLink    string
}

func (s *Server) handleLighthouses(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	lighthouses, err := s.svc.store.ListLighthouses(ctx, "")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	networks, err := s.svc.store.ListNetworks(ctx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	names := map[string]string{}
	for _, n := range networks {
		names[n.ID] = n.Name
	}
	data := lighthousesData{pageBase: s.basePage(r, "Lighthouses", true), Networks: networks,
		FormNetwork: r.URL.Query().Get("network")}
	for _, lh := range lighthouses {
		data.Lighthouses = append(data.Lighthouses, lighthouseRow{LighthouseRecord: lh, NetworkName: names[lh.NetworkID]})
	}
	s.renderPage(w, http.StatusOK, pageLighthouses, data)
}

// handleLighthouseClaimStart validates the submitted network and claim link,
// starts the claim in the background, and redirects to the progress page. The
// claim dials out with a multi-minute timeout, so it must never block the
// form submission.
func (s *Server) handleLighthouseClaimStart(w http.ResponseWriter, r *http.Request) {
	network := formString(r, "network")
	link := formString(r, "link")
	if _, err := s.svc.store.GetNetworkByName(r.Context(), network); err != nil {
		redirectFlash(w, r, "/lighthouses", "", fmt.Sprintf("network %q: %v", network, err))
		return
	}
	if _, err := claimurl.Parse(link); err != nil {
		redirectFlash(w, r, "/lighthouses", "", fmt.Sprintf("claim link: %v", err))
		return
	}
	job, existing := s.startClaim(network, link)
	if existing != nil {
		redirectFlash(w, r, "/lighthouses/claim/"+existing.ID,
			fmt.Sprintf("a claim for network %q is already in progress; following its progress", network), "")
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
	http.Redirect(w, r, "/lighthouses/claim/"+job.ID, http.StatusSeeOther)
}

// claimData renders the claim progress page.
type claimData struct {
	pageBase
	Pending  bool
	Failed   bool
	Network  string
	Link     string
	ErrText  string
	Networks []Network
}

// handleClaimProgress shows claim progress: a meta-refreshing pending page,
// an actionable failure that preserves the submitted values, and a redirect
// to the claimed lighthouse on success. A terminal job is removed once the
// page observes it; an unknown or expired job is a missing page.
func (s *Server) handleClaimProgress(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("job")
	job := s.getClaim(id)
	if job == nil {
		s.renderNotFound(w, r, "There is no claim in progress at this address. It finished, failed, or expired; check the lighthouse list.")
		return
	}
	networks, err := s.svc.store.ListNetworks(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	data := claimData{pageBase: s.basePage(r, "Lighthouse claim", true), Network: job.Network, Link: job.Link, Networks: networks}
	switch job.State {
	case claimStateDone:
		s.removeClaim(id)
		http.Redirect(w, r, "/lighthouses/"+job.LighthouseID, http.StatusSeeOther)
		return
	case claimStateFailed:
		s.removeClaim(id)
		data.Failed = true
		data.ErrText = job.Err
		s.renderPage(w, http.StatusOK, pageClaim, data)
		return
	default:
		data.Pending = true
		data.Refresh = 2
		s.renderPage(w, http.StatusOK, pageClaim, data)
	}
}

// lighthouseDetailData renders the lighthouse detail page.
type lighthouseDetailData struct {
	pageBase
	Lh          LighthouseRecord
	NetworkName string
}

func (s *Server) handleLighthouseDetail(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	lh, err := s.svc.store.GetLighthouse(r.Context(), id)
	if err != nil {
		s.renderNotFound(w, r, fmt.Sprintf("There is no lighthouse %q.", id))
		return
	}
	networkName := ""
	if n, err := s.svc.store.GetNetwork(r.Context(), lh.NetworkID); err == nil {
		networkName = n.Name
	}
	data := lighthouseDetailData{pageBase: s.basePage(r, "Lighthouse "+lh.ID, true), Lh: *lh, NetworkName: networkName}
	s.renderPage(w, http.StatusOK, pageLighthouse, data)
}

// handleLighthouseRevoke revokes a lighthouse behind a confirmation step.
func (s *Server) handleLighthouseRevoke(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !confirmed(r) {
		redirectFlash(w, r, "/lighthouses/"+id, "", "revocation requires confirmation; no change was made")
		return
	}
	if err := s.svc.RemoveLighthouse(r.Context(), id); err != nil {
		redirectFlash(w, r, "/lighthouses/"+id, "", err.Error())
		return
	}
	redirectFlash(w, r, "/lighthouses", "lighthouse revoked", "")
}
