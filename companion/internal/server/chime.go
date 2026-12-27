package server

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Only the local Unix socket can publish. A signal has no payload, history or
// ID. An unbuffered channel hands it to one currently listening board.
func (s *Service) waitForChime(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	select {
	case <-r.Context().Done():
		return
	case <-time.After(20 * time.Second):
		w.WriteHeader(http.StatusNoContent)
	case <-s.chimes:
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("done"))
	}
}

func (s *Service) notify(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != "/chime" || r.ContentLength != 0 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	select {
	case s.chimes <- struct{}{}:
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusServiceUnavailable)
	}
}

// ListenForChimes lives across DHCP changes, independently of the LAN listener.
func (s *Service) ListenForChimes(ctx context.Context, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSocket != 0 {
		conn, err := net.DialTimeout("unix", path, time.Second)
		if err == nil {
			conn.Close()
			return os.ErrExist
		}
		if !errors.Is(err, syscall.ECONNREFUSED) {
			return err
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	defer ln.Close()
	if err := os.Chmod(path, 0600); err != nil {
		return err
	}
	local := &http.Server{Handler: http.HandlerFunc(s.notify), ReadTimeout: time.Second, WriteTimeout: time.Second, MaxHeaderBytes: 4096}
	stop := context.AfterFunc(ctx, func() { local.Close() })
	defer stop()
	if err := local.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
