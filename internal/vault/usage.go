package vault

import (
	"math"
	"strconv"
	"strings"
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

// Unified starts the names of the headers in which the provider reports a
// subscription's windows. They are not documented; Factory reads what
// arrives and keeps what it does not understand.
const Unified = "anthropic-ratelimit-unified-"

const unified = Unified

// UsageOf reads the windows out of a credential's limit headers. It is nil
// when the headers say nothing about them, as for API keys.
func UsageOf(limits map[string]string, now time.Time) *Usage {
	r := ReadLimits(limits)
	u := &Usage{Five: r.Five.asOf(now), Week: r.Week.asOf(now)}
	if u.Five == nil && u.Week == nil {
		return nil
	}
	return u
}

// asOf is a window as it stands at now: once it has reset, what was used
// in it no longer counts.
func (w *Window) asOf(now time.Time) *Window {
	if w == nil {
		return nil
	}
	if w.Resets > 0 && w.Resets <= now.Unix() {
		return &Window{}
	}
	c := *w
	return &c
}

// Limits is what one set of rate limit headers says, as sent: the two
// windows Factory shows, the unified status (allowed, allowed_warning,
// rejected), and every other unified header without its prefix, such as
// per-model weekly windows or overage, so nothing the provider sends is
// lost.
type Limits struct {
	Five   *Window
	Week   *Window
	Status string
	Other  map[string]string
}

// The headers that make up the windows and the status; ReadLimits keeps
// all others in Other.
var windowHeaders = map[string]bool{
	"5h-utilization": true, "5h-reset": true, "5h-status": true,
	"7d-utilization": true, "7d-reset": true, "7d-status": true,
	"status": true,
}

// ReadLimits reads rate limit headers without judging them against the
// clock: a window that has reset since is returned as it was.
func ReadLimits(l map[string]string) Limits {
	r := Limits{Five: window(l, "5h", "five_hour"), Week: window(l, "7d", "seven_day"), Status: l[unified+"status"]}
	for k, v := range l {
		if name, ok := strings.CutPrefix(k, unified); ok && !windowHeaders[name] {
			if r.Other == nil {
				r.Other = map[string]string{}
			}
			r.Other[name] = v
		}
	}
	return r
}

// window reads one window. name is its part of the header names, claim the
// name the provider uses when that window is why it refuses requests.
func window(l map[string]string, name, claim string) *Window {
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
