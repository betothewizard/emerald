package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/betothewizard/emerald/companion/internal/usage"
)

type fakeReader struct {
	mu    sync.Mutex
	snap  usage.Snapshot
	err   error
	delay time.Duration
	calls atomic.Int32
}

func (f *fakeReader) ReadUsage(ctx context.Context) (usage.Snapshot, error) {
	f.calls.Add(1)
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return usage.Snapshot{}, ctx.Err()
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.snap, f.err
}

func (f *fakeReader) set(snap usage.Snapshot, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snap = snap
	f.err = err
}

func intPtr(v int) *int       { return &v }
func int64Ptr(v int64) *int64 { return &v }

func TestValidateLoopbackAddr(t *testing.T) {
	for _, okAddr := range []string{"127.0.0.1:8787", "localhost:8787", "[::1]:8787"} {
		if err := ValidateLoopbackAddr(okAddr); err != nil {
			t.Fatalf("expected loopback addr %q to be valid, got %v", okAddr, err)
		}
	}
	for _, badAddr := range []string{"0.0.0.0:8787", ":8787", "192.168.1.10:8787", "example.com:8787"} {
		if err := ValidateLoopbackAddr(badAddr); err == nil {
			t.Fatalf("expected non-loopback addr %q to be rejected", badAddr)
		}
	}
}

func TestCachingFailurePreservationAndRefreshCoalescing(t *testing.T) {
	now := time.Unix(1800000000, 0).UTC()
	codexReader := &fakeReader{
		snap: usage.Snapshot{
			Version:    usage.SchemaVersion,
			ObservedAt: int64Ptr(1800000000),
			Source:     usage.SourceOK,
			Primary:    &usage.Window{UsedPercent: 42, WindowDurationMins: intPtr(300)},
		},
		delay: 40 * time.Millisecond,
	}
	claudeReader := &fakeReader{
		err: errors.New("offline"),
	}

	svc := New(Config{
		Readers: map[string]Reader{
			"codex":  codexReader,
			"claude": claudeReader,
		},
		RefreshInterval: time.Minute,
		ProviderTimeout: 2 * time.Second,
		Now:             func() time.Time { return now },
	})

	handler := svc.Handler()

	// Concurrent POST /v1/refresh requests must coalesce into one provider call each.
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodPost, "/v1/refresh", nil)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Errorf("POST /v1/refresh status = %d, want 200", rec.Code)
			}
		}()
	}
	wg.Wait()

	if got := codexReader.calls.Load(); got != 1 {
		t.Fatalf("expected coalesced refresh to call codex once, got %d", got)
	}

	// GET /v1/usage must serve from memory without calling providers or advancing observedAt.
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/usage", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/usage status = %d, want 200", rec.Code)
	}
	if got := codexReader.calls.Load(); got != 1 {
		t.Fatalf("GET /v1/usage triggered provider call (calls=%d)", got)
	}

	var bundle usage.Bundle
	if err := json.Unmarshal(rec.Body.Bytes(), &bundle); err != nil {
		t.Fatalf("decode bundle: %v", err)
	}
	if bundle.Providers["codex"].Source != usage.SourceOK || bundle.Providers["codex"].Primary.UsedPercent != 42 {
		t.Fatalf("unexpected codex snapshot: %+v", bundle.Providers["codex"])
	}
	if bundle.Providers["claude"].Source != usage.SourceUnavailable || bundle.Providers["claude"].ObservedAt != nil {
		t.Fatalf("unexpected failed claude snapshot: %+v", bundle.Providers["claude"])
	}

	// Subsequent failure on codex must keep last known value and observedAt while marking source unavailable.
	codexReader.set(usage.Snapshot{}, errors.New("temporary failure"))
	svc.RefreshAll(context.Background(), true)
	afterFail := svc.Snapshot().Providers["codex"]
	if afterFail.Source != usage.SourceUnavailable {
		t.Fatalf("codex source after failure = %q, want unavailable", afterFail.Source)
	}
	if afterFail.ObservedAt == nil || *afterFail.ObservedAt != 1800000000 {
		t.Fatalf("codex observedAt after failure = %v, want preserved 1800000000", afterFail.ObservedAt)
	}
	if afterFail.Primary == nil || afterFail.Primary.UsedPercent != 42 {
		t.Fatalf("codex primary after failure = %+v, want preserved 42%%", afterFail.Primary)
	}
}

func TestLANBearerAuthAndLoopbackBypass(t *testing.T) {
	token, err := GenerateToken()
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}
	svc := New(Config{
		Readers:     map[string]Reader{"codex": &fakeReader{snap: usage.Unavailable()}},
		DeviceToken: token,
	})
	handler := svc.Handler()

	// Remote LAN request without token must get 401.
	reqNoAuth := httptest.NewRequest(http.MethodGet, "/v1/usage", nil)
	reqNoAuth.RemoteAddr = "192.168.1.42:54321"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, reqNoAuth)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("LAN no-auth status = %d, want 401", rec.Code)
	}

	// Remote LAN request with wrong token must get 401.
	reqWrong := httptest.NewRequest(http.MethodPost, "/v1/refresh", nil)
	reqWrong.RemoteAddr = "192.168.1.42:54321"
	reqWrong.Header.Set("Authorization", "Bearer wrong-token-value-0000")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, reqWrong)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("LAN wrong-token status = %d, want 401", rec.Code)
	}

	// Remote LAN request with valid Bearer token must succeed.
	reqValid := httptest.NewRequest(http.MethodGet, "/v1/usage", nil)
	reqValid.RemoteAddr = "192.168.1.42:54321"
	reqValid.Header.Set("Authorization", "Bearer "+token)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, reqValid)
	if rec.Code != http.StatusOK {
		t.Fatalf("LAN valid-token status = %d, want 200", rec.Code)
	}

	// Local simulator on loopback works without a token by default.
	reqLocal := httptest.NewRequest(http.MethodGet, "/v1/usage", nil)
	reqLocal.RemoteAddr = "127.0.0.1:50000"
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, reqLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("loopback bypass status = %d, want 200", rec.Code)
	}

	// Health endpoint stays readable for local liveness checks.
	reqHealth := httptest.NewRequest(http.MethodGet, "/v1/health", nil)
	reqHealth.RemoteAddr = "192.168.1.42:54321"
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, reqHealth)
	if rec.Code != http.StatusOK {
		t.Fatalf("health status = %d, want 200", rec.Code)
	}
}

func TestTokenFileLifecycleAndLANRequiresToken(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "emerald", "device.token")

	tok1, err := GenerateToken()
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}
	if err := WriteTokenFile(path, tok1, false); err != nil {
		t.Fatalf("WriteTokenFile: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat token file: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("token file perm = %o, want 0600", perm)
	}

	// Second write without overwrite must fail with ErrTokenExists.
	if err := WriteTokenFile(path, tok1, false); !errors.Is(err, ErrTokenExists) {
		t.Fatalf("duplicate write err = %v, want ErrTokenExists", err)
	}

	// Rotate overwrites cleanly.
	tok2, err := GenerateToken()
	if err != nil {
		t.Fatalf("GenerateToken 2: %v", err)
	}
	if err := WriteTokenFile(path, tok2, true); err != nil {
		t.Fatalf("rotate WriteTokenFile: %v", err)
	}
	loaded, err := LoadTokenFile(path)
	if err != nil || loaded != tok2 {
		t.Fatalf("LoadTokenFile = (%q, %v), want %q", loaded, err, tok2)
	}

	// LAN mode without a token must refuse to start.
	svc := New(Config{})
	if err := svc.ListenAndServeWithOptions(context.Background(), ListenOptions{
		Addr:     "0.0.0.0:0",
		AllowLAN: true,
	}); err == nil {
		t.Fatal("expected LAN mode without token to fail")
	}
}
