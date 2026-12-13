package lighthouse

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/basilyes/friends_network/internal/claimurl"
	"github.com/basilyes/friends_network/internal/ids"
)

func idsToken() (string, error) { return ids.Token() }

func hashClaimCode(code string) string { return ids.HashToken(code) }

func claimURLFor(cfg *Config, pin, code string) string {
	return claimurl.Encode(cfg.PublicHost, cfg.ClaimPort, pin, code)
}

func newClaimCode() (string, error) {
	t, err := idsToken()
	if err != nil {
		return "", err
	}
	return t[:16], nil
}

// MintClaimCode rotates the active claim code and returns its URL and expiry.
// Minting invalidates the previous code.
func (i *Instance) MintClaimCode(ttl time.Duration) (string, time.Time, error) {
	if ttl <= 0 {
		ttl = time.Hour
	}
	i.mu.Lock()
	code, err := newClaimCode()
	if err == nil {
		expiry := time.Now().Add(ttl)
		i.state.ClaimCodeHash = hashClaimCode(code)
		i.state.ClaimCodeExpiry = expiry
		i.claimLogged = false
		err = SaveState(i.paths.StatePath, i.state)
		if err == nil {
			link := claimURLFor(i.cfg, i.state.TLSPin, code)
			i.mu.Unlock()
			return link, expiry, nil
		}
	}
	i.mu.Unlock()
	return "", time.Time{}, err
}

func (i *Instance) adminRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		i.writeJSON(w, 200, i.Status())
	})
	mux.HandleFunc("/claims", func(w http.ResponseWriter, r *http.Request) {
		i.writeJSON(w, 200, i.Status().PendingClaims)
	})
	mux.HandleFunc("/claims/accept", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", 405)
			return
		}
		id := r.URL.Query().Get("id")
		if id == "" {
			http.Error(w, "missing id", 400)
			return
		}
		if err := i.approvePending(id); err != nil {
			i.writeJSON(w, 409, map[string]string{"error": err.Error()})
			return
		}
		i.writeJSON(w, 200, map[string]string{"status": "approved"})
	})
	mux.HandleFunc("/claims/reject", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", 405)
			return
		}
		id := r.URL.Query().Get("id")
		if id == "" {
			http.Error(w, "missing id", 400)
			return
		}
		if err := i.rejectPending(id); err != nil {
			i.writeJSON(w, 409, map[string]string{"error": err.Error()})
			return
		}
		i.writeJSON(w, 200, map[string]string{"status": "rejected"})
	})
	mux.HandleFunc("/revoke", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", 405)
			return
		}
		ids, err := i.revokeTarget(r.URL.Query().Get("id"), r.URL.Query().Get("network"), r.URL.Query().Get("all") == "1")
		if err != nil {
			i.writeJSON(w, 409, map[string]string{"error": err.Error()})
			return
		}
		i.writeJSON(w, 200, map[string]any{"status": "revoked", "bindings": ids})
	})
	mux.HandleFunc("/claim-code", func(w http.ResponseWriter, r *http.Request) {
		ttl := time.Hour
		if raw := r.URL.Query().Get("ttl"); raw != "" {
			d, err := time.ParseDuration(raw)
			if err != nil || d <= 0 {
				i.writeJSON(w, 400, map[string]string{"error": "invalid ttl " + raw})
				return
			}
			ttl = d
		}
		link, expiry, err := i.MintClaimCode(ttl)
		if err != nil {
			i.writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		i.writeJSON(w, 200, map[string]string{"claim_url": link, "expires_at": expiry.UTC().Format(time.RFC3339)})
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		st := i.Status()
		w.Header().Set("Content-Type", "text/plain")
		var b strings.Builder
		b.WriteString("friendsnet lighthouse " + st.InstanceID + "\n")
		b.WriteString("public host: " + st.PublicHost + "\n")
		json.NewEncoder(w).Encode(st)
		_ = b
	})
}

// revokeTarget resolves an operator selector and revokes exactly those
// bindings. With no selector, a single binding is revoked; more than one
// requires an explicit target.
func (i *Instance) revokeTarget(id, network string, all bool) ([]string, error) {
	if all {
		bs := i.Bindings()
		removed := make([]string, 0, len(bs))
		for _, b := range bs {
			if err := i.revokeBinding(b.ID, "operator revoked all"); err != nil {
				return removed, err
			}
			removed = append(removed, b.ID)
		}
		return removed, nil
	}
	bs := i.Bindings()
	var target []*ProviderBinding
	switch {
	case id != "":
		for j := range bs {
			if bs[j].ID == id {
				target = append(target, &bs[j])
			}
		}
		if len(target) == 0 {
			return nil, fmt.Errorf("binding %q not found", id)
		}
	case network != "":
		for j := range bs {
			if bs[j].NetworkName == network || bs[j].NetworkID == network {
				target = append(target, &bs[j])
			}
		}
		if len(target) == 0 {
			return nil, fmt.Errorf("no binding for network %q", network)
		}
	default:
		if len(bs) == 0 {
			return nil, fmt.Errorf("no bindings to revoke")
		}
		if len(bs) > 1 {
			return nil, fmt.Errorf("multiple bindings exist; use --id, --network, or --all")
		}
		target = append(target, &bs[0])
	}
	removed := make([]string, 0, len(target))
	for _, b := range target {
		if err := i.revokeBinding(b.ID, "operator revoked"); err != nil {
			return removed, err
		}
		removed = append(removed, b.ID)
	}
	return removed, nil
}
