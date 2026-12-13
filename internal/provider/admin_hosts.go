package provider

import (
	"fmt"
	"net/http"
	"time"
)

// hostsData renders the hosts page.
type hostsData struct {
	pageBase
	Hosts    []hostStatusRow
	Networks []Network
	Filter   string
}

// hostStatusRow is one row on the hosts list: the provider's own host-status
// fields plus the display fields the console derives.
type hostStatusRow struct {
	HostID          string
	Name            string
	Groups          []string
	OverlayIPs      []string
	CertNotAfter    time.Time
	LastSeen        time.Time
	AppliedRevision int64
	Status          string
	NetworkName     string
	Expiring        bool
}

func (s *Server) handleHosts(w http.ResponseWriter, r *http.Request) {
	filter := r.URL.Query().Get("network")
	ctx := r.Context()
	networks, err := s.svc.store.ListNetworks(ctx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	statuses, err := s.svc.HostStatuses(ctx, filter)
	if err != nil {
		// An unknown network name in the filter is a missing page, not an
		// error redirect.
		s.renderNotFound(w, r, fmt.Sprintf("There is no network named %q.", filter))
		return
	}
	names := map[string]string{}
	for _, n := range networks {
		names[n.ID] = n.Name
	}

	data := hostsData{pageBase: s.basePage(r, "Hosts", true), Networks: networks, Filter: filter}
	for _, st := range statuses {
		row := hostStatusRow{
			HostID: st.HostID, Name: st.Name, Groups: st.Groups, OverlayIPs: st.OverlayIPs,
			CertNotAfter: st.CertNotAfter, LastSeen: st.LastSeen, AppliedRevision: st.AppliedRevision,
			NetworkName: names[st.NetworkID],
		}
		switch {
		case st.RevokedAt != nil:
			row.Status = "revoked"
		case st.Stale:
			row.Status = "stale"
		default:
			row.Status = "active"
		}
		row.Expiring = st.RevokedAt == nil && s.svc.ExpiryWarning(st.CertNotAfter)
		data.Hosts = append(data.Hosts, row)
	}
	s.renderPage(w, http.StatusOK, pageHosts, data)
}

// hostDetailData renders the host detail page.
type hostDetailData struct {
	pageBase
	Host        Host
	Network     Network
	NetworkName string
	Status      string
	Expiring    bool
}

func (s *Server) handleHostDetail(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ctx := r.Context()
	h, err := s.svc.store.GetHost(ctx, id)
	if err != nil {
		s.renderNotFound(w, r, fmt.Sprintf("There is no host %q.", id))
		return
	}
	n, err := s.svc.store.GetNetwork(ctx, h.NetworkID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	data := hostDetailData{pageBase: s.basePage(r, "Host "+h.Name, true), Host: *h, Network: *n, NetworkName: n.Name}
	switch {
	case h.RevokedAt != nil:
		data.Status = "revoked"
	case time.Since(h.LastSeen) > s.svc.Config().StaleAfter():
		data.Status = "stale"
	default:
		data.Status = "active"
	}
	data.Expiring = h.RevokedAt == nil && s.svc.ExpiryWarning(h.CertNotAfter)
	s.renderPage(w, http.StatusOK, pageHost, data)
}

// handleHostGroups changes a host's groups. The service reissues the host
// certificate; the console reports the reissue and the new expiry.
func (s *Server) handleHostGroups(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	groups := splitCSV(r.Form.Get("groups"))
	h, err := s.svc.SetHostGroups(r.Context(), id, groups)
	if err != nil {
		redirectFlash(w, r, "/hosts/"+id, "", err.Error())
		return
	}
	redirectFlash(w, r, "/hosts/"+id,
		fmt.Sprintf("groups updated; certificate reissued, new expiry %s", h.CertNotAfter.Format("2006-01-02")), "")
}

// handleHostRevoke revokes a host behind a confirmation step. Revocation adds
// the certificate fingerprint to the network blocklist; the console states
// that consequence.
func (s *Server) handleHostRevoke(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !confirmed(r) {
		redirectFlash(w, r, "/hosts/"+id, "", "revocation requires confirmation; no change was made")
		return
	}
	h, err := s.svc.store.GetHost(r.Context(), id)
	if err != nil {
		redirectFlash(w, r, "/hosts", "", err.Error())
		return
	}
	if err := s.svc.RevokeHost(r.Context(), id); err != nil {
		redirectFlash(w, r, "/hosts/"+id, "", err.Error())
		return
	}
	redirectFlash(w, r, "/hosts/"+id,
		fmt.Sprintf("host %q revoked; its certificate fingerprint was added to the network blocklist", h.Name), "")
}
