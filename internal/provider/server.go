package provider

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/signing"
)

const maxRequestBody = 8 << 20

type ctxKey int

const deviceKey ctxKey = iota

// Server serves the loopback admin UI and the device API. The device API is
// TLS with the provider control-plane certificate so that TLS is end-to-end
// through a lighthouse transfer endpoint.
type Server struct {
	svc     *Service
	lim     *rateLimiter
	replays *replayCache
	mu      sync.Mutex
	srv     []*http.Server
}

// NewServer builds a server around a service.
func NewServer(svc *Service) *Server {
	return &Server{svc: svc, lim: newRateLimiter(), replays: newReplayCache()}
}

// Run serves until ctx is cancelled.
func (s *Server) Run(ctx context.Context) error {
	s.svc.tunnels.StartAll(ctx)
	deviceMux := http.NewServeMux()
	s.deviceRoutes(deviceMux)
	adminMux := http.NewServeMux()
	s.adminRoutes(adminMux)

	devLn, err := net.Listen("tcp", s.svc.cfg.DeviceAddr)
	if err != nil {
		return err
	}
	devTLS := tls.NewListener(devLn, &tls.Config{
		Certificates: []tls.Certificate{s.svc.cp.TLSCert},
		MinVersion:   tls.VersionTLS13,
		ClientAuth:   tls.NoClientCert,
	})
	devSrv := &http.Server{Handler: deviceMux, ReadHeaderTimeout: 10 * time.Second}
	adminSrv := &http.Server{Handler: adminMux, ReadHeaderTimeout: 10 * time.Second}
	adminLn, err := net.Listen("tcp", s.svc.cfg.AdminAddr)
	if err != nil {
		devLn.Close()
		return err
	}
	s.mu.Lock()
	s.srv = []*http.Server{devSrv, adminSrv}
	s.mu.Unlock()
	errCh := make(chan error, 2)
	go func() { errCh <- devSrv.Serve(devTLS) }()
	go func() { errCh <- adminSrv.Serve(adminLn) }()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		devSrv.Shutdown(shutdownCtx)
		adminSrv.Shutdown(shutdownCtx)
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func (s *Server) deviceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/v1/version", s.handleVersion)
	mux.HandleFunc("/v1/ping", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, map[string]string{"status": "ok"}) })
	mux.Handle("/v1/enroll", s.rateLimit("enroll", 10, time.Minute, http.HandlerFunc(s.handleEnroll)))
	mux.Handle("/v1/state", s.auth(http.HandlerFunc(s.handleState)))
	mux.Handle("/v1/renew", s.auth(http.HandlerFunc(s.handleRenew)))
	mux.Handle("/v1/health", s.auth(http.HandlerFunc(s.handleHealth)))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeAPIError(w, 404, apiv1.APIError(apiv1.CodeNotFound, "not found"))
	})
}

func (s *Server) handleVersion(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"api_version": apiv1.Version, "supported": apiv1.SupportedVersions, "provider_id": s.svc.provider.ID})
}

func (s *Server) handleEnroll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, 405, apiv1.APIError(apiv1.CodeBadRequest, "method not allowed"))
		return
	}
	if v := r.Header.Get(apiv1.HeaderAPIVersion); v != "" && v != apiv1.Version {
		writeAPIError(w, 400, apiv1.Incompatible(v))
		return
	}
	var req apiv1.EnrollmentRequest
	if err := apiv1.DecodeStrict(io.LimitReader(r.Body, maxRequestBody), &req); err != nil {
		writeAPIError(w, 400, apiv1.APIError(apiv1.CodeBadRequest, "invalid enrollment request: "+err.Error()))
		return
	}
	state, err := s.svc.Enroll(r.Context(), req)
	if err != nil {
		var ee *EnrollmentError
		if errors.As(err, &ee) {
			writeAPIError(w, ee.Status, ee.Response)
			return
		}
		writeAPIError(w, 500, apiv1.APIError(apiv1.CodeInternal, err.Error()))
		return
	}
	writeJSON(w, 200, apiv1.EnrollmentResponse{State: *state})
}

// auth verifies the signed device request.
func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if v := r.Header.Get(apiv1.HeaderAPIVersion); v != apiv1.Version {
			writeAPIError(w, 400, apiv1.Incompatible(v))
			return
		}
		if r.Header.Get(apiv1.HeaderProvider) != s.svc.provider.ID {
			writeAPIError(w, 403, apiv1.APIError(apiv1.CodeForbidden, "request is for a different provider"))
			return
		}
		pub, err := signing.ParsePublicKeyHeader(r.Header.Get(apiv1.HeaderDeviceKey))
		if err != nil {
			writeAPIError(w, 401, apiv1.APIError(apiv1.CodeUnauthorized, "invalid device key"))
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBody))
		if err != nil {
			writeAPIError(w, 400, apiv1.APIError(apiv1.CodeBadRequest, "read body: "+err.Error()))
			return
		}
		device, err := s.svc.store.GetDeviceByKey(r.Context(), s.svc.provider.ID, signing.PublicKeyHeader(pub))
		if err != nil {
			writeAPIError(w, 401, apiv1.APIError(apiv1.CodeUnauthorized, "unknown device"))
			return
		}
		if err := signing.Verify(pub, s.svc.provider.ID, r.Method, r.URL.RequestURI(), body,
			r.Header.Get(apiv1.HeaderTimestamp), r.Header.Get(apiv1.HeaderNonce), r.Header.Get(apiv1.HeaderSignature), time.Now(), signing.MaxClockSkew); err != nil {
			status := 401
			if errors.Is(err, signing.ErrStale) {
				status = 401
			}
			writeAPIError(w, status, apiv1.APIError(apiv1.CodeUnauthorized, err.Error()))
			return
		}
		nonce := r.Header.Get(apiv1.HeaderNonce)
		if !s.replays.Add(s.svc.provider.ID+"|"+r.Header.Get(apiv1.HeaderDeviceKey)+"|"+nonce, time.Now(), 2*signing.MaxClockSkew) {
			writeAPIError(w, 409, apiv1.APIError(apiv1.CodeConflict, "request nonce has already been used"))
			return
		}
		r.Body = io.NopCloser(bytesReader(body))
		r.ContentLength = int64(len(body))
		device.LastSeen = time.Now()
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), deviceKey, device)))
	})
}

func deviceFrom(r *http.Request) *Device {
	d, _ := r.Context().Value(deviceKey).(*Device)
	return d
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, 405, apiv1.APIError(apiv1.CodeBadRequest, "method not allowed"))
		return
	}
	var req struct {
		NetworkID string `json:"network_id"`
	}
	if err := apiv1.DecodeStrict(io.LimitReader(r.Body, maxRequestBody), &req); err != nil {
		writeAPIError(w, 400, apiv1.APIError(apiv1.CodeBadRequest, err.Error()))
		return
	}
	state, err := s.svc.StateForDevice(r.Context(), deviceFrom(r), req.NetworkID)
	if err != nil {
		writeAPIError(w, 404, apiv1.APIError(apiv1.CodeNotFound, err.Error()))
		return
	}
	writeJSON(w, 200, apiv1.StateResponse{State: *state})
}

func (s *Server) handleRenew(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, 405, apiv1.APIError(apiv1.CodeBadRequest, "method not allowed"))
		return
	}
	var req apiv1.RenewalRequest
	if err := apiv1.DecodeStrict(io.LimitReader(r.Body, maxRequestBody), &req); err != nil {
		writeAPIError(w, 400, apiv1.APIError(apiv1.CodeBadRequest, err.Error()))
		return
	}
	state, err := s.svc.Renew(r.Context(), deviceFrom(r), req.NetworkID)
	if err != nil {
		writeAPIError(w, 400, apiv1.APIError(apiv1.CodeBadRequest, err.Error()))
		return
	}
	writeJSON(w, 200, apiv1.RenewalResponse{State: *state})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, 405, apiv1.APIError(apiv1.CodeBadRequest, "method not allowed"))
		return
	}
	var req apiv1.HealthRequest
	body, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBody))
	if err != nil {
		writeAPIError(w, 400, apiv1.APIError(apiv1.CodeBadRequest, err.Error()))
		return
	}
	if err := apiv1.DecodeStrictBytes(body, &req); err != nil {
		writeAPIError(w, 400, apiv1.APIError(apiv1.CodeBadRequest, err.Error()))
		return
	}
	dev := deviceFrom(r)
	host, err := s.svc.store.GetHostByDevice(r.Context(), req.NetworkID, dev.ID)
	if err != nil {
		writeAPIError(w, 404, apiv1.APIError(apiv1.CodeNotFound, "no membership"))
		return
	}
	now := s.svc.Now()
	if err := s.svc.store.UpdateHostHealth(r.Context(), host.ID, req.Revision, mustJSON(req), req.TransferEndpoint, now); err != nil {
		writeAPIError(w, 500, apiv1.APIError(apiv1.CodeInternal, err.Error()))
		return
	}
	// Keep the device's last-seen current.
	_, _ = s.svc.store.UpsertDevice(r.Context(), Device{ID: dev.ID, ProviderID: dev.ProviderID, APIPubKey: dev.APIPubKey,
		Name: dev.Name, OS: dev.OS, Arch: dev.Arch, AgentVersion: req.AgentVersion, CreatedAt: dev.CreatedAt, LastSeen: now})
	writeJSON(w, 200, apiv1.HealthResponse{OK: true, ProviderSeenAt: now, StaleAfterSeconds: int(s.svc.cfg.StaleAfter().Seconds())})
}

// rateLimit applies a naive per-remote-IP sliding window.
func (s *Server) rateLimit(name string, limit int, window time.Duration, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := r.RemoteAddr
		if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
			ip = h
		}
		if !s.lim.allow(name+":"+ip, limit, window) {
			writeAPIError(w, 429, apiv1.APIError(apiv1.CodeRateLimited, "too many attempts; try again later"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeAPIError(w http.ResponseWriter, status int, e apiv1.ErrorResponse) {
	writeJSON(w, status, e)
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

// replayCache remembers request nonces for the timestamp window so that a
// captured signed request cannot be replayed.
type replayCache struct {
	mu   sync.Mutex
	seen map[string]time.Time
}

func newReplayCache() *replayCache { return &replayCache{seen: map[string]time.Time{}} }

// Add records key until now+ttl. It returns false when key is still live.
func (c *replayCache) Add(key string, now time.Time, ttl time.Duration) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, exp := range c.seen {
		if !exp.After(now) {
			delete(c.seen, k)
		}
	}
	if exp, ok := c.seen[key]; ok && exp.After(now) {
		return false
	}
	c.seen[key] = now.Add(ttl)
	return true
}

var _ = strings.TrimSpace
