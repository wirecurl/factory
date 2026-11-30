package quota

import (
	"encoding/json"
	"testing"

	"factory/internal/vault"
)

func TestTheAgentsRateLimitInfoIsMappedOnlyWhereItNamesTheWindow(t *testing.T) {
	cases := []struct {
		name       string
		info       string
		five, week *vault.Window
		status     string
	}{
		{name: "the 5-hour window", info: `{"status":"allowed_warning","rateLimitType":"five_hour","utilization":0.82,"resetsAt":1800000000}`,
			five: &vault.Window{Used: 82, Resets: 1800000000}, status: "allowed_warning"},
		{name: "the weekly window ran out", info: `{"status":"rejected","rateLimitType":"seven_day","resetsAt":1800000000000}`,
			week: &vault.Window{Used: 100, Resets: 1800000000, Full: true}, status: "rejected"},
		{name: "no window named", info: `{"status":"allowed","utilization":0.5}`, status: "allowed"},
		{name: "a window Factory does not show", info: `{"status":"allowed","rateLimitType":"seven_day_opus","utilization":0.9}`, status: "allowed"},
		{name: "a window without its use", info: `{"status":"allowed","rateLimitType":"five_hour"}`, status: "allowed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			x, ok := AgentSample(FromAgent, json.RawMessage(c.info))
			if !ok || x.Source != FromAgent || x.Status != c.status {
				t.Fatalf("sample = %+v, %v", x, ok)
			}
			for _, w := range []struct {
				name      string
				got, want *vault.Window
			}{{"five", x.Five, c.five}, {"week", x.Week, c.week}} {
				if (w.got == nil) != (w.want == nil) || w.got != nil && *w.got != *w.want {
					t.Errorf("%s = %+v, want %+v", w.name, w.got, w.want)
				}
			}
			// Everything the agent said stays, raw.
			if b, _ := json.Marshal(x.Other["rateLimit"]); string(b) != c.info {
				t.Errorf("other = %s", b)
			}
		})
	}
	if _, ok := AgentSample(FromAgent, json.RawMessage(`"nonsense"`)); ok {
		t.Error("a string was read as rate limit info")
	}
}
