package antigravity

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/betothewizard/emerald/companion/internal/usage"
)

const (
	sessionMins = 5 * 60
	weeklyMins  = 7 * 24 * 60
)

type rawBucket struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Window            string   `json:"window"`
	RemainingFraction *float64 `json:"remaining_fraction"`
	ResetTime         string   `json:"reset_time"`
}

type rawGroup struct {
	Name    string      `json:"name"`
	Buckets []rawBucket `json:"buckets"`
}

type rawUsageOutput struct {
	Status  string `json:"status"`
	Command *struct {
		Name string `json:"name"`
		Data *struct {
			Groups []rawGroup `json:"groups"`
		} `json:"data"`
	} `json:"command"`
}

// ParseUsageOutput builds an allowlisted v1 usage snapshot from the JSON
// output of `agy usage --json`.
//
// Gemini Models 5h/weekly buckets map to primary/secondary; separate pools
// such as Claude & GPT models are preserved in Snapshot.Extra. Raw text,
// conversation IDs, and any account fields are never copied.
func ParseUsageOutput(raw []byte, observedAt time.Time) (usage.Snapshot, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return usage.Snapshot{}, errors.New("empty agy usage output")
	}

	var out rawUsageOutput
	if err := json.Unmarshal([]byte(trimmed), &out); err != nil {
		return usage.Snapshot{}, fmt.Errorf("decode agy usage output: %w", err)
	}
	if out.Status != "SUCCESS" {
		return usage.Snapshot{}, fmt.Errorf("unexpected agy usage status %q", out.Status)
	}
	if out.Command == nil || out.Command.Name != "usage" || out.Command.Data == nil {
		return usage.Snapshot{}, errors.New("missing usage command data in agy output")
	}

	var primary *usage.Window
	var secondary *usage.Window
	var extra []usage.NamedWindow

	for _, group := range out.Command.Data.Groups {
		groupName := strings.TrimSpace(group.Name)
		for _, bucket := range group.Buckets {
			if bucket.RemainingFraction == nil {
				continue
			}
			usedPct, err := remainingToUsedPercent(*bucket.RemainingFraction)
			if err != nil {
				return usage.Snapshot{}, fmt.Errorf("bucket %q: %w", bucket.ID, err)
			}

			duration := durationForWindow(bucket.Window)
			resetsAt := parseResetTime(bucket.ResetTime)
			isGemini := isGeminiBucket(groupName, bucket.ID)

			if isGemini && bucket.Window == "5h" && primary == nil {
				primary = &usage.Window{
					UsedPercent:        usedPct,
					WindowDurationMins: duration,
					ResetsAt:           resetsAt,
				}
				continue
			}
			if isGemini && bucket.Window == "weekly" && secondary == nil {
				secondary = &usage.Window{
					UsedPercent:        usedPct,
					WindowDurationMins: duration,
					ResetsAt:           resetsAt,
				}
				continue
			}

			id := strings.TrimSpace(bucket.ID)
			if id == "" {
				continue
			}
			extra = append(extra, usage.NamedWindow{
				ID:                 id,
				Label:              normalizeGroupLabel(groupName, id),
				UsedPercent:        usedPct,
				WindowDurationMins: duration,
				ResetsAt:           resetsAt,
			})
		}
	}

	if primary == nil && secondary == nil && len(extra) == 0 {
		return usage.Snapshot{}, errors.New("no usage buckets in agy output")
	}

	sort.SliceStable(extra, func(i, j int) bool {
		return windowOrder(extra[i].WindowDurationMins) < windowOrder(extra[j].WindowDurationMins)
	})

	ts := observedAt.Unix()
	snap := usage.Snapshot{
		Version:    usage.SchemaVersion,
		ObservedAt: &ts,
		Source:     usage.SourceOK,
		Primary:    primary,
		Secondary:  secondary,
		Extra:      extra,
	}
	if err := snap.Validate(); err != nil {
		return usage.Snapshot{}, err
	}
	return snap, nil
}

func remainingToUsedPercent(fraction float64) (float64, error) {
	if math.IsNaN(fraction) || math.IsInf(fraction, 0) || fraction < 0 || fraction > 1 {
		return 0, fmt.Errorf("remaining_fraction out of range: %v", fraction)
	}
	used := math.Round((1-fraction)*1000) / 10
	if used == 0 {
		used = 0 // normalize -0.0
	}
	return used, nil
}

func durationForWindow(window string) *int {
	switch strings.ToLower(strings.TrimSpace(window)) {
	case "5h":
		d := sessionMins
		return &d
	case "weekly":
		d := weeklyMins
		return &d
	default:
		return nil
	}
}

func parseResetTime(raw string) *int64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return nil
	}
	unix := t.Unix()
	// An untouched bucket can report the Unix epoch (1970-01-01T00:00:00Z).
	if unix <= 0 {
		return nil
	}
	return &unix
}

func isGeminiBucket(groupName, bucketID string) bool {
	if strings.HasPrefix(strings.ToLower(groupName), "gemini") {
		return true
	}
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(bucketID)), "gemini-")
}

func normalizeGroupLabel(groupName, bucketID string) string {
	lower := strings.ToLower(groupName)
	switch {
	case strings.HasPrefix(lower, "gemini"):
		return "Gemini"
	case strings.HasPrefix(lower, "claude and gpt"):
		return "Claude/GPT"
	case groupName != "":
		trimmed := strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(groupName, " Models"), " models"))
		if trimmed != "" {
			return trimmed
		}
	}
	lowerID := strings.ToLower(bucketID)
	switch {
	case strings.HasPrefix(lowerID, "gemini-"):
		return "Gemini"
	case strings.HasPrefix(lowerID, "3p-"):
		return "Claude/GPT"
	default:
		return "Antigravity"
	}
}

func windowOrder(mins *int) int {
	if mins == nil {
		return 2
	}
	if *mins <= sessionMins {
		return 0
	}
	return 1
}
