package antigravity

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/betothewizard/emerald/companion/internal/usage"
)

const sampleAgyOutput = `{
  "conversation_id": "conv_SECRET_123",
  "accountEmail": "secret@example.com",
  "status": "SUCCESS",
  "response": "Gemini Models\tWeekly Limit Remaining\t70%\t2026-12-20T02:59:25Z",
  "command": {
    "name": "usage",
    "data": {
      "description": "shared quota",
      "groups": [
        {
          "name": "Gemini Models",
          "buckets": [
            {
              "id": "gemini-weekly",
              "name": "Weekly Limit Remaining",
              "window": "weekly",
              "remaining_fraction": 0.6983977556228638,
              "reset_time": "2026-12-20T02:59:25Z"
            },
            {
              "id": "gemini-5h",
              "name": "Five Hour Limit Remaining",
              "window": "5h",
              "remaining_fraction": 0.9899333119392395,
              "reset_time": "2026-12-14T08:53:35Z"
            }
          ]
        },
        {
          "name": "Claude and GPT models",
          "buckets": [
            {
              "id": "3p-weekly",
              "name": "Weekly Limit Remaining",
              "window": "weekly",
              "remaining_fraction": 0.18569259345531464,
              "reset_time": "2026-12-17T17:09:33Z"
            },
            {
              "id": "3p-5h",
              "name": "Five Hour Limit Remaining",
              "window": "5h",
              "remaining_fraction": 1,
              "reset_time": "1970-01-01T00:00:00Z"
            }
          ]
        }
      ]
    }
  }
}`

func TestParseUsageOutputMapsPoolsAndStripsSecrets(t *testing.T) {
	observed := time.Unix(1800000000, 0).UTC()
	snap, err := ParseUsageOutput([]byte(sampleAgyOutput), observed)
	if err != nil {
		t.Fatalf("ParseUsageOutput failed: %v", err)
	}

	if snap.Primary == nil || snap.Primary.UsedPercent != 1 {
		t.Fatalf("primary = %+v, want 1%% used", snap.Primary)
	}
	if snap.Primary.WindowDurationMins == nil || *snap.Primary.WindowDurationMins != 300 {
		t.Fatalf("primary.WindowDurationMins = %v, want 300", snap.Primary.WindowDurationMins)
	}
	if snap.Secondary == nil || snap.Secondary.UsedPercent != 30.2 {
		t.Fatalf("secondary = %+v, want 30.2%% used", snap.Secondary)
	}
	if snap.Secondary.WindowDurationMins == nil || *snap.Secondary.WindowDurationMins != 10080 {
		t.Fatalf("secondary.WindowDurationMins = %v, want 10080", snap.Secondary.WindowDurationMins)
	}

	// Extra pool should be sorted 5h before weekly, with untouched epoch reset hidden and 0% preserved.
	if len(snap.Extra) != 2 {
		t.Fatalf("len(extra) = %d, want 2", len(snap.Extra))
	}
	if snap.Extra[0].ID != "3p-5h" || snap.Extra[0].UsedPercent != 0 || snap.Extra[0].ResetsAt != nil {
		t.Fatalf("extra[0] = %+v, want 3p-5h 0%% nil resetsAt", snap.Extra[0])
	}
	if snap.Extra[1].ID != "3p-weekly" || snap.Extra[1].UsedPercent != 81.4 || snap.Extra[1].ResetsAt == nil {
		t.Fatalf("extra[1] = %+v, want 3p-weekly 81.4%% with resetsAt", snap.Extra[1])
	}

	encoded, err := usage.Encode(snap)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}
	out := string(encoded)
	for _, forbidden := range []string{"conv_SECRET_123", "secret@example.com", "shared quota"} {
		if strings.Contains(out, forbidden) {
			t.Fatalf("allowlisted output leaked %q: %s", forbidden, out)
		}
	}
}

func TestParseUsageOutputRejectsInvalidInputs(t *testing.T) {
	observed := time.Unix(1800000000, 0).UTC()
	cases := []struct {
		name string
		raw  string
	}{
		{name: "empty", raw: ""},
		{name: "bad json", raw: "{not json"},
		{name: "failed status", raw: `{"status":"ERROR","command":{"name":"usage","data":{"groups":[]}}}`},
		{name: "wrong command", raw: `{"status":"SUCCESS","command":{"name":"other","data":{"groups":[]}}}`},
		{name: "empty groups", raw: `{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[]}}}`},
		{
			name: "fraction over 1",
			raw:  `{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"name":"Gemini Models","buckets":[{"id":"gemini-5h","window":"5h","remaining_fraction":1.2}]}]}}}`,
		},
		{
			name: "negative fraction",
			raw:  `{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"name":"Gemini Models","buckets":[{"id":"gemini-5h","window":"5h","remaining_fraction":-0.1}]}]}}}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseUsageOutput([]byte(tc.raw), observed); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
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
		Args:   []string{"-test.run=^TestHelperAgyCLI$"},
		Env:    append(os.Environ(), "EMERALD_TEST_AGY_MODE="+mode),
		Now:    func() time.Time { return time.Unix(1800000000, 0).UTC() },
	}
}

func TestClientReadUsageEndToEnd(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		snap, err := helperClient(t, "ok").ReadUsage(context.Background())
		if err != nil {
			t.Fatalf("ReadUsage failed: %v", err)
		}
		if snap.Primary == nil || snap.Primary.UsedPercent != 1 {
			t.Fatalf("primary = %+v, want 1%%", snap.Primary)
		}
		if snap.Secondary == nil || snap.Secondary.UsedPercent != 30.2 {
			t.Fatalf("secondary = %+v, want 30.2%%", snap.Secondary)
		}
	})

	t.Run("signed out", func(t *testing.T) {
		_, err := helperClient(t, "signed_out").ReadUsage(context.Background())
		if !errors.Is(err, ErrNotSignedIn) {
			t.Fatalf("err = %v, want ErrNotSignedIn", err)
		}
	})

	t.Run("unsupported version", func(t *testing.T) {
		_, err := helperClient(t, "old_version").ReadUsage(context.Background())
		if !errors.Is(err, ErrUnsupportedVersion) {
			t.Fatalf("err = %v, want ErrUnsupportedVersion", err)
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
		c := Client{Binary: "nonexistent-agy-binary-emerald-test"}
		_, err := c.ReadUsage(context.Background())
		if !errors.Is(err, ErrNotInstalled) {
			t.Fatalf("err = %v, want ErrNotInstalled", err)
		}
	})
}

func TestHelperAgyCLI(t *testing.T) {
	mode := os.Getenv("EMERALD_TEST_AGY_MODE")
	if mode == "" {
		return
	}
	switch mode {
	case "ok":
		fmt.Fprintln(os.Stdout, sampleAgyOutput)
		os.Exit(0)
	case "signed_out":
		fmt.Fprintln(os.Stderr, "Please sign in with `agy login`.")
		os.Exit(1)
	case "old_version":
		fmt.Fprintln(os.Stderr, `error: unexpected argument "usage" found`)
		os.Exit(2)
	case "hang":
		time.Sleep(10 * time.Second)
		os.Exit(0)
	}
	os.Exit(1)
}
