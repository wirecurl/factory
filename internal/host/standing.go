package host

import (
	"fmt"
	"time"

	"factory/internal/event"
)

// working tells whether the run is in a turn.
func (r *Run) working() bool { return r.State == StateRunning || r.State == StateWaiting }

// expiry is when the run's work state goes if nothing happens from now on:
// never for a standing run.
func (r *Run) expiry(now time.Time) *time.Time {
	if r.Standing || r.Keep <= 0 {
		return nil
	}
	exp := now.UTC().Add(time.Duration(r.Keep))
	return &exp
}

// StandingChange makes a run standing or not; By is who did.
type StandingChange struct {
	Standing bool   `json:"standing"`
	By       string `json:"by,omitempty"`
}

// SetStanding makes a run standing or not, and records who did. A standing
// run's work state no longer expires; a run that stops standing expires as
// its retention says from now on, with the host's when it had none.
func (m *Manager) SetStanding(runID string, c StandingChange) (Run, error) {
	standing, by := c.Standing, c.By
	return m.withRun(runID, func(r *Run) (*event.Event, error) {
		if r.Standing == standing {
			return nil, nil
		}
		r.Standing = standing
		if !standing && r.Keep <= 0 {
			r.Keep = m.settings().Keep
		}
		if r.working() || standing {
			r.ExpiresAt = nil
		} else {
			r.ExpiresAt = r.expiry(time.Now())
		}
		d := map[string]any{"standing": standing}
		if by != "" {
			d["by"] = by
		}
		e := event.New(event.StandingChanged, d)
		return &e, nil
	})
}

// lifeEnded ends a sandbox that reached its maximum lifetime. A standing
// run's sandbox that works goes once its work is done.
func (sb *sandbox) lifeEnded(lifetime time.Duration) {
	reason := fmt.Sprintf("sandbox reached its maximum lifetime of %s", Duration(lifetime))
	sb.mu.Lock()
	if sb.run.Standing {
		defer sb.mu.Unlock()
		if sb.busy() || sb.adv.busy {
			sb.lifeOver = reason
			return
		}
		sb.stopLocked(reason)
		return
	}
	sb.mu.Unlock()
	sb.kill(reason)
}
