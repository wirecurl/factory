package host

import (
	"errors"
	"fmt"
	"slices"

	"factory/internal/event"
)

// ErrSessionBusy refuses a new session while the worker's current one is
// still in use.
var ErrSessionBusy = errors.New("the agent or the advisor is working; send the message for a new session once they are done")

// newSessionLocked drops the worker's session before a message that wants
// a new one. A live sandbox opens the new session at once; a sleeping run
// starts its next sandbox with one. The caller holds m.mu.
func (m *Manager) newSessionLocked(o TurnOptions) error {
	by := o.Owner
	if sb := m.settledLocked(o.RunID); sb != nil {
		sb.mu.Lock()
		defer sb.mu.Unlock()
		switch {
		case sb.busy(), sb.adv.busy, sb.hand.turn != 0:
			return ErrSessionBusy
		case sb.gitOp != "":
			return fmt.Errorf("Factory is running a %s in the sandbox; send the message again in a moment", sb.gitOp)
		}
		// The new session gets the MCP servers this message brings.
		if o.MCP != nil {
			sb.run.MCP = slices.Clone(o.MCP)
		}
		sb.recordLocked(clearSession(sb.run, by))
		sb.ctx.used, sb.ctx.compacted = 0, false
		if err := m.Store.Save(sb.run); err != nil {
			return err
		}
		sb.freshSessionLocked()
		return nil
	}
	run, err := m.Store.Load(o.RunID)
	if err != nil {
		return fmt.Errorf("run %s: %w", o.RunID, err)
	}
	switch run.State {
	case StateRunning, StateWaiting:
		return ErrSessionBusy
	case StateExpired:
		return fmt.Errorf("run %s has expired, its work state is gone (%s)", run.ID, run.ExpiredWhy)
	}
	e := clearSession(run, by)
	if err := m.Store.Save(run); err != nil {
		return err
	}
	return m.Store.appendEvent(run.ID, e)
}

// clearSession forgets the worker's session and what was meant for it, and
// returns the event that says so.
func clearSession(r *Run, by string) event.Event {
	d := map[string]any{"role": "worker", "session": r.SessionID}
	if by != "" {
		d["by"] = by
	}
	r.SessionID, r.Briefing, r.Nits = "", "", nil
	return event.New(event.SessionNew, d)
}
