package server

import (
	"encoding/json"

	"factory/internal/event"
	"factory/internal/quota"
	"factory/internal/vault"
)

// NoteEvent learns from a run's events what they tell about the windows
// of the run's subscription: the agent's own rate limit reports, and a
// turn the provider refused because a window ran out. The server's fleet
// calls it for every event a host sends.
func (s *Server) NoteEvent(e event.Event) {
	if s.Quota == nil || s.Vault == nil || e.Type != event.Limits && e.Type != event.TurnFailed {
		return
	}
	var x quota.Sample
	switch e.Type {
	case event.Limits:
		var ok bool
		if x, ok = quota.AgentSample(quota.FromAgent, e.Data); !ok {
			return
		}
	case event.TurnFailed:
		var d struct {
			ErrorKind string          `json:"errorKind"`
			RateLimit json.RawMessage `json:"rateLimit"`
		}
		if json.Unmarshal(e.Data, &d) != nil || d.ErrorKind != "rate_limit" {
			return
		}
		x = quota.TurnSample(d.RateLimit)
	}
	cred, ok := s.subscriptionOf(e.Run)
	if !ok {
		return
	}
	x.At, x.Run = e.Time, e.Run
	_, _ = s.Quota.Add(cred, x)
}

// subscriptionOf returns the subscription a run uses, if it uses one.
func (s *Server) subscriptionOf(runID string) (string, bool) {
	run, err := s.Store.Load(runID)
	if err != nil || run.Credential == "" {
		return "", false
	}
	c, ok := s.Vault.Get(run.Credential)
	return c.ID, ok && c.Kind == vault.ClaudeSubscription
}
