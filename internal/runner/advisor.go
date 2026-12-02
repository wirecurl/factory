package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync"
	"time"

	"factory/internal/acp"
	"factory/internal/event"
)

// advisor is the second agent session in the sandbox: it reads along and
// gives notes, and may only read. It starts at its first review and stays
// for the sandbox's life, or until the host hands its context over to a
// fresh session.
type advisor struct {
	ctx  context.Context
	em   *emitter
	errw io.Writer
	cwd  string
	// agents collects the advisor's agent process too.
	agents *pidSet

	mu      sync.Mutex // one review at a time
	client  *acp.Client
	id      string
	profile string
	text    strings.Builder
	usage   json.RawMessage
}

// The tools of the advisor and the asides: reading, nothing else. The
// runner turns down any permission they ask for besides.
var advisorTools = []string{"Read", "Glob", "Grep"}

func (a *advisor) close() {
	if a.client != nil {
		a.client.Close()
		a.client = nil
	}
}

func (a *advisor) start(spec *event.Advisor) error {
	client, err := readerClient(a.ctx, spec.Agent, a.errw, a.agents, &a.text, &a.usage)
	if err != nil {
		return err
	}
	id, err := readerSession(a.ctx, client, a.cwd, spec.Instructions, spec.Config, spec.SessionID)
	if err != nil {
		client.Close()
		return err
	}
	a.client, a.id, a.profile = client, id, spec.Profile
	return nil
}

// readerClient starts an agent for a session that may only read, as the
// advisor's and the asides' are: what it says goes into text, its report
// of its context into usage, and it is refused any permission it asks for.
func readerClient(ctx context.Context, agent []string, errw io.Writer, agents *pidSet, text *strings.Builder, usage *json.RawMessage) (*acp.Client, error) {
	if len(agent) == 0 {
		agent = []string{"claude-agent-acp"}
	}
	client, err := acp.Start(ctx, agent, errw)
	if err != nil {
		return nil, err
	}
	if agents != nil {
		agents.add(client.Pid())
	}
	client.OnNotify = func(method string, params json.RawMessage) {
		if method != "session/update" {
			return
		}
		for _, ev := range translate(params) {
			switch ev.Type {
			case event.MessageDelta:
				var t event.Text
				_ = json.Unmarshal(ev.Data, &t)
				text.WriteString(t.Text)
			case event.Usage:
				*usage = ev.Data
			}
		}
	}
	client.OnRequest = func(_ context.Context, method string, params json.RawMessage) (any, *acp.RPCError) {
		if method == "session/request_permission" {
			var req struct {
				Options []struct {
					OptionID string `json:"optionId"`
					Kind     string `json:"kind"`
				} `json:"options"`
			}
			_ = json.Unmarshal(params, &req)
			for _, o := range req.Options {
				if strings.HasPrefix(o.Kind, "reject") {
					return map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": o.OptionID}}, nil
				}
			}
			return map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}, nil
		}
		if method == "elicitation/create" {
			return map[string]any{"action": "decline"}, nil
		}
		return nil, &acp.RPCError{Code: -32601, Message: "not supported for a session that only reads"}
	}
	if err := client.Call(ctx, "initialize", map[string]any{
		"protocolVersion":    1,
		"clientCapabilities": map[string]any{"fs": map[string]bool{"readTextFile": false, "writeTextFile": false}, "terminal": false},
	}, nil); err != nil {
		client.Close()
		return nil, fmt.Errorf("initialize: %w", err)
	}
	return client, nil
}

// readerSession opens a session that may only read, or continues
// sessionID: instructions become its system prompt, and config its options
// but the mode, as its tools decide what it may do.
func readerSession(ctx context.Context, client *acp.Client, cwd, instructions string, config map[string]string, sessionID string) (string, error) {
	meta := map[string]any{
		"systemPrompt": map[string]any{"type": "preset", "preset": "claude_code", "append": instructions},
		"claudeCode":   map[string]any{"options": map[string]any{"tools": advisorTools, "allowDangerouslySkipPermissions": false}},
	}
	params := map[string]any{"cwd": cwd, "mcpServers": []any{}, "_meta": meta}
	var opened struct {
		SessionID string `json:"sessionId"`
	}
	var err error
	if sessionID != "" {
		params["sessionId"] = sessionID
		// Its replayed history is of no use here; the text is reset before
		// each prompt.
		err = client.Call(ctx, "session/load", params, &opened)
		opened.SessionID = sessionID
	}
	if sessionID == "" || err != nil {
		delete(params, "sessionId")
		if err = client.Call(ctx, "session/new", params, &opened); err != nil {
			return "", fmt.Errorf("session/new: %w", err)
		}
	}
	for _, id := range configOrder(config) {
		if id == "mode" {
			continue
		}
		_ = client.Call(ctx, "session/set_config_option", map[string]any{"sessionId": opened.SessionID, "configId": id, "value": config[id]}, nil)
	}
	return opened.SessionID, nil
}

// review gives the advisor what happened and reports its notes.
func (a *advisor) review(c event.Command) {
	a.mu.Lock()
	defer a.mu.Unlock()
	spec := c.Advisor
	if spec == nil {
		return
	}
	a.em.emit(event.AdvisorStarted, map[string]any{"turn": c.Turn, "advisor": spec.Name})
	// Another advisor now, or the host handed the session over: its
	// context filled up, and the next review starts a fresh one.
	if a.client != nil && (a.profile != spec.Profile || spec.SessionID != a.id) {
		a.close()
	}
	if a.client == nil {
		if err := a.start(spec); err != nil {
			a.em.emit(event.AdvisorFailed, map[string]any{"turn": c.Turn, "message": err.Error()})
			return
		}
	}
	a.text.Reset()
	a.usage = nil
	// A review that hangs must not keep the sandbox awake for ever.
	ctx, cancel := context.WithTimeout(a.ctx, 10*time.Minute)
	defer cancel()
	if err := a.client.Call(ctx, "session/prompt", map[string]any{
		"sessionId": a.id,
		"prompt":    []map[string]string{{"type": "text", "text": c.Text}},
	}, nil); err != nil {
		a.em.emit(event.AdvisorFailed, map[string]any{"turn": c.Turn, "message": err.Error()})
		a.close()
		return
	}
	answer := a.text.String()
	if len(answer) > 8000 {
		answer = answer[:8000] + "…"
	}
	a.em.emit(event.AdvisorNotes, event.Notes{Turn: c.Turn, Notes: ParseNotes(answer), Advisor: spec.Name, SessionID: a.id, Usage: a.usage, Text: strings.TrimSpace(answer)})
}

var noteStart = regexp.MustCompile(`(?i)^\s*(?:[-*]\s*)?\**\s*(nit|concern|blocker)\s*\**\s*[:–—-]\s*\**\s*(.*)$`)

// maxNotes keeps a round short, as the advisor is told.
const maxNotes = 5

// ParseNotes reads notes from the advisor's answer: lines that start with
// NIT:, CONCERN: or BLOCKER:, each with the lines after it. Anything else,
// such as "Nothing to add", gives no notes.
func ParseNotes(text string) []event.Note {
	notes := []event.Note{}
	var cur *event.Note
	for _, line := range strings.Split(text, "\n") {
		if m := noteStart.FindStringSubmatch(line); m != nil {
			if len(notes) == maxNotes {
				break
			}
			notes = append(notes, event.Note{Severity: strings.ToLower(m[1]), Text: strings.TrimSpace(m[2])})
			cur = &notes[len(notes)-1]
			continue
		}
		if cur != nil {
			cur.Text += "\n" + line
		}
	}
	for i := range notes {
		notes[i].Text = strings.TrimSpace(notes[i].Text)
	}
	return notes
}
