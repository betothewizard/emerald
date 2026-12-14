package antigravity

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/betothewizard/emerald/companion/internal/usage"
)

var (
	// ErrNotInstalled indicates the agy executable was not found.
	ErrNotInstalled = errors.New("agy CLI is not installed or not in PATH")
	// ErrNotSignedIn indicates Antigravity has no authenticated Google account.
	ErrNotSignedIn = errors.New("antigravity is not signed in; run `agy login` first")
	// ErrUnsupportedVersion indicates the installed agy CLI predates `agy usage`.
	ErrUnsupportedVersion = errors.New("agy CLI is too old; update to 1.5.22 or newer for `agy usage`")
	// ErrUnavailable indicates Antigravity could not return a usage reading.
	ErrUnavailable = errors.New("antigravity usage is currently unavailable")
)

const maxOutputBytes = 1024 * 1024 // 1 MiB

// Client reads Antigravity usage via the official `agy usage --json` subcommand.
type Client struct {
	Binary string
	Args   []string
	Env    []string
	Now    func() time.Time
}

type limitedBuffer struct {
	buf      bytes.Buffer
	maxBytes int
	overflow bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	remaining := l.maxBytes - l.buf.Len()
	if remaining > 0 {
		if len(p) <= remaining {
			l.buf.Write(p)
		} else {
			l.buf.Write(p[:remaining])
			l.overflow = true
		}
	} else {
		l.overflow = true
	}
	return len(p), nil
}

// ReadUsage executes `agy usage --json` and returns an allowlisted usage snapshot.
func (c Client) ReadUsage(ctx context.Context) (usage.Snapshot, error) {
	binary := c.Binary
	if binary == "" {
		binary = "agy"
	}
	args := c.Args
	if len(args) == 0 {
		args = []string{"usage", "--json"}
	}
	nowFn := c.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	if _, err := exec.LookPath(binary); err != nil {
		return usage.Snapshot{}, fmt.Errorf("%w: %v", ErrNotInstalled, err)
	}

	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.WaitDelay = 2 * time.Second
	if len(c.Env) > 0 {
		cmd.Env = c.Env
	}

	stdout := &limitedBuffer{maxBytes: maxOutputBytes}
	stderr := &limitedBuffer{maxBytes: maxOutputBytes}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	err := cmd.Run()
	if ctx.Err() != nil {
		return usage.Snapshot{}, fmt.Errorf("%w: %v", ErrUnavailable, ctx.Err())
	}
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return usage.Snapshot{}, ErrNotInstalled
		}
		combined := strings.ToLower(stderr.buf.String() + "\n" + stdout.buf.String())
		if looksSignedOut(combined) {
			return usage.Snapshot{}, ErrNotSignedIn
		}
		if looksUnsupportedVersion(combined) {
			return usage.Snapshot{}, ErrUnsupportedVersion
		}
		return usage.Snapshot{}, fmt.Errorf("%w: agy usage exited with error", ErrUnavailable)
	}
	if stdout.overflow {
		return usage.Snapshot{}, fmt.Errorf("%w: agy usage output exceeded limit", ErrUnavailable)
	}

	snap, err := ParseUsageOutput(stdout.buf.Bytes(), nowFn())
	if err != nil {
		return usage.Snapshot{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return snap, nil
}

func looksSignedOut(text string) bool {
	return strings.Contains(text, "please sign in") ||
		strings.Contains(text, "not signed in") ||
		strings.Contains(text, "unauthenticated")
}

func looksUnsupportedVersion(text string) bool {
	return strings.Contains(text, `unexpected argument "usage"`) ||
		strings.Contains(text, `unknown command "usage"`)
}
