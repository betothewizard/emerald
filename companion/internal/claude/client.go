package claude

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/betothewizard/emerald/companion/internal/usage"
)

var (
	// ErrNotInstalled indicates the claude executable was not found.
	ErrNotInstalled = errors.New("claude CLI is not installed or not in PATH")
	// ErrNotSignedIn indicates Claude Code has no authenticated account.
	ErrNotSignedIn = errors.New("claude is not signed in; run `claude auth login` first")
	// ErrUnsupportedAccount indicates the account does not expose 5h/7d subscription limits (e.g. API key billing).
	ErrUnsupportedAccount = errors.New("claude subscription rate limits are unavailable for this account")
	// ErrUnavailable indicates Claude could not return a usage reading.
	ErrUnavailable = errors.New("claude usage is currently unavailable")
)

const (
	maxLineBytes = 1024 * 1024 // 1 MiB
	initReqID    = "emerald-init"
	usageReqID   = "emerald-usage"
)

// Client reads Claude Code usage via the official `claude` CLI stdio
// `stream-json` control protocol (`get_usage`). No prompt is submitted, no
// inference tokens are consumed, and no OAuth credentials are read by emerald.
type Client struct {
	Binary string
	Args   []string
	Env    []string
	Now    func() time.Time
}

type controlEnvelope struct {
	Type      string `json:"type"`
	RequestID string `json:"request_id"`
	Request   any    `json:"request"`
}

type incomingMessage struct {
	Type     string `json:"type"`
	Response *struct {
		Subtype   string          `json:"subtype"`
		RequestID string          `json:"request_id"`
		Response  json.RawMessage `json:"response"`
		Error     string          `json:"error"`
	} `json:"response"`
}

type initResult struct {
	Account json.RawMessage `json:"account"`
}

func defaultArgs() []string {
	return []string{
		"--print",
		"--verbose",
		"--input-format", "stream-json",
		"--output-format", "stream-json",
		"--no-session-persistence",
		"--strict-mcp-config",
		"--mcp-config", `{"mcpServers":{}}`,
		"--settings", `{"disableAllHooks":true}`,
		"--tools", "",
	}
}

// ReadUsage starts the local `claude` CLI in stream-json control mode, sends
// `initialize` and `get_usage` without any user prompt, and returns an
// allowlisted usage snapshot.
func (c Client) ReadUsage(ctx context.Context) (usage.Snapshot, error) {
	binary := c.Binary
	if binary == "" {
		binary = "claude"
	}
	args := c.Args
	if len(args) == 0 {
		args = defaultArgs()
	}
	nowFn := c.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	if _, err := exec.LookPath(binary); err != nil {
		return usage.Snapshot{}, fmt.Errorf("%w: %v", ErrNotInstalled, err)
	}

	cmdCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, binary, args...)
	cmd.WaitDelay = 2 * time.Second
	if len(c.Env) > 0 {
		cmd.Env = c.Env
	} else {
		cmd.Env = append(os.Environ(),
			"ENABLE_CLAUDEAI_MCP_SERVERS=false",
			"CLAUDE_CODE_AUTO_CONNECT_IDE=0",
			"CLAUDE_CODE_IDE_SKIP_AUTO_INSTALL=1",
		)
	}
	cmd.Stderr = io.Discard

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return usage.Snapshot{}, fmt.Errorf("%w: open stdin pipe", ErrUnavailable)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return usage.Snapshot{}, fmt.Errorf("%w: open stdout pipe", ErrUnavailable)
	}

	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return usage.Snapshot{}, ErrNotInstalled
		}
		return usage.Snapshot{}, fmt.Errorf("%w: start claude CLI", ErrUnavailable)
	}

	defer func() {
		_ = stdin.Close()
		cancel()
		_ = cmd.Wait()
	}()

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), maxLineBytes)

	send := func(reqID string, request any) error {
		encoded, err := json.Marshal(controlEnvelope{
			Type:      "control_request",
			RequestID: reqID,
			Request:   request,
		})
		if err != nil {
			return err
		}
		encoded = append(encoded, '\n')
		if _, err := stdin.Write(encoded); err != nil {
			return fmt.Errorf("%w: write to claude CLI", ErrUnavailable)
		}
		return nil
	}

	waitForResponse := func(targetID string) (subtype string, payload json.RawMessage, errMsg string, err error) {
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var msg incomingMessage
			if err := json.Unmarshal([]byte(line), &msg); err != nil {
				continue
			}
			if msg.Type != "control_response" || msg.Response == nil || msg.Response.RequestID != targetID {
				continue
			}
			return msg.Response.Subtype, msg.Response.Response, msg.Response.Error, nil
		}
		if ctx.Err() != nil {
			return "", nil, "", fmt.Errorf("%w: %v", ErrUnavailable, ctx.Err())
		}
		if err := scanner.Err(); err != nil {
			return "", nil, "", fmt.Errorf("%w: read from claude CLI", ErrUnavailable)
		}
		return "", nil, "", fmt.Errorf("%w: claude CLI exited before responding", ErrUnavailable)
	}

	// 1. Initialize control channel.
	if err := send(initReqID, map[string]any{"subtype": "initialize"}); err != nil {
		return usage.Snapshot{}, err
	}
	initSubtype, initPayload, initErr, err := waitForResponse(initReqID)
	if err != nil {
		return usage.Snapshot{}, err
	}
	if initSubtype != "success" {
		if looksSignedOut(initErr) {
			return usage.Snapshot{}, ErrNotSignedIn
		}
		return usage.Snapshot{}, fmt.Errorf("%w: initialize failed", ErrUnavailable)
	}
	if len(initPayload) > 0 {
		var initRes initResult
		if err := json.Unmarshal(initPayload, &initRes); err == nil {
			if isJSONNullOrEmpty(initRes.Account) {
				return usage.Snapshot{}, ErrNotSignedIn
			}
		}
	}

	// 2. Request subscription usage without scanning local transcripts (`skipBehaviors: true`).
	if err := send(usageReqID, map[string]any{
		"subtype":       "get_usage",
		"skipBehaviors": true,
	}); err != nil {
		return usage.Snapshot{}, err
	}
	usageSubtype, usagePayload, usageErr, err := waitForResponse(usageReqID)
	if err != nil {
		return usage.Snapshot{}, err
	}
	if usageSubtype != "success" {
		if looksSignedOut(usageErr) {
			return usage.Snapshot{}, ErrNotSignedIn
		}
		return usage.Snapshot{}, fmt.Errorf("%w: get_usage request failed", ErrUnavailable)
	}

	snap, err := ParseUsageResponse(usagePayload, nowFn())
	if err != nil {
		if errors.Is(err, ErrUnsupportedAccount) {
			return usage.Snapshot{}, ErrUnsupportedAccount
		}
		return usage.Snapshot{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return snap, nil
}

func isJSONNullOrEmpty(raw json.RawMessage) bool {
	trimmed := strings.TrimSpace(string(raw))
	return trimmed == "" || trimmed == "null"
}

func looksSignedOut(msg string) bool {
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "not signed in") ||
		strings.Contains(lower, "not logged in") ||
		strings.Contains(lower, "not authenticated") ||
		strings.Contains(lower, "unauthorized") ||
		strings.Contains(lower, "login")
}
