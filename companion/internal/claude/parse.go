package claude

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/betothewizard/emerald/companion/internal/usage"
)

const (
	sessionMins = 5 * 60
	weeklyMins  = 7 * 24 * 60
)

type rawRateLimitWindow struct {
	Utilization        *float64 `json:"utilization"`
	UtilizationPrecise *float64 `json:"utilization_precise"`
	ResetsAt           *string  `json:"resets_at"`
}

type rawRateLimits struct {
	FiveHour *rawRateLimitWindow `json:"five_hour"`
	SevenDay *rawRateLimitWindow `json:"seven_day"`
}

type rawUsageResponse struct {
	RateLimitsAvailable bool           `json:"rate_limits_available"`
	RateLimits          *rawRateLimits `json:"rate_limits"`
}

// ParseUsageResponse builds an allowlisted v1 usage snapshot from the Claude CLI
// `get_usage` control response payload.
//
// Only `five_hour` and `seven_day` utilization and reset times are extracted;
// account, organization, spend, and breakdown fields are ignored.
func ParseUsageResponse(raw json.RawMessage, observedAt time.Time) (usage.Snapshot, error) {
	if len(raw) == 0 {
		return usage.Snapshot{}, errors.New("empty claude usage payload")
	}

	var resp rawUsageResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return usage.Snapshot{}, fmt.Errorf("decode claude usage payload: %w", err)
	}
	if !resp.RateLimitsAvailable {
		return usage.Snapshot{}, ErrUnsupportedAccount
	}
	if resp.RateLimits == nil {
		return usage.Snapshot{}, errors.New("missing rate_limits in claude response")
	}

	primary, err := convertWindow("five_hour", resp.RateLimits.FiveHour, sessionMins)
	if err != nil {
		return usage.Snapshot{}, err
	}
	secondary, err := convertWindow("seven_day", resp.RateLimits.SevenDay, weeklyMins)
	if err != nil {
		return usage.Snapshot{}, err
	}
	if primary == nil && secondary == nil {
		return usage.Snapshot{}, errors.New("no rate limit windows in claude response")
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

func convertWindow(name string, raw *rawRateLimitWindow, durationMins int) (*usage.Window, error) {
	if raw == nil {
		return nil, nil
	}

	pctPtr := raw.UtilizationPrecise
	if pctPtr == nil {
		pctPtr = raw.Utilization
	}
	if pctPtr == nil {
		return nil, fmt.Errorf("%s window missing utilization", name)
	}
	pct := *pctPtr
	if math.IsNaN(pct) || math.IsInf(pct, 0) || pct < 0 || pct > 100 {
		return nil, fmt.Errorf("%s window has invalid utilization: %v", name, pct)
	}
	rounded := math.Round(pct*10) / 10
	if rounded == 0 {
		rounded = 0
	}

	d := durationMins
	return &usage.Window{
		UsedPercent:        rounded,
		WindowDurationMins: &d,
		ResetsAt:           parseResetTime(raw.ResetsAt),
	}, nil
}

func parseResetTime(raw *string) *int64 {
	if raw == nil {
		return nil
	}
	s := strings.TrimSpace(*raw)
	if s == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return nil
	}
	unix := t.Unix()
	if unix <= 0 {
		return nil
	}
	return &unix
}
