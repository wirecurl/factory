package host

import (
	"errors"
	"fmt"
	"maps"

	"factory/internal/event"
)

// CredentialChange switches the credential a run's agent uses. The agent
// never holds the secret: the server puts it into each request, so a
// credential of the same kind takes effect with the agent's next request.
// One of another kind reads from another variable and changes how the agent
// signs in, so it needs a new sandbox.
type CredentialChange struct {
	Credential string            `json:"credential"` // the credential's id
	Env        map[string]string `json:"env"`        // the placeholders the agent reads for it
	// Name and From name the new and the old credential for the run's log;
	// By is the person who switched.
	Name string `json:"name,omitempty"`
	From string `json:"from,omitempty"`
	By   string `json:"by,omitempty"`
}

// ErrSwitchBusy refuses a message that would need a new sandbox while the
// agent is still working.
var ErrSwitchBusy = errors.New("the agent is still working; a credential of another kind can take over once the turn has ended")

// restartReason is why a sandbox ends for a credential of another kind.
const restartReason = "its credential changed to one of another kind"

// SetCredential switches the run's credential. Of the same kind, or while
// the run sleeps, it applies at once. Of another kind it applies by
// starting a new sandbox: right away when the agent is idle, else when the
// agent has finished its work.
func (m *Manager) SetCredential(runID string, c CredentialChange) (Run, error) {
	if c.Credential == "" {
		return Run{}, errors.New("no credential given")
	}
	// No sandbox starts or ends for this run while m.mu is held.
	m.mu.Lock()
	defer m.mu.Unlock()
	data := map[string]any{"credential": c.Name, "from": c.From, "by": c.By}

	sb := m.live[runID]
	if sb == nil {
		run, err := m.Store.Load(runID)
		if err != nil {
			return Run{}, err
		}
		if run.State == StateExpired {
			return Run{}, fmt.Errorf("run %s has expired", runID)
		}
		applyCredential(run, TurnOptions{Credential: c.Credential, Env: c.Env})
		if err := m.Store.Save(run); err != nil {
			return Run{}, err
		}
		return run.copy(), m.Store.appendEvent(runID, event.New(event.CredentialChanged, data))
	}

	sb.mu.Lock()
	defer sb.mu.Unlock()
	switch {
	case maps.Equal(sb.env, c.Env):
		sb.pendingCred = nil
		applyCredential(sb.run, TurnOptions{Credential: c.Credential, Env: c.Env})
	case !sb.busy():
		sb.pendingCred = nil
		applyCredential(sb.run, TurnOptions{Credential: c.Credential, Env: c.Env})
		data["restart"] = "now"
		defer sb.stopLocked(restartReason)
	default:
		sb.pendingCred = &c
		data["restart"] = "after the turn"
	}
	sb.recordLocked(event.New(event.CredentialChanged, data))
	return sb.run.copy(), m.Store.Save(sb.run)
}

// applyPendingLocked takes over what was chosen while the agent worked and
// needs a new sandbox, a credential of another kind or another profile, now
// that the agent is idle, and ends the sandbox so the next one starts with
// it. It reports whether it did.
func (sb *sandbox) applyPendingLocked() bool {
	cred, prof := sb.pendingCred, sb.pendingProfile
	if cred == nil && prof == nil {
		return false
	}
	sb.pendingCred, sb.pendingProfile = nil, nil
	reason := restartReason
	if cred != nil {
		applyCredential(sb.run, TurnOptions{Credential: cred.Credential, Env: cred.Env})
	}
	if prof != nil {
		applyCredential(sb.run, TurnOptions{Profile: prof.Profile, Kit: prof.Kit})
		if cred == nil {
			reason = profileRestart
		}
	}
	_ = sb.m.Store.Save(sb.run)
	sb.stopLocked(reason)
	return true
}

// staleCredential tells whether a message bringing env needs a new sandbox
// because the live one was started for a credential of another kind.
func (sb *sandbox) staleCredential(env map[string]string) bool {
	return env != nil && !maps.Equal(sb.env, env)
}
