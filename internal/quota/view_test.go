package quota

import (
	"testing"
	"time"

	"factory/internal/vault"
)

func TestAFigureAgesIntoALowerBoundAndIsUnknownAfterItsReset(t *testing.T) {
	asOf := time.Date(2026, 11, 30, 14, 5, 0, 0, time.UTC)
	resets := asOf.Add(3 * time.Hour)
	x := Sample{At: asOf, Source: FromRequest, Run: "20261130-140000-aaaaaa",
		Five: &vault.Window{Used: 42, Resets: resets.Unix()}, Week: &vault.Window{Used: 10}}
	cases := []struct {
		name              string
		now               time.Time
		used              float64
		lowerBound, unkwn bool
	}{
		{"fresh", asOf.Add(time.Minute), 42, false, false},
		{"just fresh", asOf.Add(Fresh), 42, false, false},
		{"older: a lower bound", asOf.Add(Fresh + time.Second), 42, true, false},
		{"hours older, before the reset", resets.Add(-time.Second), 42, true, false},
		{"at the reset", resets, 0, false, true},
		{"a day later", asOf.Add(24 * time.Hour), 0, false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			u := ViewOf(c.now, x)
			w := u.Five
			if w.Used != c.used || w.LowerBound != c.lowerBound || w.Unknown != c.unkwn || !w.AsOf.Equal(asOf) ||
				w.Source != "run 20261130-140000-aaaaaa" || w.SourceKind != FromRequest {
				t.Fatalf("five = %+v", w)
			}
			if c.unkwn && (w.Resets != 0 || w.Full) {
				t.Fatalf("a window that reset still says %+v", w.Window)
			}
		})
	}
	// A week without its reset counts as reset a week after the figure.
	if w := ViewOf(asOf.Add(6*24*time.Hour), x).Week; !w.LowerBound || w.Used != 10 {
		t.Fatalf("week after 6 days = %+v", w)
	}
	if w := ViewOf(asOf.Add(7*24*time.Hour), x).Week; !w.Unknown {
		t.Fatalf("week after 7 days = %+v", w)
	}
}

func TestTheNewestFigureOfEachWindowCounts(t *testing.T) {
	at := time.Date(2026, 11, 30, 14, 0, 0, 0, time.UTC)
	full := &vault.Window{Used: 100, Resets: at.Add(time.Hour).Unix(), Full: true}
	samples := []Sample{
		{At: at, Source: FromRequest, Run: "r1", Five: &vault.Window{Used: 90}, Week: &vault.Window{Used: 30}},
		{At: at.Add(2 * time.Minute), Source: FromReport, Device: "laptop", Five: &vault.Window{Used: 95}},
		{At: at.Add(3 * time.Minute), Source: FromTurn, Run: "r2", Five: full},
		{At: at.Add(4 * time.Minute), Source: FromAgent, Run: "r2", Status: "rejected"}, // names no window
		// Figures without a known source, such as those from before the
		// history, count only where nothing else is known.
		{At: at.Add(5 * time.Minute), Five: &vault.Window{Used: 1}, Week: &vault.Window{Used: 2}},
	}
	u := ViewOf(at.Add(5*time.Minute), samples...)
	if u.Five.Source != "run r2" || u.Five.SourceKind != FromTurn || !u.Five.Full || u.Five.Used != 100 {
		t.Fatalf("five = %+v", u.Five)
	}
	if u.Week.Source != "run r1" || u.Week.Used != 30 {
		t.Fatalf("week = %+v", u.Week)
	}
	if w := ViewOf(at, samples[1]).Five; w.Source != "report from laptop" || w.Device != "laptop" {
		t.Fatalf("a report = %+v", w)
	}
	if w := ViewOf(at, Sample{At: at, Source: FromCheck, Five: &vault.Window{}}).Five; w.Source != "check" {
		t.Fatalf("a check = %+v", w)
	}
	if w := ViewOf(at, samples[4]).Five; w.Source != "" || w.Used != 1 {
		t.Fatalf("without a source = %+v", w)
	}
	if ViewOf(at, samples[3]) != nil || ViewOf(at) != nil {
		t.Fatal("windows out of nothing")
	}
}
