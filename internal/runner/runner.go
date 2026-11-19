// Package runner is the part of Factory that lives inside a sandbox. It
// starts the agent, speaks ACP with it, and translates in both directions:
// commands from the host on stdin, Factory events to the host on stdout.
package runner

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"

	"factory/internal/acp"
	"factory/internal/event"
)

type emitter struct {
	mu  sync.Mutex
	enc *json.Encoder
}

func (e *emitter) emit(typ string, data any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	_ = e.enc.Encode(event.New(typ, data))
}

// Run serves one sandbox lifetime: a start command, then any number of
// prompts, until close or end of input.
func Run(ctx context.Context, in io.Reader, out, errw io.Writer) error {
	em := &emitter{enc: json.NewEncoder(out)}

	cmds := make(chan event.Command)
	go func() {
		defer close(cmds)
		br := bufio.NewReaderSize(in, 1<<20)
		for {
			line, err := br.ReadBytes('\n')
			if len(strings.TrimSpace(string(line))) > 0 {
				var c event.Command
				if json.Unmarshal(line, &c) == nil {
					cmds <- c
				}
			}
			if err != nil {
				return
			}
		}
	}()

	start, ok := <-cmds
	if !ok || start.Type != "start" {
		return fmt.Errorf("runner: expected start command first")
	}
	if len(start.Agent) == 0 {
		start.Agent = []string{"claude-agent-acp"}
	}
	if start.Cwd == "" {
		start.Cwd = "/work"
	}

	client, err := acp.Start(ctx, start.Agent, errw)
	if err != nil {
		return err
	}
	defer client.Close()

	// While an existing session loads, the agent replays its history. Those
	// events are already in the run's log, so they are dropped here.
	var replaying atomic.Bool
	client.OnNotify = func(method string, params json.RawMessage) {
		if method != "session/update" || replaying.Load() {
			return
		}
		for _, ev := range translate(params) {
			em.emit(ev.Type, ev.Data)
		}
	}
	client.OnRequest = func(method string, params json.RawMessage) (any, *acp.RPCError) {
		if method != "session/request_permission" {
			return nil, &acp.RPCError{Code: -32601, Message: "not supported by factory runner"}
		}
		// The sandbox is the security boundary, so permissions are granted
		// inside it. The request is still reported so a caller can see it.
		var req struct {
			Options []struct {
				OptionID string `json:"optionId"`
				Kind     string `json:"kind"`
				Name     string `json:"name"`
			} `json:"options"`
			ToolCall json.RawMessage `json:"toolCall"`
		}
		_ = json.Unmarshal(params, &req)
		chosen := ""
		for _, o := range req.Options {
			if strings.HasPrefix(o.Kind, "allow") {
				chosen = o.OptionID
				break
			}
		}
		if chosen == "" && len(req.Options) > 0 {
			chosen = req.Options[0].OptionID
		}
		em.emit(event.PermissionAsked, map[string]any{"tool": req.ToolCall, "decision": chosen, "decidedBy": "sandbox-policy"})
		return map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": chosen}}, nil
	}

	var init struct {
		AgentInfo struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"agentInfo"`
	}
	if err := client.Call(ctx, "initialize", map[string]any{
		"protocolVersion": 1,
		"clientCapabilities": map[string]any{
			"fs":       map[string]bool{"readTextFile": false, "writeTextFile": false},
			"terminal": false,
		},
	}, &init); err != nil {
		return fmt.Errorf("initialize: %w", err)
	}

	sessionID := start.SessionID
	resumed := sessionID != ""
	if resumed {
		replaying.Store(true)
		err = client.Call(ctx, "session/load", map[string]any{"sessionId": sessionID, "cwd": start.Cwd, "mcpServers": []any{}}, nil)
		replaying.Store(false)
		if err != nil {
			return fmt.Errorf("session/load: %w", err)
		}
	} else {
		var created struct {
			SessionID string `json:"sessionId"`
		}
		if err := client.Call(ctx, "session/new", map[string]any{"cwd": start.Cwd, "mcpServers": []any{}}, &created); err != nil {
			return fmt.Errorf("session/new: %w", err)
		}
		sessionID = created.SessionID
	}
	em.emit(event.SessionStarted, map[string]any{
		"sessionId": sessionID, "resumed": resumed,
		"agent": map[string]string{"name": init.AgentInfo.Name, "version": init.AgentInfo.Version},
	})

	for cmd := range cmds {
		switch cmd.Type {
		case "close":
			return nil
		case "prompt":
			type outcome struct {
				result json.RawMessage
				err    error
			}
			done := make(chan outcome, 1)
			// The prompt is written before the next command is read, so a
			// cancel that follows it can never overtake it.
			pending, err := client.Begin("session/prompt", map[string]any{
				"sessionId": sessionID,
				"prompt":    []map[string]string{{"type": "text", "text": cmd.Text}},
			})
			if err != nil {
				em.emit(event.TurnFailed, map[string]string{"message": err.Error()})
				continue
			}
			go func() {
				var res json.RawMessage
				err := pending.Wait(ctx, &res)
				done <- outcome{res, err}
			}()
			closing := false
			for waiting := true; waiting; {
				select {
				case o := <-done:
					waiting = false
					if o.err != nil {
						em.emit(event.TurnFailed, map[string]string{"message": o.err.Error()})
					} else {
						em.emit(event.TurnCompleted, o.result)
					}
				case c, open := <-cmds:
					if !open || c.Type == "cancel" || c.Type == "close" {
						_ = client.Notify("session/cancel", map[string]string{"sessionId": sessionID})
						if !open || c.Type == "close" {
							closing = true
						}
						if !open {
							cmds = nil // keep waiting for the prompt to settle
						}
					}
				}
			}
			if closing {
				return nil
			}
		}
	}
	return nil
}
