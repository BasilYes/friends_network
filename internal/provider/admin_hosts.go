package provider

import (
	"fmt"
	"net/http"
)

// handleHostGroups changes a host's groups. The service reissues the host
// certificate; the console reports the reissue and the new expiry at the
// host's expanded row.
func (s *Server) handleHostGroups(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	anchor := "host-" + id
	groups := splitCSV(r.Form.Get("groups"))
	h, err := s.svc.SetHostGroups(r.Context(), id, groups)
	if err != nil {
		redirectFlash(w, r, anchor, "", err.Error())
		return
	}
	redirectFlash(w, r, anchor,
		fmt.Sprintf("groups updated; certificate reissued, new expiry %s", h.CertNotAfter.Format("2006-01-02")), "")
}

// handleHostRevoke revokes a host behind a confirmation step. Revocation adds
// the certificate fingerprint to the network blocklist; the console states
// that consequence at the host's row.
func (s *Server) handleHostRevoke(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	anchor := "host-" + id
	if !confirmed(r) {
		redirectFlash(w, r, anchor, "", "revocation requires confirmation; no change was made")
		return
	}
	h, err := s.svc.store.GetHost(r.Context(), id)
	if err != nil {
		redirectFlash(w, r, "overview", "", err.Error())
		return
	}
	if err := s.svc.RevokeHost(r.Context(), id); err != nil {
		redirectFlash(w, r, anchor, "", err.Error())
		return
	}
	redirectFlash(w, r, anchor,
		fmt.Sprintf("host %q revoked; its certificate fingerprint was added to the network blocklist", h.Name), "")
}
