package usage

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"
)

func intPtr(v int) *int       { return &v }
func int64Ptr(v int64) *int64 { return &v }

func TestEncodePreservesZeroAndNulls(t *testing.T) {
	s := Snapshot{
		Version:    SchemaVersion,
		ObservedAt: int64Ptr(1800000000),
		Source:     SourceOK,
		Primary: &Window{
			UsedPercent:        0,
			WindowDurationMins: intPtr(300),
			ResetsAt:           nil,
		},
		Secondary: nil,
	}

	raw, err := Encode(s)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}

	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal encoded JSON: %v", err)
	}

	if got := decoded["version"]; got != float64(1) {
		t.Fatalf("version = %v, want 1", got)
	}
	if got := decoded["observedAt"]; got != float64(1800000000) {
		t.Fatalf("observedAt = %v, want 1800000000", got)
	}
	if got := decoded["source"]; got != "ok" {
		t.Fatalf("source = %v, want ok", got)
	}
	if val, ok := decoded["secondary"]; !ok || val != nil {
		t.Fatalf("secondary = (%v, %v), want explicit null", val, ok)
	}
	primary, ok := decoded["primary"].(map[string]any)
	if !ok {
		t.Fatalf("primary missing or wrong type: %T", decoded["primary"])
	}
	if got, exists := primary["usedPercent"]; !exists || got != float64(0) {
		t.Fatalf("primary.usedPercent = (%v, %v), want 0", got, exists)
	}
	if got, exists := primary["resetsAt"]; !exists || got != nil {
		t.Fatalf("primary.resetsAt = (%v, %v), want explicit null", got, exists)
	}
}

func TestValidateRejectsInvalidSnapshots(t *testing.T) {
	tests := []struct {
		name string
		snap Snapshot
	}{
		{
			name: "unsupported version",
			snap: Snapshot{Version: 2, ObservedAt: int64Ptr(1800000000), Source: SourceOK},
		},
		{
			name: "invalid source",
			snap: Snapshot{Version: 1, ObservedAt: int64Ptr(1800000000), Source: "unknown"},
		},
		{
			name: "ok missing observedAt",
			snap: Snapshot{Version: 1, Source: SourceOK},
		},
		{
			name: "negative percent",
			snap: Snapshot{
				Version:    1,
				ObservedAt: int64Ptr(1800000000),
				Source:     SourceOK,
				Primary:    &Window{UsedPercent: -1},
			},
		},
		{
			name: "over 100 percent",
			snap: Snapshot{
				Version:    1,
				ObservedAt: int64Ptr(1800000000),
				Source:     SourceOK,
				Secondary:  &Window{UsedPercent: 100.5},
			},
		},
		{
			name: "NaN percent",
			snap: Snapshot{
				Version:    1,
				ObservedAt: int64Ptr(1800000000),
				Source:     SourceOK,
				Primary:    &Window{UsedPercent: math.NaN()},
			},
		},
		{
			name: "zero duration",
			snap: Snapshot{
				Version:    1,
				ObservedAt: int64Ptr(1800000000),
				Source:     SourceOK,
				Primary:    &Window{UsedPercent: 10, WindowDurationMins: intPtr(0)},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.snap.Validate(); err == nil {
				t.Fatalf("expected validation error for %s", tc.name)
			}
		})
	}
}

func TestFormatTextHandlesZeroMissingAndPassedReset(t *testing.T) {
	utc := time.UTC
	now := time.Unix(1800005000, 0).UTC()

	s := Snapshot{
		Version:    SchemaVersion,
		ObservedAt: int64Ptr(1800000000),
		Source:     SourceOK,
		Primary: &Window{
			UsedPercent:        40,
			WindowDurationMins: intPtr(300),
			ResetsAt:           int64Ptr(1800004000), // passed after observedAt
		},
		Secondary: &Window{
			UsedPercent: 0,
			// unknown duration and reset: must not infer 7d or print reset
		},
	}

	out := FormatText("codex", s, now, utc)
	if !strings.Contains(out, "primary (5h):") || !strings.Contains(out, "awaiting data") {
		t.Fatalf("expected primary passed reset to render awaiting data, got:\n%s", out)
	}
	if strings.Contains(out, "40%") {
		t.Fatalf("expected passed reset percentage to be hidden, got:\n%s", out)
	}
	if !strings.Contains(out, "secondary:") || !strings.Contains(out, "0% used") {
		t.Fatalf("expected secondary 0%% without inferred duration, got:\n%s", out)
	}
	if strings.Contains(out, "7d") || strings.Contains(out, "resets") {
		t.Fatalf("unexpected inferred duration or reset in output:\n%s", out)
	}

	missing := Snapshot{
		Version:    SchemaVersion,
		ObservedAt: int64Ptr(1800000000),
		Source:     SourceOK,
		Primary:    &Window{UsedPercent: 12, WindowDurationMins: intPtr(300), ResetsAt: int64Ptr(1800010000)},
		Secondary:  nil,
	}
	outMissing := FormatText("codex", missing, now, utc)
	if !strings.Contains(outMissing, "secondary:") || !strings.Contains(outMissing, "-") {
		t.Fatalf("expected missing secondary to render as dash, got:\n%s", outMissing)
	}
}
