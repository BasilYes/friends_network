package provider

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"sync"
	"time"
)

// Server serves only the loopback administration UI and API. The provider has
// no device-facing listener; hosts reach it only through a lighthouse relay.
type Server struct {
	svc *Service
	lim *rateLimiter
	mu  sync.Mutex
	srv []*http.Server
}

// NewServer builds a server around a service.
func NewServer(svc *Service) *Server {
	return &Server{svc: svc, lim: newRateLimiter()}
}

// Run serves until ctx is cancelled.
func (s *Server) Run(ctx context.Context) error {
	s.svc.tunnels.StartAll(ctx)
	s.svc.startMaintenance(ctx)

	adminMux := http.NewServeMux()
	s.adminRoutes(adminMux)
	adminSrv := &http.Server{Handler: adminMux, ReadHeaderTimeout: 10 * time.Second}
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
