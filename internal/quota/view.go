package quota

import (
	"time"

	"factory/internal/vault"
)

// Fresh is how long a figure counts as current. After that it is a lower
// bound until its window resets: use can only have grown since.
const Fresh = 15 * time.Minute

// The windows' lengths, for a figure that does not say when it resets.
const (
	fiveLength = 5 * time.Hour
	weekLength = 7 * 24 * time.Hour
)

// Usage is what Factory knows now of a subscription's windows.
type Usage struct {
	Five *Window `json:"five,omitempty"`
	Week *Window `json:"week,omitempty"`
}

// Window is one window as Factory knows it now: the newest figure, how old
// it is, where it came from, and how far it can still be trusted.
type Window struct {
	vault.Window
	// AsOf is when the figure was learned.
	AsOf time.Time `json:"asOf"`
	// Source says where it came from, to be shown as it is: "run <id>",
	// "report from <device>", "check", or empty when that is not known.
	Source string `json:"source,omitempty"`
	// SourceKind, Run and Device are the same, for programs.
	SourceKind Source `json:"sourceKind,omitempty"`
	Run        string `json:"run,omitempty"`
	Device     string `json:"device,omitempty"`
	// LowerBound means the figure is older than Fresh and its window has
	// not reset since: at least this much is used now.
	LowerBound bool `json:"lowerBound,omitempty"`
	// Unknown means the window has reset since the figure: what is used
	// now is not known, but it is at least 0. Used is 0 then.
	Unknown bool `json:"unknown,omitempty"`
}

// ViewOf makes the windows as they stand at now out of samples: for each
// window the newest sample that has it, a sample with a known source
// before one without.
func ViewOf(now time.Time, samples ...Sample) *Usage {
	u := &Usage{}
	var five, week *Sample
	for i := range samples {
		x := &samples[i]
		if x.Five != nil && newer(x, five) {
			five = x
		}
		if x.Week != nil && newer(x, week) {
			week = x
		}
	}
	if five != nil {
		u.Five = windowAt(now, *five, *five.Five, fiveLength)
	}
	if week != nil {
		u.Week = windowAt(now, *week, *week.Week, weekLength)
	}
	if u.Five == nil && u.Week == nil {
		return nil
	}
	return u
}

func newer(x, best *Sample) bool {
	switch {
	case best == nil:
		return true
	case (x.Source == "") != (best.Source == ""):
		return x.Source != ""
	}
	return x.At.After(best.At)
}

func windowAt(now time.Time, x Sample, w vault.Window, length time.Duration) *Window {
	out := &Window{Window: w, AsOf: x.At, Source: label(x), SourceKind: x.Source, Run: x.Run, Device: x.Device}
	reset := w.Resets > 0 && now.Unix() >= w.Resets ||
		w.Resets == 0 && now.Sub(x.At) >= length // it has reset, whenever that was
	switch {
	case reset:
		out.Window, out.Unknown = vault.Window{}, true
	case now.Sub(x.At) > Fresh:
		out.LowerBound = true
	}
	return out
}

// label says where a sample came from, in words.
func label(x Sample) string {
	switch {
	case x.Source == FromReport && x.Device != "":
		return "report from " + x.Device
	case x.Source == FromReport:
		return "report"
	case x.Source == FromCheck:
		return "check"
	case x.Run != "":
		return "run " + x.Run
	}
	return string(x.Source)
}
