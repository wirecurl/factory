package host

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"

	"factory/internal/egress"
	"factory/internal/event"
)

// A sandbox reaches the internet only where the server's allowlist lets it.
// When it is refused somewhere else, the run asks people whether it may:
// for this run alone, always (on the server's allowlist), or not at all.
// The run's caller may also allow destinations for it up front or at any
// time. The server's egress lets a run's sandbox reach what was allowed
// for it.

// Reach holds a run's destinations off the server's allowlist, as
// allowlist entries.
type Reach struct {
	// Asked waits on a decision.
	Asked []string `json:"asked,omitempty"`
	// Allow may be reached by this run.
	Allow []string `json:"allow,omitempty"`
	// Refused was declined; the run does not ask again.
	Refused []string `json:"refused,omitempty"`
	// News tells the agent what was decided, with its next message.
	News []string `json:"news,omitempty"`
}

func (r *Reach) clone() *Reach {
	return &Reach{Asked: slices.Clone(r.Asked), Allow: slices.Clone(r.Allow), Refused: slices.Clone(r.Refused), News: slices.Clone(r.News)}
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

// ReachDecision is what a person decided about a destination for the run.
type ReachDecision struct {
	Target   string `json:"target"`
	Decision string `json:"decision"`
	By       string `json:"by,omitempty"`
}

// newReach checks the destinations a new run's caller allows for it.
func newReach(allow []string) (*Reach, error) {
	list, err := egress.RunPatterns(allow)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &Reach{Allow: list}, nil
}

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

// DecideReach settles a destination for the run, asked for or not: "run"
// allows it for this run alone, "always" says the server's allowlist has it
// now, and "no" declines it or takes it back, after which the run does not
// ask about it again. A decision that changes nothing records nothing. The
// agent learns of it with its next message. A sandbox that is awake starts
// its Compose services again when it may reach more, as their images may
// have waited on it.
func (m *Manager) DecideReach(runID string, d ReachDecision) (Run, error) {
	switch d.Decision {
	case ReachRun, ReachAlways, ReachNo:
	default:
		return Run{}, fmt.Errorf("decision %q: want run, always or no", d.Decision)
	}
	if d.Target == "" {
		return Run{}, errors.New("no target")
	}
	changed := false
	run, err := m.withRun(runID, func(r *Run) (*event.Event, error) {
		if r.Reach == nil {
			r.Reach = &Reach{}
		}
		x := r.Reach
		asked, allowed, refused := slices.Contains(x.Asked, d.Target), slices.Contains(x.Allow, d.Target), slices.Contains(x.Refused, d.Target)
		switch {
		case d.Decision == ReachRun && allowed && !asked, d.Decision == ReachNo && refused && !asked:
			return nil, nil
		case d.Decision == ReachRun && !allowed && len(x.Allow) >= egress.MaxRunAllow:
			return nil, egress.ErrRunFull
		}
		same := func(t string) bool { return t == d.Target }
		x.Asked = slices.DeleteFunc(x.Asked, same)
		x.Allow = slices.DeleteFunc(x.Allow, same)
		x.Refused = slices.DeleteFunc(x.Refused, same)
		switch d.Decision {
		case ReachRun:
			x.Allow = append(x.Allow, d.Target)
		case ReachNo:
			x.Refused = append(x.Refused, d.Target)
		}
		if n := reachNews(d, asked, allowed); n != "" {
			x.News = append(x.News, n)
		}
		changed = true
		e := event.New(event.ReachDecided, event.Reach{Target: d.Target, Decision: d.Decision, By: d.By})
		return &e, nil
	})
	if err != nil || !changed {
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

// reachNews is what the agent is told of a decision: what it may reach
// now, and what it may not, if it asked for it or had it.
func reachNews(d ReachDecision, asked, allowed bool) string {
	who := d.By
	if who == "" {
		who = "People"
	}
	switch {
	case d.Decision == ReachRun:
		return fmt.Sprintf("%s allowed %s for this run. You may reach it now; try again what was refused.", who, d.Target)
	case d.Decision == ReachAlways:
		return fmt.Sprintf("%s put %s on the server's allowlist. You may reach it now; try again what was refused.", who, d.Target)
	case allowed:
		return fmt.Sprintf("%s took back %s for this run. You may no longer reach it.", who, d.Target)
	case asked:
		return fmt.Sprintf("%s declined %s for this run. Do not try to reach it another way; go on without it, or say why you need it.", who, d.Target)
	}
	return ""
}

// withReachNewsLocked puts what people decided about destinations ahead of
// a message to the agent. The message in the log stays as written.
func (sb *sandbox) withReachNewsLocked(text string) string {
	r := sb.run.Reach
	if r == nil || len(r.News) == 0 {
		return text
	}
	news := r.News
	r.News = nil
	return "Factory: " + strings.Join(news, "\nFactory: ") + "\n\n---\n" + text
}
