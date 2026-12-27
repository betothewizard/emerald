package server

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/betothewizard/emerald/companion/internal/usage"
)

// Reader fetches a live usage snapshot for one provider.
type Reader interface {
	ReadUsage(ctx context.Context) (usage.Snapshot, error)
}

// Config configures the companion server.
type Config struct {
	Readers         map[string]Reader
	RefreshInterval time.Duration
	ProviderTimeout time.Duration
	Now             func() time.Time
	// DeviceToken enables constant-time Bearer token auth for LAN clients.
	DeviceToken string
	// RequireAuthOnLoopback enforces DeviceToken even for 127.0.0.1 / ::1 clients.
	RequireAuthOnLoopback bool
}

// ListenOptions configures network binding and optional TLS for ListenAndServeWithOptions.
type ListenOptions struct {
	Addr        string
	AllowLAN    bool
	TLSCertFile string
	TLSKeyFile  string
}

type providerState struct {
	snap         usage.Snapshot
	failures     int
	nextTryAfter time.Time
}

// Service caches allowlisted usage snapshots across providers and serves them
// over a loopback-only HTTP API.
type Service struct {
	readers               map[string]Reader
	refreshInterval       time.Duration
	providerTimeout       time.Duration
	now                   func() time.Time
	deviceToken           string
	requireAuthOnLoopback bool

	mu     sync.RWMutex
	states map[string]*providerState

	chimes chan struct{}

	refreshMu   sync.Mutex
	refreshDone chan struct{}
}

// New constructs a Service with unavailable initial snapshots for all readers.
func New(cfg Config) *Service {
	refreshInterval := cfg.RefreshInterval
	if refreshInterval <= 0 {
		refreshInterval = 60 * time.Second
	}
	providerTimeout := cfg.ProviderTimeout
	if providerTimeout <= 0 {
		providerTimeout = 15 * time.Second
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	readers := make(map[string]Reader, len(cfg.Readers))
	states := make(map[string]*providerState, len(cfg.Readers))
	for name, r := range cfg.Readers {
		if r == nil {
			continue
		}
		readers[name] = r
		states[name] = &providerState{snap: usage.Unavailable()}
	}

	return &Service{
		readers:               readers,
		refreshInterval:       refreshInterval,
		providerTimeout:       providerTimeout,
		now:                   nowFn,
		deviceToken:           cfg.DeviceToken,
		requireAuthOnLoopback: cfg.RequireAuthOnLoopback,
		states:                states,
		chimes:                make(chan struct{}),
	}
}

// ValidateLoopbackAddr enforces that the HTTP server binds only to loopback.
func ValidateLoopbackAddr(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid listen address %q: %w", addr, err)
	}
	if host == "localhost" {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("listen address %q must be loopback (e.g. 127.0.0.1:8787)", addr)
	}
	return nil
}

// Snapshot returns the latest cached allowlisted bundle without invoking providers.
func (s *Service) Snapshot() usage.Bundle {
	s.mu.RLock()
	defer s.mu.RUnlock()

	providers := make(map[string]usage.Snapshot, len(s.states))
	for name, st := range s.states {
		providers[name] = cloneSnapshot(st.snap)
	}
	return usage.Bundle{
		Version:   usage.SchemaVersion,
		Providers: providers,
	}
}

// RefreshAll queries providers in parallel and updates the cached snapshots.
// Concurrent refresh requests coalesce onto the active refresh so repeated
// reload taps do not spawn duplicate provider subprocesses.
func (s *Service) RefreshAll(ctx context.Context, force bool) usage.Bundle {
	s.refreshMu.Lock()
	if s.refreshDone != nil {
		done := s.refreshDone
		s.refreshMu.Unlock()
		select {
		case <-done:
		case <-ctx.Done():
		}
		return s.Snapshot()
	}
	done := make(chan struct{})
	s.refreshDone = done
	s.refreshMu.Unlock()

	defer func() {
		s.refreshMu.Lock()
		close(done)
		s.refreshDone = nil
		s.refreshMu.Unlock()
	}()

	now := s.now()
	var wg sync.WaitGroup
	for name, reader := range s.readers {
		if !force && !s.shouldTry(name, now) {
			continue
		}
		wg.Add(1)
		go func(name string, reader Reader) {
			defer wg.Done()
			pCtx, cancel := context.WithTimeout(ctx, s.providerTimeout)
			defer cancel()
			snap, err := reader.ReadUsage(pCtx)
			s.recordResult(name, snap, err)
		}(name, reader)
	}
	wg.Wait()
	return s.Snapshot()
}

func (s *Service) shouldTry(name string, now time.Time) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st, ok := s.states[name]
	if !ok {
		return false
	}
	return !now.Before(st.nextTryAfter)
}

func (s *Service) recordResult(name string, snap usage.Snapshot, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	st, ok := s.states[name]
	if !ok {
		return
	}
	if err == nil && snap.Validate() == nil {
		st.snap = cloneSnapshot(snap)
		st.failures = 0
		st.nextTryAfter = time.Time{}
		return
	}

	// Preserve the last known reading and timestamp, marking source unavailable.
	st.snap.Version = usage.SchemaVersion
	st.snap.Source = usage.SourceUnavailable
	st.failures++
	backoff := s.refreshInterval
	for i := 1; i < st.failures && backoff < 10*time.Minute; i++ {
		backoff *= 2
	}
	if backoff > 10*time.Minute {
		backoff = 10 * time.Minute
	}
	st.nextTryAfter = s.now().Add(backoff)
}

// StartBackgroundRefresh kicks off an initial refresh and polls periodically
// until ctx is cancelled.
func (s *Service) StartBackgroundRefresh(ctx context.Context) {
	go func() {
		s.RefreshAll(ctx, true)
		ticker := time.NewTicker(s.refreshInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.RefreshAll(ctx, false)
			}
		}
	}()
}

// Handler serves usage and the read-only device chime stream.
func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}` + "\n"))
	})
	mux.HandleFunc("GET /v1/usage", s.withAuth(func(w http.ResponseWriter, _ *http.Request) {
		writeBundle(w, s.Snapshot())
	}))
	mux.HandleFunc("POST /v1/refresh", s.withAuth(func(w http.ResponseWriter, r *http.Request) {
		bundle := s.RefreshAll(r.Context(), true)
		writeBundle(w, bundle)
	}))
	if s.deviceToken != "" {
		mux.HandleFunc("GET /v1/chime", s.withAuth(s.waitForChime))
	}
	return mux
}

func (s *Service) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.deviceToken != "" {
			if s.requireAuthOnLoopback || !isLoopbackRemote(r.RemoteAddr) {
				if !VerifyBearer(r.Header.Get("Authorization"), s.deviceToken) {
					w.Header().Set("WWW-Authenticate", `Bearer realm="emerald"`)
					http.Error(w, "unauthorized", http.StatusUnauthorized)
					return
				}
			}
		}
		next(w, r)
	}
}

func writeBundle(w http.ResponseWriter, bundle usage.Bundle) {
	raw, err := usage.EncodeBundle(bundle)
	if err != nil {
		http.Error(w, "encode usage bundle failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(append(raw, '\n'))
}

// ListenAndServe validates addr is loopback, starts background polling, and
// serves HTTP until ctx is cancelled.
func (s *Service) ListenAndServe(ctx context.Context, addr string) error {
	return s.ListenAndServeWithOptions(ctx, ListenOptions{Addr: addr})
}

// ListenAndServeWithOptions binds according to opts, enforcing a valid
// DeviceToken whenever LAN access is enabled, and serves HTTP or HTTPS until
// ctx is cancelled.
func (s *Service) ListenAndServeWithOptions(ctx context.Context, opts ListenOptions) error {
	if opts.AllowLAN {
		if err := ValidateToken(s.deviceToken); err != nil {
			return fmt.Errorf("LAN mode requires a valid device token: %w", err)
		}
	} else {
		if err := ValidateLoopbackAddr(opts.Addr); err != nil {
			return err
		}
	}
	if (opts.TLSCertFile == "") != (opts.TLSKeyFile == "") {
		return errors.New("both --tls-cert and --tls-key must be set together")
	}

	ln, err := net.Listen("tcp", opts.Addr)
	if err != nil {
		return err
	}

	s.StartBackgroundRefresh(ctx)

	httpServer := &http.Server{
		Handler:           s.Handler(),
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 5 * time.Second,
		TLSConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
		},
	}

	errCh := make(chan error, 1)
	go func() {
		var serveErr error
		if opts.TLSCertFile != "" {
			serveErr = httpServer.ServeTLS(ln, opts.TLSCertFile, opts.TLSKeyFile)
		} else {
			serveErr = httpServer.Serve(ln)
		}
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- serveErr
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
		return nil
	case err := <-errCh:
		return err
	}
}

func cloneSnapshot(s usage.Snapshot) usage.Snapshot {
	out := s
	if s.ObservedAt != nil {
		v := *s.ObservedAt
		out.ObservedAt = &v
	}
	if s.Primary != nil {
		w := cloneWindow(s.Primary)
		out.Primary = w
	}
	if s.Secondary != nil {
		w := cloneWindow(s.Secondary)
		out.Secondary = w
	}
	if len(s.Extra) > 0 {
		out.Extra = make([]usage.NamedWindow, len(s.Extra))
		for i, e := range s.Extra {
			cp := e
			if e.WindowDurationMins != nil {
				d := *e.WindowDurationMins
				cp.WindowDurationMins = &d
			}
			if e.ResetsAt != nil {
				r := *e.ResetsAt
				cp.ResetsAt = &r
			}
			out.Extra[i] = cp
		}
	}
	return out
}

func cloneWindow(w *usage.Window) *usage.Window {
	cp := *w
	if w.WindowDurationMins != nil {
		d := *w.WindowDurationMins
		cp.WindowDurationMins = &d
	}
	if w.ResetsAt != nil {
		r := *w.ResetsAt
		cp.ResetsAt = &r
	}
	return &cp
}
