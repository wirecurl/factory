package vault

import (
	"math"
	"strconv"
	"time"
)

// Usage is a subscription's use in its 5-hour and weekly windows, read from
// the rate limit headers of the provider's answers.
type Usage struct {
	Five *Window `json:"five,omitempty"`
	Week *Window `json:"week,omitempty"`
}

// Window is the use of one window.
type Window struct {
	Used   float64 `json:"used"`             // percent of the window
	Resets int64   `json:"resets,omitempty"` // seconds since the epoch
	// Full means the provider refuses requests until the window resets.
	Full bool `json:"full,omitempty"`
}

const unified = "anthropic-ratelimit-unified-"

// UsageOf reads the windows out of a credential's limit headers. It is nil
// when the headers say nothing about them, as for API keys.
func UsageOf(limits map[string]string, now time.Time) *Usage {
	u := &Usage{Five: window(limits, "5h", "five_hour", now), Week: window(limits, "7d", "seven_day", now)}
	if u.Five == nil && u.Week == nil {
		return nil
	}
	return u
}

// window reads one window. name is its part of the header names, claim the
// name the provider uses when that window is why it refuses requests.
func window(l map[string]string, name, claim string, now time.Time) *Window {
	used, hasUsed := number(l[unified+name+"-utilization"])
	reset, _ := number(l[unified+name+"-reset"])
	// A refused request may name only the window that ran out, with the
	// reset of the refusal, and leave out the window's own figures.
	full := l[unified+name+"-status"] == "rejected" ||
		l[unified+"status"] == "rejected" && l[unified+"representative-claim"] == claim
	if full && reset == 0 {
		reset, _ = number(l[unified+"reset"])
	}
	if !hasUsed && !full {
		return nil
	}
	// The figures only change with the next request. Once the window has
	// reset, what was used in it no longer counts.
	if reset > 0 && int64(reset) <= now.Unix() {
		return &Window{}
	}
	w := &Window{Used: used * 100, Resets: int64(reset), Full: full}
	// A window the provider closed is used up, even if the last figure it
	// sent for it was a little below the limit.
	if full {
		w.Used = max(w.Used, 100)
	}
	return w
}

func number(s string) (float64, bool) {
	f, err := strconv.ParseFloat(s, 64)
	return f, err == nil && f >= 0 && !math.IsInf(f, 0)
}
