// Package event defines Factory's own event schema. Callers program against
// these events, never against the agent protocol behind them.
package event

import (
	"encoding/json"
	"time"
)

// Event types. The runner produces the agent, tool and turn events;
// the host produces the run events and assigns Seq.
const (
	RunCreated      = "run.created"
	SandboxStarted  = "sandbox.started"
	SandboxStopped  = "sandbox.stopped"
	TurnStarted     = "turn.started"
	UserMessage     = "user.message"
	SessionStarted  = "session.started"
	MessageDelta    = "agent.message.delta"
	ThoughtDelta    = "agent.thought.delta"
	ToolStarted     = "tool.started"
	ToolUpdated     = "tool.updated"
	Plan            = "agent.plan"
	SessionInfo     = "session.info"
	Usage           = "usage"
	Limits          = "limits"
	PermissionAsked = "permission.requested"
	TurnCompleted   = "turn.completed"
	TurnFailed      = "turn.failed"
	Unknown         = "agent.unknown"
)

// Event is one entry in a run's append-only log. Seq is gapless per run and
// continues across containers, so a client can resume from any position.
type Event struct {
	Seq  int64           `json:"seq"`
	Time time.Time       `json:"time"`
	Run  string          `json:"run,omitempty"`
	Type string          `json:"type"`
	Data json.RawMessage `json:"data,omitempty"`
}

// New builds an event without Seq and Run; the host fills those in.
func New(typ string, data any) Event {
	e := Event{Time: time.Now().UTC(), Type: typ}
	if data != nil {
		if raw, ok := data.(json.RawMessage); ok {
			e.Data = raw
		} else if b, err := json.Marshal(data); err == nil {
			e.Data = b
		}
	}
	return e
}

// Text is the payload of message and thought deltas.
type Text struct {
	Text string `json:"text"`
}

// Diff is one file change reported by a tool.
type Diff struct {
	Path    string  `json:"path"`
	OldText *string `json:"oldText"`
	NewText string  `json:"newText"`
}

// Tool is the payload of tool.started and tool.updated. Updates carry only
// the fields that changed.
type Tool struct {
	ID     string          `json:"id"`
	Title  string          `json:"title,omitempty"`
	Kind   string          `json:"kind,omitempty"`
	Status string          `json:"status,omitempty"`
	Diffs  []Diff          `json:"diffs,omitempty"`
	Output []string        `json:"output,omitempty"`
	Input  json.RawMessage `json:"input,omitempty"`
}

// Command is what the host sends to the runner on stdin, one JSON per line.
type Command struct {
	Type      string   `json:"type"` // start, prompt, cancel, close
	SessionID string   `json:"sessionId,omitempty"`
	Cwd       string   `json:"cwd,omitempty"`
	Agent     []string `json:"agent,omitempty"`
	Text      string   `json:"text,omitempty"`
}
