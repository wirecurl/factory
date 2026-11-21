package vault

import (
	"testing"
	"time"
)

func TestUsageReadsTheWindows(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	later, past := "1003600", "999000"
	cases := []struct {
		name   string
		limits map[string]string
		five   *Window
		week   *Window
	}{
		{name: "an API key has no windows", limits: map[string]string{"anthropic-ratelimit-requests-limit": "50"}},
		{
			name: "both windows in use",
			limits: map[string]string{
				unified + "5h-utilization": "0.42", unified + "5h-reset": later,
				unified + "7d-utilization": "0.1",
			},
			five: &Window{Used: 42, Resets: 1003600},
			week: &Window{Used: 10},
		},
		{
			name:   "a window that has reset counts nothing",
			limits: map[string]string{unified + "5h-utilization": "0.9", unified + "5h-reset": past},
			five:   &Window{},
		},
		{
			name: "a refused window is full, whatever it said before",
			limits: map[string]string{
				unified + "5h-utilization": "0.98", unified + "5h-reset": later, unified + "5h-status": "rejected",
			},
			five: &Window{Used: 100, Resets: 1003600, Full: true},
		},
		{
			name: "a refusal that only names its window",
			limits: map[string]string{
				unified + "status": "rejected", unified + "representative-claim": "five_hour", unified + "reset": later,
				unified + "7d-utilization": "0.3",
			},
			five: &Window{Used: 100, Resets: 1003600, Full: true},
			week: &Window{Used: 30},
		},
		{
			name: "the weekly window ran out",
			limits: map[string]string{
				unified + "status": "rejected", unified + "representative-claim": "seven_day",
				unified + "5h-utilization": "0.5", unified + "7d-utilization": "0.99", unified + "7d-reset": later,
			},
			five: &Window{Used: 50},
			week: &Window{Used: 100, Resets: 1003600, Full: true},
		},
		{
			name: "a refusal is over once its window resets",
			limits: map[string]string{
				unified + "status": "rejected", unified + "representative-claim": "five_hour", unified + "reset": past,
			},
			five: &Window{},
		},
		{name: "figures that are no numbers are left out", limits: map[string]string{unified + "5h-utilization": "lots"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			u := UsageOf(c.limits, now)
			if c.five == nil && c.week == nil {
				if u != nil {
					t.Fatalf("usage = %+v, want none", u)
				}
				return
			}
			if u == nil {
				t.Fatal("no usage")
			}
			for _, w := range []struct {
				name      string
				got, want *Window
			}{{"5h", u.Five, c.five}, {"7d", u.Week, c.week}} {
				if (w.got == nil) != (w.want == nil) || w.got != nil && *w.got != *w.want {
					t.Errorf("%s = %+v, want %+v", w.name, w.got, w.want)
				}
			}
		})
	}
}

// A refusal may carry fewer headers than an answer. What it leaves out
// still stands, and what it says wins.
func TestLimitsAddUp(t *testing.T) {
	v, err := Open(t.TempDir(), t.TempDir()+"/k")
	if err != nil {
		t.Fatal(err)
	}
	c, _ := v.Add("", ClaudeSubscription, "", subToken)
	v.Used(c.ID, 200, "", map[string]string{unified + "5h-utilization": "0.98", unified + "7d-utilization": "0.4", unified + "status": "allowed"})
	v.Used(c.ID, 429, "rate limited", map[string]string{unified + "status": "rejected", unified + "representative-claim": "five_hour"})
	v.Used(c.ID, 500, "overloaded", nil)
	got, _ := v.Get(c.ID)
	u := UsageOf(got.Limits, time.Now())
	if u == nil || u.Five == nil || !u.Five.Full || u.Five.Used != 100 || u.Week == nil || u.Week.Used != 40 {
		t.Fatalf("usage = %+v %+v, limits %v", u.Five, u.Week, got.Limits)
	}

	v.Checked(c.ID, true, "fine", map[string]string{unified + "status": "allowed", unified + "5h-utilization": "0.01"})
	got, _ = v.Get(c.ID)
	if u := UsageOf(got.Limits, time.Now()); u.Five.Full || u.Five.Used != 1 || got.Requests != 3 {
		t.Fatalf("after a check: %+v, %d requests", u.Five, got.Requests)
	}
}
