package host

import (
	"encoding/json"
	"fmt"

	"factory/internal/event"
)

// When a run's app is to start and the repository has no factory.yml nor
// servers the run knows, the run asks people what to do, as it asks about
// destinations off the allowlist: have a run of its own set the app up
// (it writes a factory.yml and opens a pull request), start the app in
// this run only, or not ask again for the repository.

// Answers to the question about a missing factory.yml.
const (
	AppSetUp = "setup" // a run of its own writes a factory.yml
	AppHere  = "here"  // the agent starts the app in this run only
	AppNever = "never" // the repository's runs no longer ask
	AppAsk   = "ask"   // they ask again, after "never"
)

// AppDecision is what a person answered, and for AppSetUp the run that
// sets the app up.
type AppDecision struct {
	Decision string `json:"decision"`
	By       string `json:"by,omitempty"`
	Run      string `json:"run,omitempty"`
}

// DecideApp records an answer to the question about a missing factory.yml,
// as app.decided in the run's log.
func (m *Manager) DecideApp(runID string, d AppDecision) (Run, error) {
	switch d.Decision {
	case AppSetUp, AppHere, AppNever, AppAsk:
	default:
		return Run{}, fmt.Errorf("decision %q: want setup, here, never or ask", d.Decision)
	}
	return m.withRun(runID, func(r *Run) (*event.Event, error) {
		r.AppQuiet = d.Decision == AppNever
		e := event.New(event.AppDecided, d)
		return &e, nil
	})
}

// missingData adds to app.missing what the question needs: the run's
// repository, and whether its runs ask at all, so it shows as a line
// when they do not.
func missingData(data json.RawMessage, r *Run) json.RawMessage {
	var d map[string]any
	if json.Unmarshal(data, &d) != nil || d == nil {
		d = map[string]any{}
	}
	if r.AppQuiet {
		d["quiet"] = true
	}
	if r.Repo != nil {
		d["repo"] = r.Repo.Name
	}
	b, _ := json.Marshal(d)
	return b
}
