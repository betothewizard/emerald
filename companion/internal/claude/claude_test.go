package claude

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

func TestParseUsageResponsePrefersPreciseAndStripsSecrets(t *testing.T) {
	observed := time.Unix(1800000000, 0).UTC()
	raw := json.RawMessage(`{
		"stored_login_organization_uuid": "org_SECRET_999",
		"account": {"email": "secret@example.com"},
		"subscription_type": "max",
		"rate_limits_available": true,
		"rate_limits": {
			"five_hour": {
				"utilization": 0,
				"utilization_precise": 0,
				"resets_at": "2026-12-14T09:20:00.165624+00:00"
			},
			"seven_day": {
				"utilization": 60,
				"utilization_precise": 59.8,
				"resets_at": "2026-12-17T02:00:00.165650+00:00"
			},
			"spend": {"enabled": true, "limit": {"amount_minor": 10000}}
		}
	}`)

	snap, err := ParseUsageResponse(raw, observed)
	if err != nil {
		t.Fatalf("ParseUsageResponse failed: %v", err)
	}
	if snap.Primary == nil || snap.Primary.UsedPercent != 0 {
		t.Fatalf("primary = %+v, want real 0%%", snap.Primary)
	}
	if snap.Primary.WindowDurationMins == nil || *snap.Primary.WindowDurationMins != 300 {
		t.Fatalf("primary.WindowDurationMins = %v, want 300", snap.Primary.WindowDurationMins)
	}
	if snap.Secondary == nil || snap.Secondary.UsedPercent != 59.8 {
		t.Fatalf("secondary = %+v, want 59.8%%", snap.Secondary)
	}
	if snap.Secondary.WindowDurationMins == nil || *snap.Secondary.WindowDurationMins != 10080 {
		t.Fatalf("secondary.WindowDurationMins = %v, want 10080", snap.Secondary.WindowDurationMins)
	}

	encoded, err := usage.Encode(snap)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}
	out := string(encoded)
	for _, forbidden := range []string{"org_SECRET_999", "secret@example.com", "spend", "max"} {
		if strings.Contains(out, forbidden) {
			t.Fatalf("allowlisted output leaked %q: %s", forbidden, out)
		}
	}
}

func TestParseUsageResponseEdgeCases(t *testing.T) {
	observed := time.Unix(1800000000, 0).UTC()

	// Fallback to integer utilization when utilization_precise is omitted; missing seven_day stays nil.
	single := json.RawMessage(`{
		"rate_limits_available": true,
		"rate_limits": {
			"five_hour": {"utilization": 25, "resets_at": null},
			"seven_day": null
		}
	}`)
	snap, err := ParseUsageResponse(single, observed)
	if err != nil {
		t.Fatalf("expected single-window payload to parse, got %v", err)
	}
	if snap.Primary == nil || snap.Primary.UsedPercent != 25 || snap.Primary.ResetsAt != nil {
		t.Fatalf("unexpected primary: %+v", snap.Primary)
	}
	if snap.Secondary != nil {
		t.Fatalf("expected nil secondary, got %+v", snap.Secondary)
	}

	// API key / non-subscription account sets rate_limits_available: false.
	apiKey := json.RawMessage(`{"rate_limits_available": false, "rate_limits": null}`)
	if _, err := ParseUsageResponse(apiKey, observed); !errors.Is(err, ErrUnsupportedAccount) {
		t.Fatalf("err = %v, want ErrUnsupportedAccount", err)
	}

	// Out-of-range percentage must be rejected.
	badPct := json.RawMessage(`{
		"rate_limits_available": true,
		"rate_limits": {"five_hour": {"utilization": 105}}
	}`)
	if _, err := ParseUsageResponse(badPct, observed); err == nil {
		t.Fatal("expected error for utilization > 100")
	}
}

func helperClient(t *testing.T, mode string) Client {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	return Client{
		Binary: exe,
		Args:   []string{"-test.run=^TestHelperClaudeCLI$"},
		Env:    append(os.Environ(), "EMERALD_TEST_CLAUDE_MODE="+mode),
		Now:    func() time.Time { return time.Unix(1800000000, 0).UTC() },
	}
}

func TestClientReadUsageEndToEnd(t *testing.T) {
	t.Run("success with interleaved system events", func(t *testing.T) {
		snap, err := helperClient(t, "ok").ReadUsage(context.Background())
		if err != nil {
			t.Fatalf("ReadUsage failed: %v", err)
		}
		if snap.Primary == nil || snap.Primary.UsedPercent != 12.5 {
			t.Fatalf("primary = %+v, want 12.5%%", snap.Primary)
		}
		if snap.Secondary == nil || snap.Secondary.UsedPercent != 60 {
			t.Fatalf("secondary = %+v, want 60%%", snap.Secondary)
		}
		encoded, err := usage.Encode(snap)
		if err != nil {
			t.Fatalf("Encode: %v", err)
		}
		if strings.Contains(string(encoded), "org_LEAK_CHECK") {
			t.Fatalf("org UUID leaked into encoded snapshot: %s", encoded)
		}
	})

	t.Run("signed out account", func(t *testing.T) {
		_, err := helperClient(t, "signed_out").ReadUsage(context.Background())
		if !errors.Is(err, ErrNotSignedIn) {
			t.Fatalf("err = %v, want ErrNotSignedIn", err)
		}
	})

	t.Run("api key unsupported account", func(t *testing.T) {
		_, err := helperClient(t, "api_key").ReadUsage(context.Background())
		if !errors.Is(err, ErrUnsupportedAccount) {
			t.Fatalf("err = %v, want ErrUnsupportedAccount", err)
		}
	})

	t.Run("control error", func(t *testing.T) {
		_, err := helperClient(t, "error").ReadUsage(context.Background())
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("err = %v, want ErrUnavailable", err)
		}
	})

	t.Run("timeout on hang", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
		defer cancel()
		_, err := helperClient(t, "hang").ReadUsage(ctx)
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("err = %v, want ErrUnavailable on timeout", err)
		}
	})

	t.Run("missing binary", func(t *testing.T) {
		c := Client{Binary: "nonexistent-claude-binary-emerald-test"}
		_, err := c.ReadUsage(context.Background())
		if !errors.Is(err, ErrNotInstalled) {
			t.Fatalf("err = %v, want ErrNotInstalled", err)
		}
	})
}

func TestHelperClaudeCLI(t *testing.T) {
	mode := os.Getenv("EMERALD_TEST_CLAUDE_MODE")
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
			RequestID string `json:"request_id"`
			Request   struct {
				Subtype string `json:"subtype"`
			} `json:"request"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
			continue
		}
		switch req.Request.Subtype {
		case "initialize":
			fmt.Fprintln(os.Stdout, `{"type":"system","subtype":"init","info":"ignored"}`)
			if mode == "signed_out" {
				fmt.Fprintf(os.Stdout, `{"type":"control_response","response":{"subtype":"success","request_id":%q,"response":{"account":null}}}`+"\n", req.RequestID)
				os.Exit(0)
			}
			fmt.Fprintf(os.Stdout, `{"type":"control_response","response":{"subtype":"success","request_id":%q,"response":{"account":{"email":"hidden@example.com"},"stored_login_organization_uuid":"org_LEAK_CHECK"}}}`+"\n", req.RequestID)
		case "get_usage":
			switch mode {
			case "api_key":
				fmt.Fprintf(os.Stdout, `{"type":"control_response","response":{"subtype":"success","request_id":%q,"response":{"rate_limits_available":false,"rate_limits":null}}}`+"\n", req.RequestID)
			case "error":
				fmt.Fprintf(os.Stdout, `{"type":"control_response","response":{"subtype":"error","request_id":%q,"error":"temporary backend failure"}}`+"\n", req.RequestID)
			default:
				fmt.Fprintf(os.Stdout, `{"type":"control_response","response":{"subtype":"success","request_id":%q,"response":{"stored_login_organization_uuid":"org_LEAK_CHECK","rate_limits_available":true,"rate_limits":{"five_hour":{"utilization":13,"utilization_precise":12.5,"resets_at":"2026-12-14T09:20:00Z"},"seven_day":{"utilization":60,"resets_at":"2026-12-17T02:00:00Z"}}}}}`+"\n", req.RequestID)
			}
			os.Exit(0)
		}
	}
	os.Exit(0)
}
