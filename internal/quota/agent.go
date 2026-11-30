package quota

import (
	"encoding/json"

	"factory/internal/vault"
)

// rateLimit is the part of Claude Code's rate limit info (SDKRateLimitInfo
// in its Agent SDK) that maps onto a window. The adapter passes it on as
// usage_update._meta["_claude/rateLimit"], and with a turn that failed on
// the limit as the error's data.rateLimit.
type rateLimit struct {
	Status string `json:"status"`
	// ResetsAt is when the window resets, in seconds since the epoch.
	ResetsAt *float64 `json:"resetsAt"`
	// RateLimitType names the window: five_hour, seven_day,
	// seven_day_opus, seven_day_sonnet, seven_day_overage_included or
	// overage. It is optional.
	RateLimitType string `json:"rateLimitType"`
	// Utilization is the window's use as a fraction, as in the headers.
	Utilization *float64 `json:"utilization"`
}

// AgentSample reads the rate limit info an agent reported. The info is
// kept raw in Other; it fills Five or Week only when it names that window,
// since a window it does not name cannot be told from the others.
func AgentSample(source Source, raw json.RawMessage) (Sample, bool) {
	var info rateLimit
	if len(raw) == 0 || json.Unmarshal(raw, &info) != nil {
		return Sample{}, false
	}
	return info.sample(source, raw), true
}

// TurnSample is what a turn that failed on the limit tells: the account
// is refused, and the window the agent's latest rate limit info names, if
// it names one, is full until its reset.
func TurnSample(raw json.RawMessage) Sample {
	var info rateLimit
	if len(raw) == 0 || string(raw) == "null" || json.Unmarshal(raw, &info) != nil {
		info, raw = rateLimit{}, nil
	}
	info.Status = "rejected"
	x := info.sample(FromTurn, raw)
	if raw == nil {
		x.Other = map[string]any{"errorKind": "rate_limit"}
	}
	return x
}

func (r rateLimit) sample(source Source, raw json.RawMessage) Sample {
	x := Sample{Source: source, Status: r.Status, Other: map[string]any{"rateLimit": raw}}
	w := r.window()
	switch r.RateLimitType {
	case "five_hour":
		x.Five = w
	case "seven_day":
		x.Week = w
	}
	return x
}

// window is the named window as the info tells it, nil when it tells
// neither its use nor that it is full.
func (r rateLimit) window() *vault.Window {
	full := r.Status == "rejected"
	if r.Utilization == nil && !full {
		return nil
	}
	w := &vault.Window{Full: full}
	if r.Utilization != nil && *r.Utilization >= 0 {
		w.Used = *r.Utilization * 100
	}
	if full {
		w.Used = max(w.Used, 100)
	}
	if r.ResetsAt != nil && *r.ResetsAt > 0 {
		w.Resets = epochSeconds(*r.ResetsAt)
	}
	return w
}

// epochSeconds takes a time in seconds since the epoch, or in
// milliseconds, which some tools send.
func epochSeconds(t float64) int64 {
	if t > 1e12 {
		t /= 1000
	}
	return int64(t)
}
