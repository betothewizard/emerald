package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"

	"github.com/betothewizard/emerald/companion/internal/usage"
)

var (
	// ErrNotInstalled indicates the codex executable was not found.
	ErrNotInstalled = errors.New("codex CLI is not installed or not in PATH")
	// ErrNotSignedIn indicates Codex has no authenticated account.
	ErrNotSignedIn = errors.New("codex is not signed in; run `codex login` first")
	// ErrUnavailable indicates Codex could not return a compatible usage reading.
	ErrUnavailable = errors.New("codex usage is currently unavailable")
)

const maxLineBytes = 1024 * 1024 // 1 MiB

// Client reads Codex usage via the official `codex app-server` stdio JSON-RPC protocol.
type Client struct {
	Binary        string
	Args          []string
	Env           []string
	ClientVersion string
	Now           func() time.Time
}

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      *int   `json:"id,omitempty"`
	Method  string `json:"method"`
	Params  any    `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	ID     *int            `json:"id,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *rpcError       `json:"error,omitempty"`
}

type accountReadResult struct {
	Account            json.RawMessage `json:"account"`
	RequiresOpenAIAuth bool            `json:"requiresOpenaiAuth"`
}

// ReadUsage starts `codex app-server` over stdio, completes initialization,
// verifies authentication, queries `account/rateLimits/read`, and returns an
// allowlisted usage snapshot.
func (c Client) ReadUsage(ctx context.Context) (usage.Snapshot, error) {
	binary := c.Binary
	if binary == "" {
		binary = "codex"
	}
	args := c.Args
	if len(args) == 0 {
		args = []string{"app-server"}
	}
	version := c.ClientVersion
	if version == "" {
		version = "devel"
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
		return usage.Snapshot{}, fmt.Errorf("%w: start codex app-server", ErrUnavailable)
	}

	defer func() {
		_ = stdin.Close()
		cancel()
		_ = cmd.Wait()
	}()

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), maxLineBytes)

	send := func(msg rpcRequest) error {
		encoded, err := json.Marshal(msg)
		if err != nil {
			return err
		}
		encoded = append(encoded, '\n')
		if _, err := stdin.Write(encoded); err != nil {
			return fmt.Errorf("%w: write to codex app-server", ErrUnavailable)
		}
		return nil
	}

	waitForID := func(targetID int) (rpcResponse, error) {
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var msg rpcResponse
			if err := json.Unmarshal([]byte(line), &msg); err != nil {
				continue
			}
			if msg.ID == nil || *msg.ID != targetID {
				// Ignore asynchronous notifications or unrelated messages.
				continue
			}
			return msg, nil
		}
		if ctx.Err() != nil {
			return rpcResponse{}, fmt.Errorf("%w: %v", ErrUnavailable, ctx.Err())
		}
		if err := scanner.Err(); err != nil {
			return rpcResponse{}, fmt.Errorf("%w: read from codex app-server", ErrUnavailable)
		}
		return rpcResponse{}, fmt.Errorf("%w: codex app-server exited before responding", ErrUnavailable)
	}

	// 1. Initialize handshake.
	initID := 1
	if err := send(rpcRequest{
		JSONRPC: "2.0",
		ID:      &initID,
		Method:  "initialize",
		Params: map[string]any{
			"clientInfo": map[string]string{
				"name":    "emerald",
				"version": version,
			},
		},
	}); err != nil {
		return usage.Snapshot{}, err
	}
	initResp, err := waitForID(initID)
	if err != nil {
		return usage.Snapshot{}, err
	}
	if initResp.Error != nil {
		return usage.Snapshot{}, fmt.Errorf("%w: initialize failed (JSON-RPC %d)", ErrUnavailable, initResp.Error.Code)
	}

	if err := send(rpcRequest{
		JSONRPC: "2.0",
		Method:  "initialized",
		Params:  map[string]any{},
	}); err != nil {
		return usage.Snapshot{}, err
	}

	// 2. Check authentication state so signed-out users get a clear message.
	accountID := 2
	if err := send(rpcRequest{
		JSONRPC: "2.0",
		ID:      &accountID,
		Method:  "account/read",
		Params:  map[string]any{},
	}); err != nil {
		return usage.Snapshot{}, err
	}
	accountResp, err := waitForID(accountID)
	if err != nil {
		return usage.Snapshot{}, err
	}
	if accountResp.Error == nil && len(accountResp.Result) > 0 {
		var acc accountReadResult
		if err := json.Unmarshal(accountResp.Result, &acc); err == nil {
			if isJSONNullOrEmpty(acc.Account) && acc.RequiresOpenAIAuth {
				return usage.Snapshot{}, ErrNotSignedIn
			}
		}
	}

	// 3. Read rate limits.
	limitsID := 3
	if err := send(rpcRequest{
		JSONRPC: "2.0",
		ID:      &limitsID,
		Method:  "account/rateLimits/read",
		Params:  nil,
	}); err != nil {
		return usage.Snapshot{}, err
	}
	limitsResp, err := waitForID(limitsID)
	if err != nil {
		return usage.Snapshot{}, err
	}
	if limitsResp.Error != nil {
		if looksSignedOut(limitsResp.Error.Message) {
			return usage.Snapshot{}, ErrNotSignedIn
		}
		return usage.Snapshot{}, fmt.Errorf("%w: rate limits request failed (JSON-RPC %d)", ErrUnavailable, limitsResp.Error.Code)
	}

	snap, err := ParseRateLimits(limitsResp.Result, nowFn())
	if err != nil {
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
		strings.Contains(lower, "not authenticated") ||
		strings.Contains(lower, "unauthorized") ||
		strings.Contains(lower, "login")
}
