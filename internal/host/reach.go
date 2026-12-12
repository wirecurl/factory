package host

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"

	"factory/internal/egress"
	"factory/internal/event"
)

// A sandbox reaches the internet only where the server's allowlist lets it.
// When it is refused somewhere else, the run asks people whether it may:
// for this run alone, always (on the server's allowlist), or not at all.
// The server's egress lets a run's sandbox reach what was allowed for it.

// Reach holds a run's destinations off the server's allowlist, as
// allowlist entries.
type Reach struct {
	// Asked waits on a decision.
	Asked []string `json:"asked,omitempty"`
	// Allow may be reached by this run.
	Allow []string `json:"allow,omitempty"`
	// Refused was declined; the run does not ask again.
	Refused []string `json:"refused,omitempty"`
}

func (r *Reach) clone() *Reach {
	return &Reach{Asked: slices.Clone(r.Asked), Allow: slices.Clone(r.Allow), Refused: slices.Clone(r.Refused)}
}

func (r *Reach) known(target string) bool {
	return slices.Contains(r.Asked, target) || slices.Contains(r.Allow, target) || slices.Contains(r.Refused, target)
}

// Decisions on a destination.
const (
	ReachRun    = "run"
	ReachAlways = "always"
	ReachNo     = "no"
)

// ReachDecision is what a person decided about a destination the run asked
// for.
type ReachDecision struct {
	Target   string `json:"target"`
	Decision string `json:"decision"`
	By       string `json:"by,omitempty"`
}

// errNotAsked means a decision on a destination the run did not ask for.
var errNotAsked = errors.New("the run does not ask for this destination")

// withRun changes a run's record, in its live sandbox when there is one,
// and records the event change returns, if any.
func (m *Manager) withRun(runID string, change func(r *Run) (*event.Event, error)) (Run, error) {
	if sb := m.liveSandbox(runID); sb != nil {
		sb.mu.Lock()
		defer sb.mu.Unlock()
		e, err := change(sb.run)
		if err != nil || e == nil {
			return sb.run.copy(), err
		}
		if err := m.Store.Save(sb.run); err != nil {
			return Run{}, err
		}
		sb.recordLocked(*e)
		return sb.run.copy(), nil
	}
	run, err := m.Store.Load(runID)
	if err != nil {
		return Run{}, err
	}
	if run.State == StateExpired {
		return Run{}, fmt.Errorf("run %s has expired", runID)
	}
	e, err := change(run)
	if err != nil || e == nil {
		return run.copy(), err
	}
	if err := m.Store.Save(run); err != nil {
		return Run{}, err
	}
	return run.copy(), m.Store.appendEvent(runID, *e)
}

// NoteRefused records that the run's sandbox was refused target on port,
// and asks people about it unless they decided already or the run asks
// too much. Port 0 means the one in target, or 80 or 443.
func (m *Manager) NoteRefused(runID, target string, port int) error {
	_, err := m.withRun(runID, func(r *Run) (*event.Event, error) {
		if r.Reach == nil {
			r.Reach = &Reach{}
		}
		if r.Reach.known(target) || len(r.Reach.Asked) >= egress.MaxAsked {
			return nil, nil
		}
		r.Reach.Asked = append(r.Reach.Asked, target)
		d := event.Reach{Target: target, Host: target, Port: port}
		if h, p, err := net.SplitHostPort(target); err == nil {
			d.Host = h
			d.Port, _ = strconv.Atoi(p)
		}
		e := event.New(event.ReachAsked, d)
		return &e, nil
	})
	return err
}

// DecideReach settles a destination the run asks for. A sandbox that is
// awake starts its Compose services again when it may reach more, as their
// images may have waited on it.
func (m *Manager) DecideReach(runID string, d ReachDecision) (Run, error) {
	switch d.Decision {
	case ReachRun, ReachAlways, ReachNo:
	default:
		return Run{}, fmt.Errorf("decision %q: want run, always or no", d.Decision)
	}
	run, err := m.withRun(runID, func(r *Run) (*event.Event, error) {
		if r.Reach == nil || !slices.Contains(r.Reach.Asked, d.Target) {
			return nil, errNotAsked
		}
		r.Reach.Asked = slices.DeleteFunc(r.Reach.Asked, func(t string) bool { return t == d.Target })
		switch d.Decision {
		case ReachRun:
			r.Reach.Allow = append(r.Reach.Allow, d.Target)
		case ReachNo:
			r.Reach.Refused = append(r.Reach.Refused, d.Target)
		}
		e := event.New(event.ReachDecided, event.Reach{Target: d.Target, Decision: d.Decision, By: d.By})
		return &e, nil
	})
	if err != nil {
		return run, err
	}
	if d.Decision != ReachNo {
		if sb := m.liveSandbox(runID); sb != nil {
			sb.mu.Lock()
			if !sb.closed {
				sb.send(event.Command{Type: "compose"})
			}
			sb.mu.Unlock()
		}
	}
	return run, nil
}
