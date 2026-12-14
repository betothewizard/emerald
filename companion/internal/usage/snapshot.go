package usage

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

const (
	SchemaVersion     = 1
	SourceOK          = "ok"
	SourceUnavailable = "unavailable"
)

// Window holds one normalized quota window from the allowlisted schema.
type Window struct {
	UsedPercent        float64 `json:"usedPercent"`
	WindowDurationMins *int    `json:"windowDurationMins"`
	ResetsAt           *int64  `json:"resetsAt"`
}

// NamedWindow holds an additional labeled quota window for providers that meter
// multiple independent pools (e.g. Antigravity's separate Claude & GPT pool).
type NamedWindow struct {
	ID                 string  `json:"id"`
	Label              string  `json:"label"`
	UsedPercent        float64 `json:"usedPercent"`
	WindowDurationMins *int    `json:"windowDurationMins"`
	ResetsAt           *int64  `json:"resetsAt"`
}

// Snapshot is the allowlisted v1 usage payload shared between companion and displays.
type Snapshot struct {
	Version    int           `json:"version"`
	ObservedAt *int64        `json:"observedAt"`
	Source     string        `json:"source"`
	Primary    *Window       `json:"primary"`
	Secondary  *Window       `json:"secondary"`
	Extra      []NamedWindow `json:"extra,omitempty"`
}

// Bundle wraps allowlisted provider snapshots for the companion HTTP API.
type Bundle struct {
	Version   int                 `json:"version"`
	Providers map[string]Snapshot `json:"providers"`
}

// Unavailable returns a v1 unavailable snapshot with no prior reading.
func Unavailable() Snapshot {
	return Snapshot{
		Version: SchemaVersion,
		Source:  SourceUnavailable,
	}
}

// Validate checks schema version, source status, and window invariants.
func (s Snapshot) Validate() error {
	if s.Version != SchemaVersion {
		return fmt.Errorf("unsupported usage snapshot version: %d", s.Version)
	}
	switch s.Source {
	case SourceOK:
		if s.ObservedAt == nil || *s.ObservedAt <= 0 {
			return errors.New("ok snapshot requires a positive observedAt timestamp")
		}
	case SourceUnavailable:
		if s.ObservedAt != nil && *s.ObservedAt <= 0 {
			return errors.New("observedAt must be positive when present")
		}
	default:
		return fmt.Errorf("unsupported usage snapshot source: %q", s.Source)
	}
	if err := validateWindow("primary", s.Primary); err != nil {
		return err
	}
	if err := validateWindow("secondary", s.Secondary); err != nil {
		return err
	}
	for i, extra := range s.Extra {
		if strings.TrimSpace(extra.ID) == "" {
			return fmt.Errorf("extra[%d] missing id", i)
		}
		if strings.TrimSpace(extra.Label) == "" {
			return fmt.Errorf("extra[%d] missing label", i)
		}
		w := &Window{
			UsedPercent:        extra.UsedPercent,
			WindowDurationMins: extra.WindowDurationMins,
			ResetsAt:           extra.ResetsAt,
		}
		if err := validateWindow(fmt.Sprintf("extra[%s]", extra.ID), w); err != nil {
			return err
		}
	}
	return nil
}

func validateWindow(name string, w *Window) error {
	if w == nil {
		return nil
	}
	if math.IsNaN(w.UsedPercent) || math.IsInf(w.UsedPercent, 0) || w.UsedPercent < 0 || w.UsedPercent > 100 {
		return fmt.Errorf("%s usedPercent out of range: %v", name, w.UsedPercent)
	}
	if w.WindowDurationMins != nil && *w.WindowDurationMins <= 0 {
		return fmt.Errorf("%s windowDurationMins must be positive: %d", name, *w.WindowDurationMins)
	}
	if w.ResetsAt != nil && *w.ResetsAt <= 0 {
		return fmt.Errorf("%s resetsAt must be positive: %d", name, *w.ResetsAt)
	}
	return nil
}

// Encode validates and marshals s into canonical JSON containing only allowlisted fields.
func Encode(s Snapshot) ([]byte, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	return json.Marshal(s)
}

// EncodeBundle validates every snapshot in b and marshals it to canonical JSON.
func EncodeBundle(b Bundle) ([]byte, error) {
	if b.Version != SchemaVersion {
		return nil, fmt.Errorf("unsupported usage bundle version: %d", b.Version)
	}
	for name, snap := range b.Providers {
		if err := snap.Validate(); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	return json.Marshal(b)
}

// Decode parses and validates a v1 snapshot.
func Decode(data []byte) (Snapshot, error) {
	var s Snapshot
	if err := json.Unmarshal(data, &s); err != nil {
		return Snapshot{}, err
	}
	if err := s.Validate(); err != nil {
		return Snapshot{}, err
	}
	return s, nil
}

// FormatDuration formats a positive duration in minutes without inferring unknown windows.
func FormatDuration(mins *int) string {
	if mins == nil || *mins <= 0 {
		return ""
	}
	m := *mins
	if m%(24*60) == 0 {
		return fmt.Sprintf("%dd", m/(24*60))
	}
	if m%60 == 0 {
		return fmt.Sprintf("%dh", m/60)
	}
	return fmt.Sprintf("%dm", m)
}

// FormatText renders a human-readable summary in the provided timezone.
func FormatText(provider string, s Snapshot, now time.Time, loc *time.Location) string {
	if loc == nil {
		loc = time.Local
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s (%s)\n", provider, s.Source)
	formatWindowLine(&b, "primary", s.Primary, s.ObservedAt, now, loc)
	formatWindowLine(&b, "secondary", s.Secondary, s.ObservedAt, now, loc)
	for _, extra := range s.Extra {
		w := &Window{
			UsedPercent:        extra.UsedPercent,
			WindowDurationMins: extra.WindowDurationMins,
			ResetsAt:           extra.ResetsAt,
		}
		formatWindowLine(&b, extra.Label, w, s.ObservedAt, now, loc)
	}
	if s.ObservedAt != nil && *s.ObservedAt > 0 {
		fmt.Fprintf(&b, "  %-20s %s\n", "updated:", time.Unix(*s.ObservedAt, 0).In(loc).Format("2006-01-02 15:04:05 MST"))
	}
	return b.String()
}

func formatWindowLine(b *strings.Builder, fallbackLabel string, w *Window, observedAt *int64, now time.Time, loc *time.Location) {
	label := fallbackLabel
	if w != nil {
		if dur := FormatDuration(w.WindowDurationMins); dur != "" {
			label = fmt.Sprintf("%s (%s)", fallbackLabel, dur)
		}
	}
	if w == nil {
		fmt.Fprintf(b, "  %-20s -\n", label+":")
		return
	}
	if w.ResetsAt != nil && *w.ResetsAt <= now.Unix() && (observedAt == nil || *observedAt < *w.ResetsAt) {
		fmt.Fprintf(b, "  %-20s awaiting data\n", label+":")
		return
	}
	pct := formatPercent(w.UsedPercent)
	if w.ResetsAt != nil {
		resetText := time.Unix(*w.ResetsAt, 0).In(loc).Format("2006-01-02 15:04 MST")
		fmt.Fprintf(b, "  %-20s %s used (resets %s)\n", label+":", pct, resetText)
		return
	}
	fmt.Fprintf(b, "  %-20s %s used\n", label+":", pct)
}

func formatPercent(v float64) string {
	rounded := math.Round(v*10) / 10
	if rounded == math.Trunc(rounded) {
		return fmt.Sprintf("%.0f%%", rounded)
	}
	return fmt.Sprintf("%.1f%%", rounded)
}
