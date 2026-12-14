package codex

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/betothewizard/emerald/companion/internal/usage"
)

type rawWindow struct {
	UsedPercent        *float64 `json:"usedPercent"`
	WindowDurationMins *int     `json:"windowDurationMins"`
	ResetsAt           *int64   `json:"resetsAt"`
}

type rawRateLimitSnapshot struct {
	LimitID   *string    `json:"limitId"`
	Primary   *rawWindow `json:"primary"`
	Secondary *rawWindow `json:"secondary"`
}

type rawRateLimitsResponse struct {
	RateLimits          *rawRateLimitSnapshot            `json:"rateLimits"`
	RateLimitsByLimitID map[string]*rawRateLimitSnapshot `json:"rateLimitsByLimitId"`
}

// ParseRateLimits builds an allowlisted v1 usage snapshot from the JSON-RPC
// result of `account/rateLimits/read`.
//
// It prefers the `codex` entry in `rateLimitsByLimitId` and falls back to
// `rateLimits` only when compatible with Codex (empty or "codex" limitId).
// Extra fields such as accountId, email, upsell text or credentials are never
// copied into the returned snapshot.
func ParseRateLimits(raw json.RawMessage, observedAt time.Time) (usage.Snapshot, error) {
	if len(raw) == 0 {
		return usage.Snapshot{}, errors.New("empty rate limits payload")
	}

	var resp rawRateLimitsResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return usage.Snapshot{}, fmt.Errorf("decode rate limits payload: %w", err)
	}

	selected, err := selectCodexSnapshot(resp)
	if err != nil {
		return usage.Snapshot{}, err
	}

	primary, err := convertWindow("primary", selected.Primary)
	if err != nil {
		return usage.Snapshot{}, err
	}
	secondary, err := convertWindow("secondary", selected.Secondary)
	if err != nil {
		return usage.Snapshot{}, err
	}

	ts := observedAt.Unix()
	snap := usage.Snapshot{
		Version:    usage.SchemaVersion,
		ObservedAt: &ts,
		Source:     usage.SourceOK,
		Primary:    primary,
		Secondary:  secondary,
	}
	if err := snap.Validate(); err != nil {
		return usage.Snapshot{}, err
	}
	return snap, nil
}

func selectCodexSnapshot(resp rawRateLimitsResponse) (*rawRateLimitSnapshot, error) {
	if resp.RateLimitsByLimitID != nil {
		if entry, ok := resp.RateLimitsByLimitID["codex"]; ok && entry != nil {
			if isCodexLimitID(entry.LimitID) {
				return entry, nil
			}
			return nil, fmt.Errorf("codex entry carries incompatible limitId %q", *entry.LimitID)
		}
	}

	if resp.RateLimits != nil {
		if isCodexLimitID(resp.RateLimits.LimitID) {
			return resp.RateLimits, nil
		}
		return nil, fmt.Errorf("ignoring non-codex rate limit snapshot %q", *resp.RateLimits.LimitID)
	}

	return nil, errors.New("no compatible codex rate limits in response")
}

func isCodexLimitID(id *string) bool {
	return id == nil || *id == "" || *id == "codex"
}

func convertWindow(name string, raw *rawWindow) (*usage.Window, error) {
	if raw == nil {
		return nil, nil
	}
	if raw.UsedPercent == nil {
		return nil, fmt.Errorf("%s window missing usedPercent", name)
	}
	pct := *raw.UsedPercent
	if math.IsNaN(pct) || math.IsInf(pct, 0) || pct < 0 || pct > 100 {
		return nil, fmt.Errorf("%s window has invalid usedPercent: %v", name, pct)
	}

	var duration *int
	if raw.WindowDurationMins != nil && *raw.WindowDurationMins > 0 {
		d := *raw.WindowDurationMins
		duration = &d
	}

	var resetsAt *int64
	if raw.ResetsAt != nil && *raw.ResetsAt > 0 {
		r := *raw.ResetsAt
		resetsAt = &r
	}

	return &usage.Window{
		UsedPercent:        pct,
		WindowDurationMins: duration,
		ResetsAt:           resetsAt,
	}, nil
}
