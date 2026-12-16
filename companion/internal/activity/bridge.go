package activity

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// Run exits when the Mac app closes its pipe. No hook traffic or session IDs
// go through the usage server, even when LAN mode is enabled.
func Run(in io.Reader, out io.Writer) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, "Library", "Application Support", "emerald", "hooks")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	path := filepath.Join(dir, "activity.sock")
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSocket != 0 {
		if conn, err := net.DialTimeout("unix", path, time.Second); err == nil {
			conn.Close()
			return os.ErrExist
		}
		if err = os.Remove(path); err != nil {
			return err
		}
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	defer listener.Close()
	if err = os.Chmod(path, 0600); err != nil {
		return err
	}
	hooks := make(chan Event, 256)
	server := &http.Server{ReadTimeout: time.Second, WriteTimeout: time.Second, MaxHeaderBytes: 4096, Handler: handler(hooks)}
	go server.Serve(listener)
	defer server.Close()
	tracker := New()
	scanner := bufio.NewScanner(in)
	scanner.Buffer(nil, 1024*1024)
	enc := json.NewEncoder(out)
	for scanner.Scan() {
		var snapshot []Event
		if err := json.Unmarshal(scanner.Bytes(), &snapshot); err != nil {
			return err
		}
		now := time.Now()
		for n := len(hooks); n > 0; n-- {
			tracker.Hook(<-hooks, now)
		}
		if err := enc.Encode(tracker.Sample(snapshot, now)); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func handler(ch chan<- Event) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var e Event
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
		d.DisallowUnknownFields()
		if r.Method != "POST" || r.URL.Path != "/hook" || d.Decode(&e) != nil || e.Session == "" || e.Run != "" ||
			(e.Provider != "codex" && e.Provider != "claude" && e.Provider != "agy") ||
			(e.State != "running" && e.State != "waiting" && e.State != "done" && e.State != "cancel") {
			w.WriteHeader(400)
			return
		}
		select {
		case ch <- e:
			w.WriteHeader(204)
		default:
			w.WriteHeader(503)
		}
	}
}
