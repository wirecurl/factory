package server

import (
	"factory/internal/event"
	"factory/internal/quota"
	"factory/internal/vault"
)

// NoteEvent learns from a run's events what they tell about the windows
// of the run's subscription: the agent's own rate limit reports. The
// server's fleet calls it for every event a host sends.
func (s *Server) NoteEvent(e event.Event) {
	if s.Quota == nil || s.Vault == nil || e.Type != event.Limits {
		return
	}
	cred, ok := s.subscriptionOf(e.Run)
	if !ok {
		return
	}
	x, ok := quota.AgentSample(quota.FromAgent, e.Data)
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
