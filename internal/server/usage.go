package server

import (
	"net/http"
	"time"

	"factory/internal/meter"
)

// runUsage tells what a run's model requests used and cost, counted at the
// egress for every agent of the run. Cost is at the list prices: money for
// an API key, the equivalent value for a subscription.
func (s *Server) runUsage(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	if _, err := s.Store.Load(id); err != nil {
		fail(w, http.StatusNotFound, "no such run")
		return
	}
	use := meter.RunUse{Models: map[string]*meter.Use{}}
	if s.Meter != nil {
		use, _ = s.Meter.Run(id)
	}
	writeJSON(w, http.StatusOK, use)
}

// Share is what this server's runs used of a credential in the windows a
// subscription counts. The provider's percentages count every use of the
// account; this is the part that went through Factory.
type Share struct {
	Five meter.Use `json:"five"` // the last five hours
	Week meter.Use `json:"week"` // the last seven days
}

func (s *Server) shareOf(credential string) *Share {
	if s.Meter == nil {
		return nil
	}
	now := time.Now()
	sh := &Share{Five: s.Meter.Since(credential, now.Add(-5*time.Hour)), Week: s.Meter.Since(credential, now.Add(-7*24*time.Hour))}
	if sh.Week.Requests == 0 {
		return nil
	}
	return sh
}
