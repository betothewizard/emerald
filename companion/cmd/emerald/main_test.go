package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/betothewizard/emerald/companion/internal/antigravity"
	"github.com/betothewizard/emerald/companion/internal/claude"
	"github.com/betothewizard/emerald/companion/internal/codex"
	"github.com/betothewizard/emerald/companion/internal/usage"
)

type stubReader struct {
	snap usage.Snapshot
	err  error
}

func (s stubReader) ReadUsage(context.Context) (usage.Snapshot, error) {
	return s.snap, s.err
}

func intPtr(v int) *int       { return &v }
func int64Ptr(v int64) *int64 { return &v }

func TestRunVersionAndUnknownCommand(t *testing.T) {
	var out, errBuf bytes.Buffer
	deps := cliDeps{stdout: &out, stderr: &errBuf, now: time.Now, loc: time.UTC}

	if code := run([]string{"--version"}, deps); code != 0 {
		t.Fatalf("--version exit = %d, want 0", code)
	}
	if !strings.HasPrefix(out.String(), "emerald ") {
		t.Fatalf("unexpected version output: %q", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"invalid-command"}, deps); code != 2 {
		t.Fatalf("invalid-command exit = %d, want 2", code)
	}
}

func TestRunUsageCodexTextAndJSON(t *testing.T) {
	now := time.Unix(1800000100, 0).UTC()
	sample := usage.Snapshot{
		Version:    usage.SchemaVersion,
		ObservedAt: int64Ptr(1800000000),
		Source:     usage.SourceOK,
		Primary: &usage.Window{
			UsedPercent:        25,
			WindowDurationMins: intPtr(300),
			ResetsAt:           int64Ptr(1800003600),
		},
		Secondary: &usage.Window{
			UsedPercent:        0,
			WindowDurationMins: intPtr(10080),
			ResetsAt:           int64Ptr(1800500000),
		},
	}

	t.Run("human readable output", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		deps := cliDeps{
			stdout:      &out,
			stderr:      &errBuf,
			codexReader: stubReader{snap: sample},
			now:         func() time.Time { return now },
			loc:         time.UTC,
		}
		if code := run([]string{"usage", "codex"}, deps); code != 0 {
			t.Fatalf("exit = %d, stderr = %q", code, errBuf.String())
		}
		text := out.String()
		for _, want := range []string{"codex (ok)", "primary (5h):", "25% used", "secondary (7d):", "0% used"} {
			if !strings.Contains(text, want) {
				t.Fatalf("output missing %q:\n%s", want, text)
			}
		}
	})

	t.Run("json output flag after provider", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		deps := cliDeps{
			stdout:      &out,
			stderr:      &errBuf,
			codexReader: stubReader{snap: sample},
			now:         func() time.Time { return now },
			loc:         time.UTC,
		}
		if code := run([]string{"usage", "codex", "--json"}, deps); code != 0 {
			t.Fatalf("exit = %d, stderr = %q", code, errBuf.String())
		}
		decoded, err := usage.Decode(bytes.TrimSpace(out.Bytes()))
		if err != nil {
			t.Fatalf("Decode output failed: %v\nraw: %s", err, out.String())
		}
		if decoded.Primary == nil || decoded.Primary.UsedPercent != 25 {
			t.Fatalf("decoded primary = %+v, want 25", decoded.Primary)
		}
	})

	t.Run("signed out error emits unavailable json", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		deps := cliDeps{
			stdout:      &out,
			stderr:      &errBuf,
			codexReader: stubReader{err: codex.ErrNotSignedIn},
			now:         func() time.Time { return now },
			loc:         time.UTC,
		}
		if code := run([]string{"usage", "--json", "codex"}, deps); code != 1 {
			t.Fatalf("exit = %d, want 1", code)
		}
		if !strings.Contains(errBuf.String(), "codex login") {
			t.Fatalf("expected signed-out guidance on stderr, got %q", errBuf.String())
		}
		var payload map[string]any
		if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &payload); err != nil {
			t.Fatalf("expected valid unavailable JSON on stdout, got %q (%v)", out.String(), err)
		}
		if payload["source"] != usage.SourceUnavailable {
			t.Fatalf("source = %v, want unavailable", payload["source"])
		}
	})

	t.Run("unsupported provider returns exit 2", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		deps := cliDeps{stdout: &out, stderr: &errBuf, codexReader: stubReader{}, now: time.Now, loc: time.UTC}
		if code := run([]string{"usage", "unknown-provider"}, deps); code != 2 {
			t.Fatalf("exit = %d, want 2", code)
		}
	})
}

func TestRunUsageClaudeTextJSONAndErrors(t *testing.T) {
	now := time.Unix(1800000100, 0).UTC()
	sample := usage.Snapshot{
		Version:    usage.SchemaVersion,
		ObservedAt: int64Ptr(1800000000),
		Source:     usage.SourceOK,
		Primary: &usage.Window{
			UsedPercent:        0,
			WindowDurationMins: intPtr(300),
			ResetsAt:           int64Ptr(1800003600),
		},
		Secondary: &usage.Window{
			UsedPercent:        59.8,
			WindowDurationMins: intPtr(10080),
			ResetsAt:           int64Ptr(1800500000),
		},
	}

	t.Run("claude text output", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		deps := cliDeps{
			stdout:       &out,
			stderr:       &errBuf,
			claudeReader: stubReader{snap: sample},
			now:          func() time.Time { return now },
			loc:          time.UTC,
		}
		if code := run([]string{"usage", "claude"}, deps); code != 0 {
			t.Fatalf("exit = %d, stderr = %q", code, errBuf.String())
		}
		text := out.String()
		for _, want := range []string{"claude (ok)", "primary (5h):", "0% used", "secondary (7d):", "59.8% used"} {
			if !strings.Contains(text, want) {
				t.Fatalf("output missing %q:\n%s", want, text)
			}
		}
	})

	t.Run("claude json output", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		deps := cliDeps{
			stdout:       &out,
			stderr:       &errBuf,
			claudeReader: stubReader{snap: sample},
			now:          func() time.Time { return now },
			loc:          time.UTC,
		}
		if code := run([]string{"usage", "claude", "--json"}, deps); code != 0 {
			t.Fatalf("exit = %d, stderr = %q", code, errBuf.String())
		}
		decoded, err := usage.Decode(bytes.TrimSpace(out.Bytes()))
		if err != nil {
			t.Fatalf("Decode output failed: %v", err)
		}
		if decoded.Secondary == nil || decoded.Secondary.UsedPercent != 59.8 {
			t.Fatalf("decoded secondary = %+v, want 59.8", decoded.Secondary)
		}
	})

	t.Run("claude signed out error", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		deps := cliDeps{
			stdout:       &out,
			stderr:       &errBuf,
			claudeReader: stubReader{err: claude.ErrNotSignedIn},
			now:          func() time.Time { return now },
			loc:          time.UTC,
		}
		if code := run([]string{"usage", "claude"}, deps); code != 1 {
			t.Fatalf("exit = %d, want 1", code)
		}
		if !strings.Contains(errBuf.String(), "claude auth login") {
			t.Fatalf("expected claude auth login guidance on stderr, got %q", errBuf.String())
		}
	})
}

func TestRunUsageAntigravityTextJSONAndErrors(t *testing.T) {
	now := time.Unix(1800000100, 0).UTC()
	sample := usage.Snapshot{
		Version:    usage.SchemaVersion,
		ObservedAt: int64Ptr(1800000000),
		Source:     usage.SourceOK,
		Primary: &usage.Window{
			UsedPercent:        1,
			WindowDurationMins: intPtr(300),
			ResetsAt:           int64Ptr(1800003600),
		},
		Secondary: &usage.Window{
			UsedPercent:        30.2,
			WindowDurationMins: intPtr(10080),
			ResetsAt:           int64Ptr(1800500000),
		},
		Extra: []usage.NamedWindow{
			{
				ID:                 "3p-5h",
				Label:              "Claude/GPT",
				UsedPercent:        0,
				WindowDurationMins: intPtr(300),
			},
		},
	}

	t.Run("antigravity alias agy prints text", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		deps := cliDeps{
			stdout:            &out,
			stderr:            &errBuf,
			antigravityReader: stubReader{snap: sample},
			now:               func() time.Time { return now },
			loc:               time.UTC,
		}
		if code := run([]string{"usage", "agy"}, deps); code != 0 {
			t.Fatalf("exit = %d, stderr = %q", code, errBuf.String())
		}
		text := out.String()
		for _, want := range []string{"antigravity (ok)", "primary (5h):", "1% used", "secondary (7d):", "30.2% used", "Claude/GPT (5h):", "0% used"} {
			if !strings.Contains(text, want) {
				t.Fatalf("output missing %q:\n%s", want, text)
			}
		}
	})

	t.Run("antigravity json output", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		deps := cliDeps{
			stdout:            &out,
			stderr:            &errBuf,
			antigravityReader: stubReader{snap: sample},
			now:               func() time.Time { return now },
			loc:               time.UTC,
		}
		if code := run([]string{"usage", "antigravity", "--json"}, deps); code != 0 {
			t.Fatalf("exit = %d, stderr = %q", code, errBuf.String())
		}
		decoded, err := usage.Decode(bytes.TrimSpace(out.Bytes()))
		if err != nil {
			t.Fatalf("Decode output failed: %v", err)
		}
		if len(decoded.Extra) != 1 || decoded.Extra[0].ID != "3p-5h" {
			t.Fatalf("unexpected decoded extra: %+v", decoded.Extra)
		}
	})

	t.Run("antigravity signed out error", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		deps := cliDeps{
			stdout:            &out,
			stderr:            &errBuf,
			antigravityReader: stubReader{err: antigravity.ErrNotSignedIn},
			now:               func() time.Time { return now },
			loc:               time.UTC,
		}
		if code := run([]string{"usage", "antigravity"}, deps); code != 1 {
			t.Fatalf("exit = %d, want 1", code)
		}
		if !strings.Contains(errBuf.String(), "agy login") {
			t.Fatalf("expected agy login guidance on stderr, got %q", errBuf.String())
		}
	})
}

func TestRunServeRejectsNonLoopbackAddr(t *testing.T) {
	var out, errBuf bytes.Buffer
	deps := cliDeps{stdout: &out, stderr: &errBuf, now: time.Now, loc: time.UTC}
	if code := run([]string{"serve", "--addr", "0.0.0.0:8787"}, deps); code != 2 {
		t.Fatalf("non-loopback serve exit = %d, want 2", code)
	}
	if !strings.Contains(errBuf.String(), "loopback") {
		t.Fatalf("expected loopback error on stderr, got %q", errBuf.String())
	}
}

func TestRunServeLANRequiresValidTokenAndTLSFlagsPair(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.token")

	var out, errBuf bytes.Buffer
	deps := cliDeps{stdout: &out, stderr: &errBuf, now: time.Now, loc: time.UTC}
	if code := run([]string{"serve", "--lan", "--token-file", missing}, deps); code != 2 {
		t.Fatalf("lan missing token exit = %d, want 2", code)
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"serve", "--tls-cert", "only-cert.pem"}, deps); code != 2 {
		t.Fatalf("partial tls flags exit = %d, want 2", code)
	}
}

func TestRunTokenInitAndRotate(t *testing.T) {
	dir := t.TempDir()
	tokPath := filepath.Join(dir, "device.token")

	var out, errBuf bytes.Buffer
	deps := cliDeps{stdout: &out, stderr: &errBuf, now: time.Now, loc: time.UTC}
	if code := run([]string{"token", "init", "--file", tokPath}, deps); code != 0 {
		t.Fatalf("token init exit = %d, stderr = %q", code, errBuf.String())
	}
	tok1 := strings.TrimSpace(out.String())
	if len(tok1) != 64 {
		t.Fatalf("token length = %d, want 64 hex chars", len(tok1))
	}

	// Second init without --force must fail cleanly.
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"token", "init", "--file", tokPath}, deps); code != 1 {
		t.Fatalf("duplicate token init exit = %d, want 1", code)
	}

	// Rotate must replace the token with a distinct 64-char value.
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"token", "rotate", "--file", tokPath}, deps); code != 0 {
		t.Fatalf("token rotate exit = %d, stderr = %q", code, errBuf.String())
	}
	tok2 := strings.TrimSpace(out.String())
	if len(tok2) != 64 || tok2 == tok1 {
		t.Fatalf("rotated token invalid or unchanged")
	}
}
