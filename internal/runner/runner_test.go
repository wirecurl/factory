package runner

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"factory/internal/event"
)

// TestMain lets the test binary double as an ACP agent: started with
// FACTORY_TEST_ROLE=agent it answers the protocol and never runs the tests.
func TestMain(m *testing.M) {
	if os.Getenv("FACTORY_TEST_ROLE") == "agent" {
		fakeAgent()
		return
	}
	os.Exit(m.Run())
}

// fakeAgent implements just enough of ACP: handshake, new and loaded
// sessions, and a prompt that streams text, asks for a permission, and once
// that is granted reports a tool call and finishes. A prompt of "hang" waits
// for session/cancel.
func fakeAgent() {
	in := bufio.NewReader(os.Stdin)
	send := func(v any) {
		b, _ := json.Marshal(v)
		fmt.Println(string(b))
	}
	notify := func(update string) {
		send(map[string]any{"jsonrpc": "2.0", "method": "session/update",
			"params": json.RawMessage(`{"sessionId":"s1","update":` + update + `}`)})
	}
	const permissionID = 900
	var promptID json.RawMessage
	for {
		line, err := in.ReadBytes('\n')
		if err != nil {
			return
		}
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Prompt []struct {
					Text string `json:"text"`
				} `json:"prompt"`
			} `json:"params"`
			Result struct {
				Outcome struct {
					OptionID string `json:"optionId"`
				} `json:"outcome"`
			} `json:"result"`
		}
		if json.Unmarshal(line, &m) != nil {
			continue
		}
		reply := func(id json.RawMessage, result string) {
			send(map[string]any{"jsonrpc": "2.0", "id": id, "result": json.RawMessage(result)})
		}
		switch {
		case m.Method == "initialize":
			reply(m.ID, `{"protocolVersion":1,"agentInfo":{"name":"fake-agent","version":"1.2.3"}}`)
		case m.Method == "session/new":
			reply(m.ID, `{"sessionId":"s1"}`)
		case m.Method == "session/load":
			notify(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"old history"}}`)
			reply(m.ID, `{}`)
		case m.Method == "session/prompt":
			promptID = m.ID
			if m.Params.Prompt[0].Text == "hang" {
				continue
			}
			notify(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"working"}}`)
			send(map[string]any{"jsonrpc": "2.0", "id": permissionID, "method": "session/request_permission",
				"params": json.RawMessage(`{"options":[{"optionId":"no","kind":"reject_once"},{"optionId":"yes","kind":"allow_once"}],"toolCall":{"toolCallId":"t1"}}`)})
		case m.Method == "" && string(m.ID) == fmt.Sprint(permissionID):
			if m.Result.Outcome.OptionID != "yes" {
				send(map[string]any{"jsonrpc": "2.0", "id": promptID, "error": map[string]any{"code": 1, "message": "permission was not granted"}})
				continue
			}
			notify(`{"sessionUpdate":"tool_call","toolCallId":"t1","title":"Write a.txt","kind":"edit","status":"completed"}`)
			reply(promptID, `{"stopReason":"end_turn"}`)
		case m.Method == "session/cancel":
			reply(promptID, `{"stopReason":"cancelled"}`)
		}
	}
}

// session drives a runner backed by the fake agent the way the host does:
// one command at a time, reading events as they arrive.
type session struct {
	t      *testing.T
	in     *io.PipeWriter
	events chan event.Event
	result chan error
	seen   []event.Event
}

func startSession(t *testing.T, start event.Command) *session {
	t.Helper()
	t.Setenv("FACTORY_TEST_ROLE", "agent")
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	s := &session{t: t, in: inW, events: make(chan event.Event, 64), result: make(chan error, 1)}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	go func() {
		s.result <- Run(ctx, inR, outW, io.Discard)
		outW.Close()
	}()
	go func() {
		sc := bufio.NewScanner(outR)
		for sc.Scan() {
			var e event.Event
			if json.Unmarshal(sc.Bytes(), &e) == nil {
				s.events <- e
			}
		}
		close(s.events)
	}()
	start.Type, start.Agent = "start", []string{os.Args[0]}
	s.send(start)
	return s
}

func (s *session) send(c event.Command) {
	s.t.Helper()
	b, _ := json.Marshal(c)
	if _, err := s.in.Write(append(b, '\n')); err != nil {
		s.t.Fatalf("send %s: %v", c.Type, err)
	}
}

// until reads events up to and including the first of the given type.
func (s *session) until(typ string) event.Event {
	s.t.Helper()
	for {
		select {
		case e, ok := <-s.events:
			if !ok {
				s.t.Fatalf("runner ended before %s; saw %s", typ, types(s.seen))
			}
			s.seen = append(s.seen, e)
			if e.Type == typ {
				return e
			}
		case <-time.After(5 * time.Second):
			s.t.Fatalf("timed out waiting for %s; saw %s", typ, types(s.seen))
		}
	}
}

// close ends the session and returns every event it produced.
func (s *session) close() []event.Event {
	s.t.Helper()
	s.send(event.Command{Type: "close"})
	s.in.Close()
	for e := range s.events {
		s.seen = append(s.seen, e)
	}
	if err := <-s.result; err != nil {
		s.t.Fatalf("runner: %v", err)
	}
	return s.seen
}

func types(evs []event.Event) string {
	var ts []string
	for _, e := range evs {
		ts = append(ts, e.Type)
	}
	return strings.Join(ts, " ")
}

func TestRunnerDrivesATurn(t *testing.T) {
	s := startSession(t, event.Command{Cwd: "/tmp"})
	s.send(event.Command{Type: "prompt", Text: "do it"})
	s.until(event.TurnCompleted)
	evs := s.close()

	want := strings.Join([]string{event.SessionStarted, event.MessageDelta, event.PermissionAsked, event.ToolStarted, event.TurnCompleted}, " ")
	if got := types(evs); got != want {
		t.Fatalf("events = %s\nwant     %s", got, want)
	}
	if d := string(evs[0].Data); !strings.Contains(d, `"sessionId":"s1"`) || !strings.Contains(d, `"resumed":false`) || !strings.Contains(d, `"version":"1.2.3"`) {
		t.Errorf("session.started = %s", d)
	}
	if d := string(evs[2].Data); !strings.Contains(d, `"decision":"yes"`) || !strings.Contains(d, "sandbox-policy") {
		t.Errorf("permission event = %s", d)
	}
	if d := string(evs[4].Data); !strings.Contains(d, "end_turn") {
		t.Errorf("turn.completed = %s", d)
	}
}

func TestRunnerResumesWithoutReplayingHistory(t *testing.T) {
	s := startSession(t, event.Command{SessionID: "s1", Cwd: "/tmp"})
	started := s.until(event.SessionStarted)
	evs := s.close()
	if got := types(evs); got != event.SessionStarted {
		t.Fatalf("events = %s; history replayed by the agent must not be emitted again", got)
	}
	if !strings.Contains(string(started.Data), `"resumed":true`) {
		t.Errorf("session.started = %s", started.Data)
	}
}

func TestRunnerServesSeveralTurns(t *testing.T) {
	s := startSession(t, event.Command{Cwd: "/tmp"})
	for _, text := range []string{"one", "two"} {
		s.send(event.Command{Type: "prompt", Text: text})
		s.until(event.TurnCompleted)
	}
	if n := strings.Count(types(s.close()), event.TurnCompleted); n != 2 {
		t.Fatalf("completed %d turns, want 2", n)
	}
}

func TestRunnerCancelsATurn(t *testing.T) {
	s := startSession(t, event.Command{Cwd: "/tmp"})
	s.until(event.SessionStarted)
	s.send(event.Command{Type: "prompt", Text: "hang"})
	s.send(event.Command{Type: "cancel"})
	done := s.until(event.TurnCompleted)
	if !strings.Contains(string(done.Data), "cancelled") {
		t.Fatalf("cancelled turn ended with %s", done.Data)
	}
	s.close()
}

// Closing while a turn runs cancels the turn instead of abandoning it.
func TestRunnerCloseDuringATurnCancelsIt(t *testing.T) {
	s := startSession(t, event.Command{Cwd: "/tmp"})
	s.until(event.SessionStarted)
	s.send(event.Command{Type: "prompt", Text: "hang"})
	evs := s.close()
	if last := evs[len(evs)-1]; last.Type != event.TurnCompleted || !strings.Contains(string(last.Data), "cancelled") {
		t.Fatalf("after close the last event is %s %s", last.Type, last.Data)
	}
}

func TestRunnerRequiresStartFirst(t *testing.T) {
	err := Run(context.Background(), strings.NewReader(`{"type":"prompt","text":"x"}`+"\n"), io.Discard, io.Discard)
	if err == nil {
		t.Fatal("a prompt before start was accepted")
	}
}
