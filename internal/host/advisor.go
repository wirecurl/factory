package host

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"

	"factory/internal/event"
)

// The advisor reads what happened as text, so it can be any agent from any
// provider: messages, thinking, tool calls with the files they changed,
// plans, and how each turn ended.

// maxTranscript is how much of the work since the last review the advisor
// gets; older parts are cut.
const maxTranscript = 60000

// The advisor's session starts over with a briefing once it fills up, so a
// long run does not grow its context without end. The agent's own report
// of its context decides; for an agent that reports none, an estimate of
// what the session was sent does.
const (
	advisorFill   = 0.5     // share of the context window
	advisorBudget = 150_000 // estimated tokens, when the agent reports no window
	advisorSaid   = 12      // earlier notes a fresh session is told of
	maxTask       = 4000    // characters of the task in a briefing
)

// estimateTokens guesses the tokens of a text: about four characters each.
func estimateTokens(text string) int { return len(text) / 4 }

// advising is the sandbox's part in the advisor's work.
type advising struct {
	text     strings.Builder
	last     string            // kind of the last piece, so streamed text joins up
	tools    map[string]string // tool id to title
	busy     bool              // a review is under way
	plan     []string          // the agent's latest plan, for a briefing
	followUp map[int]bool      // turns the advisor started
	base     TurnOptions       // for the turns the advisor starts
}

func (a *advising) section(kind, head string) {
	if a.last != kind {
		a.text.WriteString("\n\n### " + head + "\n")
		a.last = kind
	}
}

// note adds an event to what the advisor reads next.
func (sb *sandbox) note(e event.Event) {
	a := &sb.adv
	if a.tools == nil {
		a.tools = map[string]string{}
	}
	switch e.Type {
	case event.UserMessage:
		var d struct {
			Text    string `json:"text"`
			Owner   string `json:"owner"`
			Advisor bool   `json:"advisor"`
		}
		_ = json.Unmarshal(e.Data, &d)
		who := d.Owner + " (the person) wrote"
		if d.Advisor {
			who = "You (the advisor) sent the agent"
		}
		a.last = ""
		a.section("user", who)
		a.text.WriteString(d.Text)
	case event.MessageDelta, event.ThoughtDelta:
		var t event.Text
		_ = json.Unmarshal(e.Data, &t)
		if e.Type == event.MessageDelta {
			a.section("msg", "The agent")
		} else {
			a.section("thought", "The agent, thinking")
		}
		a.text.WriteString(t.Text)
	case event.ToolStarted, event.ToolUpdated:
		var t event.Tool
		_ = json.Unmarshal(e.Data, &t)
		if t.Title != "" {
			a.tools[t.ID] = t.Title
		}
		title := a.tools[t.ID]
		switch {
		case e.Type == event.ToolStarted:
			a.section("tools", "Tool calls")
			fmt.Fprintf(&a.text, "- %s", title)
			if t.Kind != "" {
				fmt.Fprintf(&a.text, " (%s)", t.Kind)
			}
			a.text.WriteString("\n")
		case t.Status == "completed" || t.Status == "failed":
			a.section("tools", "Tool calls")
			fmt.Fprintf(&a.text, "- %s: %s\n", t.Status, title)
			for _, d := range t.Diffs {
				fmt.Fprintf(&a.text, "  changed %s\n", d.Path)
			}
			if t.Status == "failed" && len(t.Output) > 0 {
				out := t.Output
				if len(out) > 8 {
					out = out[len(out)-8:]
				}
				a.text.WriteString("  output: " + strings.Join(out, "\n  ") + "\n")
			}
		}
	case event.Plan:
		var p struct {
			Entries []struct {
				Content string `json:"content"`
				Status  string `json:"status"`
			} `json:"entries"`
		}
		_ = json.Unmarshal(e.Data, &p)
		a.last = ""
		a.section("plan", "The agent's plan")
		a.plan = a.plan[:0]
		for _, x := range p.Entries {
			line := fmt.Sprintf("- [%s] %s", x.Status, x.Content)
			a.plan = append(a.plan, line)
			a.text.WriteString(line + "\n")
		}
	case event.TurnCompleted, event.TurnFailed:
		var d struct {
			Turn       int    `json:"turn"`
			StopReason string `json:"stopReason"`
			Message    string `json:"message"`
		}
		_ = json.Unmarshal(e.Data, &d)
		how := d.StopReason
		if e.Type == event.TurnFailed {
			how = "failed: " + d.Message
		}
		fmt.Fprintf(&a.text, "\n\n(Turn %d ended: %s)\n", d.Turn, how)
		a.last = ""
	}
}

var strictness = map[string]string{
	"relaxed": "Speak only about concerns and blockers; leave nits out.",
	"normal":  "Give nits only when they clearly matter.",
	"strict":  "Hold the work to a high bar: also give nits about tests, naming and edge cases.",
}

// reviewText is the advisor's prompt for a round.
func reviewText(turn int, transcript, strict string) string {
	if len(transcript) > maxTranscript {
		transcript = "[earlier part cut]\n" + transcript[len(transcript)-maxTranscript:]
	}
	s := strictness[strict]
	if s == "" {
		s = strictness["normal"]
	}
	return fmt.Sprintf(`Turn %d of the run has ended. This is what happened since your last look:

%s

---
Read files yourself if a note needs evidence. Then answer with at most three notes, each on its own line starting with NIT:, CONCERN: or BLOCKER:, written to the agent. %s If the work is on track, answer only: Nothing to add.`, turn, strings.TrimSpace(transcript), s)
}

// maybeAdviseLocked starts a review after a turn when the run has an
// advisor and its cadence asks for one. A turn a person cancelled is
// not reviewed: they stopped the work on purpose.
func (sb *sandbox) maybeAdviseLocked(turn int, stopReason string) {
	spec := sb.run.Advisor
	a := &sb.adv
	if spec == nil || a.busy || stopReason == "cancelled" || turn == sb.ctx.compactTurn {
		return
	}
	if spec.Cadence == "end" && a.followUp[turn] {
		return
	}
	text := a.text.String()
	if strings.TrimSpace(text) == "" {
		return
	}
	a.text.Reset()
	a.last = ""
	a.busy = true
	s := *spec
	s.SessionID = sb.run.AdvisorSession
	prompt := reviewText(turn, text, spec.Strictness)
	// A fresh session on a run that is under way starts from a briefing:
	// after a handover, or when the advisor joins later.
	if s.SessionID == "" && turn > 1 {
		prompt = sb.briefingLocked() + "\n\n" + prompt
	}
	sb.run.AdvisorTokens += estimateTokens(prompt)
	sb.send(event.Command{Type: "advise", Turn: turn, Text: prompt, Advisor: &s})
}

// briefingLocked tells a fresh advisor session what it needs from before:
// the task, the agent's plan, and what it said already.
func (sb *sandbox) briefingLocked() string {
	var b strings.Builder
	b.WriteString("You are joining a run that is under way, in a fresh session. What came before, in brief:\n")
	if task := firstPrompt(sb.m.Store.EventsPath(sb.run.ID)); task != "" {
		if len(task) > maxTask {
			task = task[:maxTask] + "…"
		}
		b.WriteString("\n### The task, as the person first wrote it\n" + task + "\n")
	}
	if sb.run.Title != "" {
		b.WriteString("\n### The run's title\n" + sb.run.Title + "\n")
	}
	if len(sb.adv.plan) > 0 {
		b.WriteString("\n### The agent's latest plan\n" + strings.Join(sb.adv.plan, "\n") + "\n")
	}
	if len(sb.run.AdvisorSaid) > 0 {
		b.WriteString("\n### What you said in earlier reviews; do not repeat it\n- " + strings.Join(sb.run.AdvisorSaid, "\n- ") + "\n")
	}
	b.WriteString("\nRead the files for the current state of the work.")
	return b.String()
}

// firstPrompt is the first message a person sent in a run, from its log.
func firstPrompt(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	r := bufio.NewReader(f)
	for {
		line, err := r.ReadBytes('\n')
		if bytes.Contains(line, []byte(`"`+event.UserMessage+`"`)) {
			var e struct {
				Type string `json:"type"`
				Data struct {
					Text    string `json:"text"`
					Advisor bool   `json:"advisor"`
				} `json:"data"`
			}
			if json.Unmarshal(line, &e) == nil && e.Type == event.UserMessage && !e.Data.Advisor {
				return strings.TrimSpace(e.Data.Text)
			}
		}
		if err != nil {
			return ""
		}
	}
}

// handOverLocked ends the advisor's session after a review when it has
// filled up, so the next review starts a fresh one with a briefing.
func (sb *sandbox) handOverLocked(n event.Notes) {
	full, why := advisorFull(n.Usage, sb.run.AdvisorTokens)
	if !full || sb.run.AdvisorSession == "" {
		return
	}
	sb.recordLocked(event.New(event.ContextHandedOver, map[string]any{
		"role": "advisor", "session": sb.run.AdvisorSession, "reason": why,
	}))
	sb.run.AdvisorSession, sb.run.AdvisorTokens = "", 0
}

// advisorFull tells whether the advisor's session is full, and why: from
// the agent's report of its context (usage) where it gives one, else from
// the estimate of what the session was sent.
func advisorFull(usage json.RawMessage, estimate int) (bool, string) {
	var u struct {
		Used int64 `json:"used"`
		Size int64 `json:"size"`
	}
	_ = json.Unmarshal(usage, &u)
	if u.Size > 0 {
		return float64(u.Used) >= advisorFill*float64(u.Size), fmt.Sprintf("its context reached %d%% of the window", u.Used*100/u.Size)
	}
	return estimate >= advisorBudget, fmt.Sprintf("it was sent about %d tokens", estimate)
}

// adviseDoneLocked takes the advisor's notes. Concerns and blockers start
// a turn of their own, once per turn a person started; nits wait for the
// person's next message. It tells whether it started such a turn.
func (sb *sandbox) adviseDoneLocked(e event.Event) bool {
	a := &sb.adv
	a.busy = false
	if e.Type != event.AdvisorNotes {
		return false
	}
	var n event.Notes
	_ = json.Unmarshal(e.Data, &n)
	if n.SessionID != "" && n.SessionID != sb.run.AdvisorSession {
		sb.run.AdvisorSession = n.SessionID
	}
	for _, x := range n.Notes {
		sb.run.AdvisorSaid = append(sb.run.AdvisorSaid, strings.ToUpper(x.Severity)+": "+x.Text)
	}
	if len(sb.run.AdvisorSaid) > advisorSaid {
		sb.run.AdvisorSaid = sb.run.AdvisorSaid[len(sb.run.AdvisorSaid)-advisorSaid:]
	}
	sb.handOverLocked(n)
	var urgent []string
	for _, x := range n.Notes {
		if x.Severity == "nit" || sb.busy() || a.followUp[n.Turn] {
			sb.run.Nits = append(sb.run.Nits, x.Text)
			continue
		}
		urgent = append(urgent, strings.ToUpper(x.Severity)+": "+x.Text)
	}
	if len(sb.run.Nits) > 10 {
		sb.run.Nits = sb.run.Nits[len(sb.run.Nits)-10:]
	}
	_ = sb.m.Store.Save(sb.run)
	if len(urgent) == 0 {
		return false
	}
	o := a.base
	o.RunID, o.NewID, o.Images = sb.run.ID, "", nil
	o.Owner, o.FromAdvisor, o.SetAdvisor = n.Advisor, true, false
	o.Prompt = "Notes from " + n.Advisor + ", who reviewed your last turn. Weigh them and act on what holds up; say briefly if you disagree.\n\n" + strings.Join(urgent, "\n\n")
	m := sb.m
	go func() { _, _, _ = m.Prompt(context.Background(), o) }()
	return true
}

// withNits adds the advisor's waiting nits to a person's message to the
// agent. The person's message in the log stays as they wrote it.
func (sb *sandbox) withNitsLocked(text string) string {
	if len(sb.run.Nits) == 0 {
		return text
	}
	nits := slices.Clone(sb.run.Nits)
	sb.run.Nits = nil
	return text + "\n\n---\nSmaller notes from the advisor on earlier work, for when it fits:\n- " + strings.Join(nits, "\n- ")
}
