package server

import (
	"encoding/json"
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
