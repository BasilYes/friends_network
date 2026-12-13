package provider

import (
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/basilyes/friends_network/internal/provider/admin"
)

// Server serves only the loopback administration UI and API. The provider has
// no device-facing listener; hosts reach it only through a lighthouse relay.
type Server struct {
	svc *Service
	lim *rateLimiter
	mu  sync.Mutex
	srv []*http.Server

	// pages holds the parsed console templates keyed by page name. Tests may
	// replace entries to exercise rendering failures.
	pages map[string]*template.Template

	// claimMu guards claims, the in-memory lighthouse claim jobs. Claim
	// progress is deliberately never persisted.
	claimMu sync.Mutex
	claims  map[string]*claimJob

	// claimFn runs a lighthouse claim; tests stub it.
	claimFn func(ctx context.Context, network, link string) (*LighthouseRecord, error)

	// linkMu guards inviteLinks, the one-shot invite link presentations. Only
	// token hashes are persisted; the link itself lives here until first view.
	linkMu      sync.Mutex
	inviteLinks map[string]inviteLinkEntry

	// now is the console clock, swappable in tests.
	now func() time.Time
}

// NewServer builds a server around a service.
func NewServer(svc *Service) (*Server, error) {
	pages, err := admin.Pages()
	if err != nil {
		return nil, err
	}
	return &Server{
		svc:         svc,
		lim:         newRateLimiter(),
		pages:       pages,
		claims:      map[string]*claimJob{},
		claimFn:     svc.ClaimLighthouse,
		inviteLinks: map[string]inviteLinkEntry{},
		now:         time.Now,
	}, nil
}

// AdminHandler builds the wrapped loopback console handler.
func (s *Server) AdminHandler() http.Handler {
	mux := http.NewServeMux()
	s.adminRoutes(mux)
	return s.secureHeaders(mux)
}

// Run serves until ctx is cancelled.
func (s *Server) Run(ctx context.Context) error {
	s.svc.tunnels.StartAll(ctx)
	s.svc.startMaintenance(ctx)

	adminSrv := &http.Server{Handler: s.AdminHandler(), ReadHeaderTimeout: 10 * time.Second}
	adminLn, err := net.Listen("tcp", s.svc.cfg.AdminAddr)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.srv = []*http.Server{adminSrv}
	s.mu.Unlock()
	errCh := make(chan error, 1)
	go func() { errCh <- adminSrv.Serve(adminLn) }()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		adminSrv.Shutdown(shutdownCtx)
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// rateLimiter is a simple in-memory sliding-window limiter.
type rateLimiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

func newRateLimiter() *rateLimiter { return &rateLimiter{hits: map[string][]time.Time{}} }

func (l *rateLimiter) allow(key string, limit int, window time.Duration) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	cut := now.Add(-window)
	var kept []time.Time
	for _, t := range l.hits[key] {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= limit {
		l.hits[key] = kept
		return false
	}
	l.hits[key] = append(kept, now)
	return true
}
