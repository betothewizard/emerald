package server

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestChimeRoutes(t *testing.T) {
	for _, tc := range []struct {
		token, auth, method, path string
		status                    int
	}{
		{"", "", "GET", "/v1/chime", 404},
		{"secret", "", "GET", "/v1/chime", 401},
		{"secret", "wrong", "GET", "/v1/chime", 401},
		{"secret", "secret", "POST", "/v1/chime", 405},
		{"secret", "secret", "POST", "/chime", 404},
		{"secret", "secret", "HEAD", "/v1/chime", 405},
	} {
		s := New(Config{DeviceToken: tc.token})
		r := httptest.NewRequest(tc.method, tc.path, nil)
		r.Header.Set("Authorization", "Bearer "+tc.auth)
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%s %s: %d, want %d", tc.method, tc.path, w.Code, tc.status)
		}
	}
}

func TestLiveBoardChime(t *testing.T) {
	s := New(Config{DeviceToken: "device", RequireAuthOnLoopback: true})
	dir, err := os.MkdirTemp("", "chime")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "chime.sock")
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	stopped := make(chan error, 1)
	go func() { stopped <- s.ListenForChimes(ctx, path) }()
	local := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", path)
	}}, Timeout: time.Second}
	defer local.CloseIdleConnections()
	send := func(body string) int {
		res, err := local.Post("http://localhost/chime", "text/plain", strings.NewReader(body))
		if err != nil {
			return 0
		}
		res.Body.Close()
		return res.StatusCode
	}
	for send("") == 0 && ctx.Err() == nil {
		time.Sleep(time.Millisecond)
	}
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0600 {
		t.Fatalf("private socket: %v %v", st, err)
	}
	if send("session") != 400 || send("") != 503 {
		t.Fatal("unexpected body or offline event accepted")
	}
	board := httptest.NewServer(s.Handler())
	defer board.Close()
	response := make(chan string, 1)
	go func() {
		req, _ := http.NewRequestWithContext(ctx, "GET", board.URL+"/v1/chime", nil)
		req.Header.Set("Authorization", "Bearer device")
		res, err := board.Client().Do(req)
		if err != nil {
			response <- err.Error()
			return
		}
		defer res.Body.Close()
		data, _ := io.ReadAll(res.Body)
		response <- string(data)
	}()
	for send("") != 204 {
		select {
		case got := <-response:
			t.Fatalf("replayed event: %q", got)
		case <-ctx.Done():
			t.Fatal("no waiter")
		case <-time.After(time.Millisecond):
		}
	}
	if got := <-response; got != "done" {
		t.Fatalf("unexpected signal %q", got)
	}
	if send("") != 503 {
		t.Fatal("event buffered after device disconnected")
	}
	cancel()
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
}
