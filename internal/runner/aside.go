package runner

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"time"

	"factory/internal/acp"
	"factory/internal/event"
)

// asides answers people's questions about lines of the code in sessions
// that only read, one per thread, beside the worker and without
// interrupting it. Questions are answered one after the other; the
// sessions last as long as the sandbox.
type asides struct {
	ctx    context.Context
	em     *emitter
	errw   io.Writer
	cwd    string
	agent  []string
	agents *pidSet

	mu       sync.Mutex
	client   *acp.Client
	sessions map[string]string // thread to session
	text     strings.Builder
	usage    json.RawMessage
}

// maxAnswer caps an answer in the log.
const maxAnswer = 16000

// asideInstructions are the system prompt of an aside's session.
const asideInstructions = `You answer a person's questions about the code in the current directory. A coding agent works here at the same time, for the same person, and may change files while you read them. You only read: you cannot change files or run commands. Answer briefly and concretely: a few sentences or a short list, with path:line references where they help. When the answer is a change to the code, say what you would change and where; the person can hand that to the agent.`

func (a *asides) close() {
	if a.client != nil {
		a.client.Close()
		a.client = nil
	}
	a.sessions = nil
}

// ask answers one question and reports the answer.
func (a *asides) ask(c event.Command) {
	q := c.Aside
	if q == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	failed := func(err error) {
		a.em.emit(event.AsideFailed, event.AsideAnswer{ID: q.ID, Thread: q.Thread, Message: err.Error()})
	}
	if a.client == nil {
		client, err := readerClient(a.ctx, a.agent, a.errw, a.agents, &a.text, &a.usage)
		if err != nil {
			failed(err)
			return
		}
		a.client, a.sessions = client, map[string]string{}
	}
	text := c.Text
	id := a.sessions[q.Thread]
	if id == "" {
		var err error
		if id, err = readerSession(a.ctx, a.client, a.cwd, asideInstructions, c.Config, ""); err != nil {
			failed(err)
			return
		}
		a.sessions[q.Thread] = id
		if c.Preface != "" {
			text = c.Preface + "\n\n---\n\n" + text
		}
	}
	a.text.Reset()
	a.usage = nil
	// A question that hangs must not keep the sandbox awake for ever.
	ctx, cancel := context.WithTimeout(a.ctx, 10*time.Minute)
	defer cancel()
	if err := a.client.Call(ctx, "session/prompt", map[string]any{
		"sessionId": id,
		"prompt":    []map[string]string{{"type": "text", "text": text}},
	}, nil); err != nil {
		failed(err)
		a.close()
		return
	}
	answer := strings.TrimSpace(a.text.String())
	if len(answer) > maxAnswer {
		answer = answer[:maxAnswer] + "…"
	}
	a.em.emit(event.AsideAnswered, event.AsideAnswer{ID: q.ID, Thread: q.Thread, Text: answer, Usage: a.usage})
}
