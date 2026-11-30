package server

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"factory/internal/event"
	"factory/internal/host"
	"factory/internal/quota"
	"factory/internal/vault"
)

const (
	subToken = "sk-ant-oat01-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-1234"
	keyToken = "sk-ant-api03-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb-5678"
)

// quotaServer is a server with a vault, a subscription, an API key and a
// run on each.
func quotaServer(t *testing.T) (s *Server, sub, key vault.Credential) {
	t.Helper()
	v, err := vault.Open(t.TempDir(), filepath.Join(t.TempDir(), "k"))
	if err != nil {
		t.Fatal(err)
	}
	q, err := quota.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sub, _ = v.Add("Max", vault.ClaudeSubscription, "", subToken)
	key, _ = v.Add("Key", vault.AnthropicAPIKey, "", keyToken)
	s = &Server{Store: host.Store{Dir: t.TempDir()}, Vault: v, Quota: q}
	for id, c := range map[string]string{"20261130-140000-aaaaaa": sub.ID, "20261130-140000-bbbbbb": key.ID} {
		if err := s.Store.Save(&host.Run{ID: id, Credential: c, State: host.StateRunning}); err != nil {
			t.Fatal(err)
		}
	}
	return s, sub, key
}

func TestTheAgentsLimitsEventIsASample(t *testing.T) {
	s, sub, key := quotaServer(t)
	at := time.Date(2026, 11, 30, 14, 5, 0, 0, time.UTC)
	limits := json.RawMessage(`{"status":"allowed_warning","rateLimitType":"five_hour","utilization":0.91,"resetsAt":1800000000,"overageStatus":"rejected"}`)
	for _, e := range []event.Event{
		{Run: "20261130-140000-aaaaaa", Seq: 7, Time: at, Type: event.Limits, Data: limits},
		{Run: "20261130-140000-bbbbbb", Seq: 3, Time: at, Type: event.Limits, Data: limits}, // an API key has no windows
		{Run: "20261130-140000-ffffff", Seq: 1, Time: at, Type: event.Limits, Data: limits}, // no such run
		{Run: "20261130-140000-aaaaaa", Seq: 8, Time: at, Type: event.Usage, Data: json.RawMessage(`{"used":1}`)},
	} {
		s.NoteEvent(e)
	}
	got := s.Quota.Latest(sub.ID)
	if len(got) != 1 || got[0].Source != quota.FromAgent || got[0].Run != "20261130-140000-aaaaaa" || !got[0].At.Equal(at) ||
		got[0].Five == nil || got[0].Five.Used != 91 || got[0].Status != "allowed_warning" {
		t.Fatalf("samples = %+v", got)
	}
	if l := s.Quota.Latest(key.ID); len(l) != 0 {
		t.Fatalf("the API key has samples: %+v", l)
	}
}

func TestATurnFailedOnTheLimitIsAFullSample(t *testing.T) {
	s, sub, _ := quotaServer(t)
	at := time.Date(2026, 11, 30, 14, 5, 0, 0, time.UTC)
	failed := func(seq int64, at time.Time, data string) event.Event {
		return event.Event{Run: "20261130-140000-aaaaaa", Seq: seq, Time: at, Type: event.TurnFailed, Data: json.RawMessage(data)}
	}
	s.NoteEvent(failed(4, at.Add(-time.Hour), `{"turn":1,"message":"boom","errorKind":"overloaded"}`))
	if l := s.Quota.Latest(sub.ID); len(l) != 0 {
		t.Fatalf("a failure for another reason is a sample: %+v", l)
	}
	// The agent's latest info still said "allowed_warning"; the refusal
	// says the window is full.
	s.NoteEvent(failed(9, at, `{"turn":2,"message":"You've hit your limit","errorKind":"rate_limit",`+
		`"rateLimit":{"status":"allowed_warning","rateLimitType":"five_hour","utilization":0.97,"resetsAt":1800000000},"resetsAt":"2027-01-15T08:00:00Z"}`))
	// The same event mirrored again.
	s.NoteEvent(failed(9, at, `{"turn":2,"errorKind":"rate_limit","rateLimit":{"status":"rejected","rateLimitType":"five_hour","resetsAt":1800000000}}`))
	samples, _ := s.Quota.Samples(sub.ID, at.Add(-time.Hour), at.Add(time.Hour))
	if len(samples) != 1 {
		t.Fatalf("samples = %+v", samples)
	}
	x := samples[0]
	if x.Source != quota.FromTurn || x.Run != "20261130-140000-aaaaaa" || x.Status != "rejected" || x.Five == nil ||
		*x.Five != (vault.Window{Used: 100, Resets: 1800000000, Full: true}) || x.Week != nil {
		t.Fatalf("sample = %+v %+v", x, x.Five)
	}

	// Without the agent's info the refusal is still kept, without a window.
	s.NoteEvent(failed(12, at.Add(time.Minute), `{"turn":3,"errorKind":"rate_limit"}`))
	samples, _ = s.Quota.Samples(sub.ID, at.Add(-time.Hour), at.Add(time.Hour))
	if len(samples) != 2 || samples[1].Status != "rejected" || samples[1].Five != nil || samples[1].Other["errorKind"] != "rate_limit" {
		t.Fatalf("samples = %+v", samples)
	}
}

func TestTheCredentialsShowEachWindowWithItsAgeAndSource(t *testing.T) {
	s, sub, key := quotaServer(t)
	s.Config = LoadConfig(filepath.Join(t.TempDir(), "server.json"), Config{LinkPublic: "x:1", PreviewScheme: "http"})
	now := time.Date(2026, 11, 30, 14, 5, 0, 0, time.UTC)
	s.Quota.Now = func() time.Time { return now }
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	resets := now.Add(2 * time.Hour).Unix()
	s.Quota.Add(sub.ID, quota.Sample{At: now.Add(-time.Hour), Source: quota.FromCheck, Five: &vault.Window{Used: 30, Resets: resets}, Week: &vault.Window{Used: 8}})
	s.Quota.Add(sub.ID, quota.Sample{At: now, Source: quota.FromRequest, Run: "20261130-140000-aaaaaa", Five: &vault.Window{Used: 42, Resets: resets}})

	type window struct {
		Used       float64   `json:"used"`
		Resets     int64     `json:"resets"`
		AsOf       time.Time `json:"asOf"`
		Source     string    `json:"source"`
		SourceKind string    `json:"sourceKind"`
		LowerBound bool      `json:"lowerBound"`
		Unknown    bool      `json:"unknown"`
	}
	usage := func() (five, week *window) {
		t.Helper()
		_, body := do(t, "GET", ts.URL+"/api/credentials", "")
		var list struct {
			Credentials []struct {
				ID    string `json:"id"`
				Usage *struct {
					Five *window `json:"five"`
					Week *window `json:"week"`
				} `json:"usage"`
			} `json:"credentials"`
		}
		if err := json.Unmarshal([]byte(body), &list); err != nil {
			t.Fatal(err)
		}
		for _, c := range list.Credentials {
			switch {
			case c.ID == key.ID && c.Usage != nil:
				t.Fatalf("an API key has windows: %s", body)
			case c.ID == sub.ID && c.Usage != nil:
				return c.Usage.Five, c.Usage.Week
			}
		}
		t.Fatalf("no usage: %s", body)
		return nil, nil
	}

	five, week := usage()
	if five.Used != 42 || !five.AsOf.Equal(now) || five.Source != "run 20261130-140000-aaaaaa" || five.SourceKind != "request" ||
		five.LowerBound || five.Unknown || week.Used != 8 || week.Source != "check" || !week.LowerBound {
		t.Fatalf("fresh: %+v %+v", five, week)
	}
	now = now.Add(20 * time.Minute)
	if five, _ := usage(); five.Used != 42 || !five.LowerBound || five.Unknown {
		t.Fatalf("20 minutes later: %+v", five)
	}
	now = time.Unix(resets, 0)
	if five, _ := usage(); five.Used != 0 || five.Resets != 0 || !five.Unknown || five.LowerBound || five.Source == "" {
		t.Fatalf("after the reset: %+v", five)
	}

	// The history, in all and in a range.
	path := ts.URL + "/api/credentials/" + sub.ID + "/usage"
	code, body := do(t, "GET", path, "")
	var got struct {
		Credential string         `json:"credential"`
		Samples    []quota.Sample `json:"samples"`
	}
	if code != 200 || json.Unmarshal([]byte(body), &got) != nil || got.Credential != sub.ID || len(got.Samples) != 2 ||
		got.Samples[0].Source != quota.FromCheck || got.Samples[1].Run != "20261130-140000-aaaaaa" {
		t.Fatalf("history = %d %s", code, body)
	}
	_, body = do(t, "GET", path+"?from=2026-11-30T13:30:00Z&to=2026-11-30T14:10:00Z", "")
	if json.Unmarshal([]byte(body), &got) != nil || len(got.Samples) != 1 || got.Samples[0].Source != quota.FromRequest {
		t.Fatalf("a range = %s", body)
	}
	_, body = do(t, "GET", path+"?from=2026-11-30T15:00:00Z", "")
	if json.Unmarshal([]byte(body), &got) != nil || len(got.Samples) != 0 {
		t.Fatalf("a time without samples = %s", body)
	}
	for _, bad := range []string{"?from=yesterday", "?from=2026-11-30&to=2026-11-29"} {
		if code, _ := do(t, "GET", path+bad, ""); code != 400 {
			t.Errorf("%s = %d", bad, code)
		}
	}
	if code, _ := do(t, "GET", ts.URL+"/api/credentials/c-ffffffffffff/usage", ""); code != 404 {
		t.Errorf("an unknown credential = %d", code)
	}

	// Figures from before there was a history show without a source.
	s.Quota = nil
	limitsAt := now.Add(-time.Minute)
	s.Vault.Used(sub.ID, 200, "", map[string]string{vault.Unified + "7d-utilization": "0.5"})
	c, _ := s.Vault.Get(sub.ID)
	c.LimitsAt = &limitsAt
	if u := s.usageOf(c); u == nil || u.Week == nil || u.Week.Used != 50 || u.Week.Source != "" || u.Five != nil {
		t.Fatalf("without a history: %+v", u)
	}
}
