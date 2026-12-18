package host

import (
	"errors"
	"fmt"

	"factory/internal/event"
)

// ProfileChange gives a run's worker another profile of the same agent.
// The profile's instructions, skills and rules are files the agent reads
// when it starts, so they take over with a new sandbox; the agent's session
// goes on in it.
type ProfileChange struct {
	Profile string            `json:"profile"` // the profile's id
	Kit     map[string]string `json:"kit"`     // the files the agent gets for it
	// Name and From name the new and the old profile for the run's log;
	// By is the person who switched.
	Name string `json:"name,omitempty"`
	From string `json:"from,omitempty"`
	By   string `json:"by,omitempty"`
}

// profileRestart is why a sandbox ends for another profile.
const profileRestart = "its profile changed"

// SetProfile gives the run another profile. While the run sleeps it applies
// at once; an awake sandbox ends for it right away when the agent is idle,
// else when the agent has finished its work.
func (m *Manager) SetProfile(runID string, c ProfileChange) (Run, error) {
	if c.Profile == "" {
		return Run{}, errors.New("no profile given")
	}
	// No sandbox starts or ends for this run while m.mu is held.
	m.mu.Lock()
	defer m.mu.Unlock()
	data := map[string]any{"profile": c.Name, "from": c.From, "by": c.By}

	sb := m.live[runID]
	if sb == nil {
		run, err := m.Store.Load(runID)
		if err != nil {
			return Run{}, err
		}
		if run.State == StateExpired {
			return Run{}, fmt.Errorf("run %s has expired", runID)
		}
		applyCredential(run, TurnOptions{Profile: c.Profile, Kit: c.Kit})
		if err := m.Store.Save(run); err != nil {
			return Run{}, err
		}
		return run.copy(), m.Store.appendEvent(runID, event.New(event.ProfileChanged, data))
	}

	sb.mu.Lock()
	defer sb.mu.Unlock()
	if sb.busy() {
		sb.pendingProfile = &c
		data["restart"] = "after the turn"
	} else {
		sb.pendingProfile = nil
		applyCredential(sb.run, TurnOptions{Profile: c.Profile, Kit: c.Kit})
		data["restart"] = "now"
		defer sb.stopLocked(profileRestart)
	}
	sb.recordLocked(event.New(event.ProfileChanged, data))
	return sb.run.copy(), m.Store.Save(sb.run)
}
