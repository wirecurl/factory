package host

import (
	"context"
	"encoding/json"
	"fmt"

	"factory/internal/event"
)

// A sandbox that goes to sleep with a large context compacts it first. The
// agent's prompt cache is still warm then, so the agent reads its context
// at the cache price and writes a summary, and the next message after the
// sleep starts from that summary instead of paying for the whole context
// again. Only agents that offer a compact command do it.

// contextState is what the sandbox knows of the worker's context.
type contextState struct {
	used, size int64  // the agent's last report, in tokens
	compact    bool   // the agent offers a compact command
	limit      string // status of the subscription's last limits report
	// compacted: a compaction ran since a person's last turn, so the
	// next sleep does not start another one.
	compacted bool
	// compactTurn is the turn the host started to compact; sleepAfter is
	// why the sandbox goes to sleep once it has ended.
	compactTurn int
	sleepAfter  string
	before      int64 // tokens in use when the compaction started
}

func (c *contextState) noteUsage(data json.RawMessage) {
	var u struct {
		Used int64 `json:"used"`
		Size int64 `json:"size"`
	}
	if json.Unmarshal(data, &u) == nil && u.Size > 0 {
		c.used, c.size = u.Used, u.Size
	}
}

func (c *contextState) noteCommands(cmds []event.AgentCommand) {
	c.compact = false
	for _, x := range cmds {
		if x.Name == "compact" {
			c.compact = true
		}
	}
}

func (c *contextState) noteLimits(data json.RawMessage) {
	var l struct {
		Status string `json:"status"`
	}
	if json.Unmarshal(data, &l) == nil && l.Status != "" {
		c.limit = l.Status
	}
}

// personTurn: someone sent a message, so a sleep after it may compact
// again, and a sleep that waited for a compaction does not happen.
func (c *contextState) personTurn() {
	c.compacted = false
	c.sleepAfter = ""
}

// skip says why a sleep does not compact first, "" when it does. at is
// the setting: compact from this many tokens in use, 0 never.
func (c *contextState) skip(at int64) string {
	switch {
	case at <= 0:
		return "compacting before sleep is off"
	case !c.compact:
		return "the agent offers no compact command"
	case c.compacted:
		return "compacted already since the last message"
	case c.used < at:
		return fmt.Sprintf("the context holds %d tokens, below %d", c.used, at)
	// Like the agent's own compaction: not while the subscription refuses
	// requests or warns that it soon will.
	case c.limit != "" && c.limit != "allowed":
		return "the subscription's limit is " + c.limit
	}
	return ""
}

// sleepLocked puts the sandbox to sleep, compacting the agent's context
// first when it is large. The compaction is a turn of its own; the sandbox
// sleeps when it has ended.
func (sb *sandbox) sleepLocked(reason string) {
	if sb.stopping || sb.busy() || sb.adv.busy || sb.hand.turn != 0 || sb.asides > 0 {
		return
	}
	if sb.ctx.skip(int64(sb.m.settings().CompactAt)) != "" {
		sb.stopLocked(reason)
		return
	}
	sb.ctx.compacted = true
	sb.ctx.sleepAfter = reason
	sb.ctx.before = sb.ctx.used
	o := sb.adv.base
	o.RunID, o.NewID, o.Images, o.Out = sb.run.ID, "", nil, nil
	o.Owner, o.Prompt, o.Compact = "Factory", "/compact", true
	o.FromAdvisor, o.SetAdvisor = false, false
	m, id := sb.m, sb.run.ID
	go func() {
		if _, _, err := m.Prompt(context.Background(), o); err != nil {
			// Without the compaction the sandbox sleeps as it was going to.
			if live := m.liveSandbox(id); live != nil {
				live.mu.Lock()
				live.ctx.sleepAfter = ""
				live.stopLocked(reason)
				live.mu.Unlock()
			}
		}
	}()
}

// compactedLocked records how a compaction turn went, when turn is one.
func (sb *sandbox) compactedLocked(turn int, failure string) {
	if turn == 0 || turn != sb.ctx.compactTurn {
		return
	}
	d := map[string]any{"role": "worker", "before": sb.ctx.before, "after": sb.ctx.used, "size": sb.ctx.size, "reason": "before sleep"}
	if failure != "" {
		d["failed"] = failure
	}
	sb.record(event.New(event.ContextCompacted, d))
}
