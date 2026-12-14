package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/betothewizard/emerald/companion/internal/usage"
)

func TestParseRateLimitsPrefersCodexAndStripsSecrets(t *testing.T) {
	observed := time.Unix(1800000000, 0).UTC()
	injectedSecret := "acct_SENSITIVE_ID_999999"
	raw := json.RawMessage(`{
		"accountId": "` + injectedSecret + `",
		"email": "secret@example.com",
		"rateLimitUpsell": {"title": "Buy more"},
		"rateLimits": {
			"limitId": "codex_spark",
			"primary": {"usedPercent": 99, "windowDurationMins": 300, "resetsAt": 1800010000}
		},
		"rateLimitsByLimitId": {
			"codex_spark": {
				"limitId": "codex_spark",
				"primary": {"usedPercent": 88, "windowDurationMins": 300, "resetsAt": 1800010000}
			},
			"codex": {
				"limitId": "codex",
				"primary": {"usedPercent": 0, "windowDurationMins": 300, "resetsAt": 1800003600},
				"secondary": {"usedPercent": 49, "windowDurationMins": 10080, "resetsAt": 1800500000}
			}
		}
	}`)

	snap, err := ParseRateLimits(raw, observed)
	if err != nil {
		t.Fatalf("ParseRateLimits failed: %v", err)
	}
	if snap.Primary == nil || snap.Primary.UsedPercent != 0 {
		t.Fatalf("primary = %+v, want real 0%%", snap.Primary)
	}
	if snap.Primary.WindowDurationMins == nil || *snap.Primary.WindowDurationMins != 300 {
		t.Fatalf("primary.WindowDurationMins = %v, want 300", snap.Primary.WindowDurationMins)
	}
	if snap.Secondary == nil || snap.Secondary.UsedPercent != 49 {
		t.Fatalf("secondary = %+v, want 49%%", snap.Secondary)
	}

	encoded, err := usage.Encode(snap)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}
	out := string(encoded)
	for _, forbidden := range []string{injectedSecret, "secret@example.com", "Buy more", "codex_spark"} {
		if strings.Contains(out, forbidden) {
			t.Fatalf("allowlisted output leaked %q: %s", forbidden, out)
		}
	}
}

func TestParseRateLimitsFallbackAndRejectsIncompatibleLimitID(t *testing.T) {
	observed := time.Unix(1800000000, 0).UTC()

	// Fallback to rateLimits when rateLimitsByLimitId is absent and limitId is empty.
	compat := json.RawMessage(`{
		"rateLimits": {
			"primary": {"usedPercent": 25, "windowDurationMins": 300, "resetsAt": null},
			"secondary": null
		}
	}`)
	snap, err := ParseRateLimits(compat, observed)
	if err != nil {
		t.Fatalf("expected fallback codex snapshot to parse, got %v", err)
	}
	if snap.Primary == nil || snap.Primary.UsedPercent != 25 || snap.Primary.ResetsAt != nil {
		t.Fatalf("unexpected primary: %+v", snap.Primary)
	}
	if snap.Secondary != nil {
		t.Fatalf("expected nil secondary, got %+v", snap.Secondary)
	}

	// Non-codex product quota must never be substituted.
	wrongProduct := json.RawMessage(`{
		"rateLimits": {
			"limitId": "other_product",
			"primary": {"usedPercent": 10, "windowDurationMins": 300, "resetsAt": 1800010000}
		},
		"rateLimitsByLimitId": {
			"other_product": {
				"limitId": "other_product",
				"primary": {"usedPercent": 10, "windowDurationMins": 300, "resetsAt": 1800010000}
			}
		}
	}`)
	if _, err := ParseRateLimits(wrongProduct, observed); err == nil {
		t.Fatal("expected error when only non-codex limitId is present")
	}

	// Invalid percentages must be rejected.
	badPct := json.RawMessage(`{
		"rateLimits": {
			"limitId": "codex",
			"primary": {"usedPercent": 120, "windowDurationMins": 300}
		}
	}`)
	if _, err := ParseRateLimits(badPct, observed); err == nil {
		t.Fatal("expected error for usedPercent > 100")
	}
}

func helperClient(t *testing.T, mode string) Client {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	return Client{
		Binary:        exe,
		Args:          []string{"-test.run=^TestHelperCodexAppServer$"},
		Env:           append(os.Environ(), "EMERALD_TEST_CODEX_MODE="+mode),
		ClientVersion: "test",
		Now:           func() time.Time { return time.Unix(1800000000, 0).UTC() },
	}
}

func TestClientReadUsageEndToEnd(t *testing.T) {
	t.Run("success with interleaved notifications", func(t *testing.T) {
		snap, err := helperClient(t, "ok").ReadUsage(context.Background())
		if err != nil {
			t.Fatalf("ReadUsage failed: %v", err)
		}
		if snap.Source != usage.SourceOK {
			t.Fatalf("source = %q, want ok", snap.Source)
		}
		if snap.Primary == nil || snap.Primary.UsedPercent != 37 {
			t.Fatalf("primary = %+v, want 37%%", snap.Primary)
		}
		if snap.Secondary == nil || snap.Secondary.UsedPercent != 12 {
			t.Fatalf("secondary = %+v, want 12%%", snap.Secondary)
		}
		encoded, err := usage.Encode(snap)
		if err != nil {
			t.Fatalf("Encode: %v", err)
		}
		if strings.Contains(string(encoded), "acct_LEAK_CHECK") {
			t.Fatalf("accountId leaked into encoded snapshot: %s", encoded)
		}
	})

	t.Run("signed out account", func(t *testing.T) {
		_, err := helperClient(t, "signed_out").ReadUsage(context.Background())
		if !errors.Is(err, ErrNotSignedIn) {
			t.Fatalf("err = %v, want ErrNotSignedIn", err)
		}
	})

	t.Run("rpc error", func(t *testing.T) {
		_, err := helperClient(t, "rpc_error").ReadUsage(context.Background())
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("err = %v, want ErrUnavailable", err)
		}
	})

	t.Run("timeout on hung server", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
		defer cancel()
		_, err := helperClient(t, "hang").ReadUsage(ctx)
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("err = %v, want ErrUnavailable on timeout", err)
		}
	})

	t.Run("missing binary", func(t *testing.T) {
		c := Client{Binary: "nonexistent-codex-binary-emerald-test"}
		_, err := c.ReadUsage(context.Background())
		if !errors.Is(err, ErrNotInstalled) {
			t.Fatalf("err = %v, want ErrNotInstalled", err)
		}
	})
}

// TestHelperCodexAppServer simulates `codex app-server` over stdio when
// EMERALD_TEST_CODEX_MODE is set.
func TestHelperCodexAppServer(t *testing.T) {
	mode := os.Getenv("EMERALD_TEST_CODEX_MODE")
	if mode == "" {
		return
	}

	if mode == "hang" {
		time.Sleep(10 * time.Second)
		os.Exit(0)
	}

	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		var req struct {
			ID     *int   `json:"id"`
			Method string `json:"method"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
			continue
		}
		switch req.Method {
		case "initialize":
			fmt.Fprintf(os.Stdout, `{"method":"status/notification","params":{"info":"starting"}}`+"\n")
			fmt.Fprintf(os.Stdout, `{"id":%d,"result":{"userAgent":"codex/0.177.3"}}`+"\n", *req.ID)
		case "initialized":
			// notification; no response
		case "account/read":
			if mode == "signed_out" {
				fmt.Fprintf(os.Stdout, `{"id":%d,"result":{"account":null,"requiresOpenaiAuth":true}}`+"\n", *req.ID)
				os.Exit(0)
			}
			fmt.Fprintf(os.Stdout, `{"id":%d,"result":{"account":{"type":"chatgpt"},"requiresOpenaiAuth":true}}`+"\n", *req.ID)
		case "account/rateLimits/read":
			if mode == "rpc_error" {
				fmt.Fprintf(os.Stdout, `{"id":%d,"error":{"code":-32000,"message":"internal error"}}`+"\n", *req.ID)
				os.Exit(0)
			}
			fmt.Fprintf(os.Stdout, `{"id":%d,"result":{"accountId":"acct_LEAK_CHECK","rateLimitsByLimitId":{"codex":{"limitId":"codex","primary":{"usedPercent":37,"windowDurationMins":300,"resetsAt":1800003600},"secondary":{"usedPercent":12,"windowDurationMins":10080,"resetsAt":1800500000}}}}}`+"\n", *req.ID)
			os.Exit(0)
		}
	}
	os.Exit(0)
}
