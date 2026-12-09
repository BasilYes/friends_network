package lighthouse

import (
	"encoding/json"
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
		link, err := i.RevokeProvider()
		if err != nil {
			i.writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		i.writeJSON(w, 200, map[string]string{"status": "revoked", "claim_url": link})
	})
	mux.HandleFunc("/claim-code", func(w http.ResponseWriter, r *http.Request) {
		i.mu.Lock()
		code, err := newClaimCode()
		if err == nil {
			i.state.ClaimCodeHash = hashClaimCode(code)
			i.state.ClaimCodeExpiry = nowPlus(time.Hour)
			err = SaveState(i.paths.StatePath, i.state)
		}
		pin := i.state.TLSPin
		i.mu.Unlock()
		if err != nil {
			i.writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		i.writeJSON(w, 200, map[string]string{"claim_url": claimURLFor(i.cfg, pin, code)})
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

func nowPlus(d time.Duration) time.Time { return time.Now().Add(d) }
