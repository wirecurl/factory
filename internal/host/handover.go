package host

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"factory/internal/event"
)

// A worker whose context has grown large goes on in a fresh session: the
// old session writes a handover in a fixed form, Factory adds what it knows
// itself, and the next message to the worker starts the new session with
// both. It works for any agent, also for those without a compact command,
// and the new session pays only for the briefing instead of the whole
// conversation on every step.

// handoverPrompt asks the old session for its handover.
const handoverPrompt = `Factory is handing your work in this run over to a fresh session of the agent, because this session's context has grown large. Write the handover for it now and do nothing else: no tool calls, no changes.

Use exactly these headings:

## Goal
What the person wants, in their terms, with what they asked for along the way.

## State
What is done, what is half done, which files and commits it touched, and what is not committed yet.

## Decisions
What was decided and why, including what was tried and dropped.

## Next steps
What to do next, in order, concrete enough to start without asking.

## Open questions
What is unclear or waits for the person.

Be concrete: paths, commands, names, numbers. The new session sees the files but none of this conversation. Keep it under 1500 words.`

// maxNote caps the old session's handover in the briefing.
const maxNote = 16000

// handing is the sandbox's part in a handover of the worker's context.
type handing struct {
	turn   int             // the turn that writes the handover, 0 when none runs
	note   strings.Builder // what the old session wrote in it
	reason string
	by     string
	before int64 // tokens in use when it started
}

// ErrHandingOver refuses a message while the worker writes its handover.
var ErrHandingOver = errors.New("Factory is handing the agent's work over to a fresh session; send the message again in a moment")

// handOverSkip says why the worker's context is not handed over after a
// turn, "" when it is. at is the setting: from this many tokens, 0 never.
func (c *contextState) handOverSkip(at int64) string {
	switch {
	case at <= 0:
		return "handing over is off"
	case c.used < at:
		return fmt.Sprintf("the context holds %d tokens, below %d", c.used, at)
	case c.limit != "" && c.limit != "allowed":
		return "the subscription's limit is " + c.limit
	}
	return ""
}

// maybeHandOverLocked starts a handover after a turn that left the
// worker's context above the setting. The caller made sure the agent is
// idle.
func (sb *sandbox) maybeHandOverLocked(turn int, stopReason string) bool {
	if stopReason == "cancelled" || turn == sb.ctx.compactTurn || sb.hand.turn != 0 || sb.stopping || sb.adv.busy {
		return false
	}
	at := int64(sb.m.settings().HandOverAt)
	if sb.ctx.handOverSkip(at) != "" {
		return false
	}
	return sb.startHandOverLocked(fmt.Sprintf("its context held %d tokens, the setting is %d", sb.ctx.used, at), "Factory") == nil
}

// startHandOverLocked has the worker write its handover, as a turn of its
// own. When the turn ends, handedOverLocked starts the fresh session.
func (sb *sandbox) startHandOverLocked(reason, by string) error {
	switch {
	case sb.stopping:
		return errors.New("the sandbox is going to sleep")
	case sb.busy():
		return errors.New("the agent is working; hand over once it is done")
	case sb.adv.busy:
		return errors.New("the advisor is reviewing; hand over once it is done")
	case sb.hand.turn != 0:
		return errors.New("a handover is under way")
	case sb.gitOp != "":
		return fmt.Errorf("Factory is running a %s in the sandbox", sb.gitOp)
	}
	sb.hand = handing{reason: reason, by: by, before: sb.ctx.used, turn: -1}
	o := sb.adv.base
	o.RunID, o.NewID, o.Images, o.Out = sb.run.ID, "", nil, nil
	o.Owner, o.Prompt, o.HandOver = "Factory", handoverPrompt, true
	o.Compact, o.FromAdvisor, o.SetAdvisor = false, false, false
	m, id := sb.m, sb.run.ID
	go func() {
		if _, _, err := m.Prompt(context.Background(), o); err != nil {
			if live := m.liveSandbox(id); live != nil {
				live.mu.Lock()
				live.hand = handing{}
				live.recordLocked(event.New(event.ContextHandedOver, map[string]any{"role": "worker", "failed": err.Error(), "reason": reason}))
				live.mu.Unlock()
			}
		}
	}()
	return nil
}

// noteHandOver collects what the old session writes for its handover.
func (sb *sandbox) noteHandOver(e event.Event) {
	if sb.hand.turn <= 0 || e.Type != event.MessageDelta {
		return
	}
	var t event.Text
	_ = json.Unmarshal(e.Data, &t)
	sb.hand.note.WriteString(t.Text)
}

// handedOverLocked ends the handover when turn is its turn: the run drops
// the old session, keeps the briefing for the next message, and the runner
// opens a fresh session. A turn the person cancelled keeps the old session.
// One that failed, as when the context is too full to write, hands over
// with Factory's part alone.
func (sb *sandbox) handedOverLocked(turn int, stopReason, failure string) bool {
	h := &sb.hand
	if turn == 0 || turn != h.turn {
		return false
	}
	note := strings.TrimSpace(h.note.String())
	reason, by, before := h.reason, h.by, h.before
	sb.hand = handing{}
	if stopReason == "cancelled" {
		sb.record(event.New(event.ContextHandedOver, map[string]any{"role": "worker", "failed": "the handover was stopped", "reason": reason}))
		return true
	}
	if failure != "" {
		note = ""
	}
	if len(note) > maxNote {
		note = note[:maxNote] + "…"
	}
	sb.handOverRunLocked(note, reason, by, before)
	sb.send(event.Command{Type: "session", Config: sb.run.Config})
	return true
}

// handOverRunLocked drops the run's worker session and keeps the briefing
// for the next message; the next session the runner opens is a fresh one.
func (sb *sandbox) handOverRunLocked(note, reason, by string, before int64) {
	r := sb.run
	old := r.SessionID
	r.Briefing = workerBriefing(sb.m.Store.EventsPath(r.ID), r, note)
	r.SessionID = ""
	sb.ctx.used, sb.ctx.compacted = 0, false
	d := map[string]any{"role": "worker", "session": old, "reason": reason, "before": before, "briefing": r.Briefing}
	if by != "" && by != "Factory" {
		d["by"] = by
	}
	if note == "" {
		d["noNote"] = true
	}
	sb.recordLocked(event.New(event.ContextHandedOver, d))
	_ = sb.m.Store.Save(r)
}

// withBriefingLocked puts the briefing ahead of the first message to a
// fresh session after a handover. The message in the log stays as written.
func (sb *sandbox) withBriefingLocked(text string) string {
	if sb.run.Briefing == "" {
		return text
	}
	b := sb.run.Briefing
	sb.run.Briefing = ""
	return b + "\n\n---\nThe message that goes on from here:\n\n" + text
}

// HandOver has the run's worker go on in a fresh session. A live, idle
// sandbox first has the old session write its handover; for a sleeping run
// Factory's own part is the briefing, as waking the old session would read
// its whole context without a warm cache.
func (m *Manager) HandOver(runID, by string) (Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if sb := m.live[runID]; sb != nil {
		sb.mu.Lock()
		defer sb.mu.Unlock()
		if sb.run.SessionID == "" {
			return Run{}, errors.New("the agent has no session to hand over yet")
		}
		if err := sb.startHandOverLocked("asked for by "+by, by); err != nil {
			return Run{}, err
		}
		return sb.run.copy(), nil
	}
	run, err := m.Store.Load(runID)
	if err != nil {
		return Run{}, err
	}
	switch {
	case run.State == StateExpired:
		return Run{}, errors.New("the run has expired")
	case run.State == StateRunning || run.State == StateWaiting:
		return Run{}, errors.New("the run has a turn in progress elsewhere")
	case run.SessionID == "":
		return Run{}, errors.New("the agent has no session to hand over yet")
	}
	old := run.SessionID
	run.Briefing = workerBriefing(m.Store.EventsPath(runID), run, "")
	run.SessionID = ""
	if err := m.Store.Save(run); err != nil {
		return Run{}, err
	}
	_ = m.Store.appendEvent(runID, event.New(event.ContextHandedOver, map[string]any{
		"role": "worker", "session": old, "reason": "asked for by " + by + " while the sandbox slept", "by": by, "noNote": true, "briefing": run.Briefing,
	}))
	return run.copy(), nil
}

// workerBriefing is what a fresh worker session starts from: the old
// session's handover, when it wrote one, and what Factory knows itself.
func workerBriefing(events string, r *Run, note string) string {
	var b strings.Builder
	b.WriteString("You are taking over a run that is under way, in a fresh session; the earlier session's context grew too large. What came before, in brief:\n")
	if task := firstPrompt(events); task != "" {
		if len(task) > maxTask {
			task = task[:maxTask] + "…"
		}
		b.WriteString("\n### The task, as the person first wrote it\n" + task + "\n")
	}
	if r.Title != "" {
		b.WriteString("\n### The run's title\n" + r.Title + "\n")
	}
	if plan := lastPlan(events); len(plan) > 0 {
		b.WriteString("\n### Your latest plan\n" + strings.Join(plan, "\n") + "\n")
	}
	if note != "" {
		b.WriteString("\n### The earlier session's handover\n" + note + "\n")
	} else {
		b.WriteString("\nThe earlier session wrote no handover; the files and Git history are the record of the work.\n")
	}
	if r.Repo != nil && r.Repo.Branch != "" {
		fmt.Fprintf(&b, "\nYou work on the branch %s of %s.", r.Repo.Branch, r.Repo.Name)
	}
	b.WriteString("\nBefore you go on, look at the current state yourself: `git status`, `git log`, and the files the handover names.")
	return b.String()
}

// lastPlan is the agent's latest plan in a run's log, one line per entry.
func lastPlan(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var plan []string
	r := bufio.NewReader(f)
	for {
		line, err := r.ReadBytes('\n')
		if bytes.Contains(line, []byte(`"`+event.Plan+`"`)) {
			var e struct {
				Type string `json:"type"`
				Data struct {
					Entries []struct {
						Content string `json:"content"`
						Status  string `json:"status"`
					} `json:"entries"`
				} `json:"data"`
			}
			if json.Unmarshal(line, &e) == nil && e.Type == event.Plan {
				plan = plan[:0]
				for _, x := range e.Data.Entries {
					plan = append(plan, fmt.Sprintf("- [%s] %s", x.Status, x.Content))
				}
			}
		}
		if err != nil {
			return plan
		}
	}
}
