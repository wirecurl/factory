package runner

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"factory/internal/event"
	"factory/internal/inspect"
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

// fakeAgent implements just enough of ACP. It notes the MCP servers each
// session gets in the file FAKE_MCP_LOG names, and with FAKE_NO_HTTP_MCP=1
// takes none over HTTP. Prompts select the behaviour:
//
//	do it     streams text, asks for a permission, and once granted reports a tool call
//	ask       asks a question through a form and repeats the answer
//	withdraw  asks for a permission and withdraws the request again
//	hang      waits for session/cancel
//	slow      finishes on its own after a moment
//
// With FAKE_STEERING=1 it accepts a prompt while another runs: the earlier
// one ends and the new one carries on. Without it, a prompt that overlaps
// another is reported as "overlap".
func fakeAgent() {
	var writeMu sync.Mutex
	send := func(v any) {
		b, _ := json.Marshal(v)
		writeMu.Lock()
		fmt.Println(string(b))
		writeMu.Unlock()
	}
	notify := func(update string) {
		send(map[string]any{"jsonrpc": "2.0", "method": "session/update",
			"params": json.RawMessage(`{"sessionId":"s1","update":` + update + `}`)})
	}
	reply := func(id json.RawMessage, result string) {
		send(map[string]any{"jsonrpc": "2.0", "id": id, "result": json.RawMessage(result)})
	}
	steering := os.Getenv("FAKE_STEERING") == "1"

	var mu sync.Mutex // guards the state below; the timer of "slow" shares it
	config := map[string]string{"model": "a", "effort": "low"}
	var promptID json.RawMessage // the prompt in progress, if any
	var promptN int              // bumps with every prompt, so a stale timer does nothing
	nextID := 900
	asked := map[string]string{} // request id to the prompt behaviour that sent it
	options := func() string {
		return fmt.Sprintf(`[{"id":"model","name":"Model","category":"model","type":"select","currentValue":%q,"options":[{"value":"a","name":"A"},{"group":"more","name":"More","options":[{"value":"b","name":"B"}]}]},`+
			`{"id":"effort","name":"Effort","category":"thought_level","type":"select","currentValue":%q,"options":[{"value":"low","name":"Low"},{"value":"high","name":"High"}]}]`,
			config["model"], config["effort"])
	}
	finish := func(stop string) {
		if promptID != nil {
			reply(promptID, `{"stopReason":"`+stop+`"}`)
			promptID = nil
		}
	}

	in := bufio.NewReader(os.Stdin)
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
				ConfigID   string          `json:"configId"`
				Value      string          `json:"value"`
				MCPServers json.RawMessage `json:"mcpServers"`
			} `json:"params"`
			Result struct {
				Outcome struct {
					Outcome  string `json:"outcome"`
					OptionID string `json:"optionId"`
				} `json:"outcome"`
				Action  string            `json:"action"`
				Content map[string]string `json:"content"`
			} `json:"result"`
		}
		if json.Unmarshal(line, &m) != nil {
			continue
		}
		mu.Lock()
		if p := os.Getenv("FAKE_MCP_LOG"); p != "" && (m.Method == "session/new" || m.Method == "session/load") {
			if f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
				fmt.Fprintf(f, "%s %s\n", m.Method, m.Params.MCPServers)
				f.Close()
			}
		}
		switch {
		case m.Method == "initialize":
			reply(m.ID, fmt.Sprintf(`{"protocolVersion":1,"agentInfo":{"name":"fake-agent","version":"1.2.3"},"agentCapabilities":{"mcpCapabilities":{"http":%v},"_meta":{"claudeCode":{"promptQueueing":%v}}}}`,
				os.Getenv("FAKE_NO_HTTP_MCP") == "", steering))
		case m.Method == "session/new":
			reply(m.ID, `{"sessionId":"s1","configOptions":`+options()+`}`)
			notify(`{"sessionUpdate":"available_commands_update","availableCommands":[{"name":"review","description":"Review the changes","input":{"hint":"what to review"}}]}`)
		case m.Method == "session/load":
			notify(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"old history"}}`)
			reply(m.ID, `{"configOptions":`+options()+`}`)
		case m.Method == "session/set_config_option" && m.Params.Value == "bad":
			send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32602, "message": "no such value"}})
		case m.Method == "session/set_config_option" && config[m.Params.ConfigID] == "":
			send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32602, "message": "Invalid params: Unknown config option: " + m.Params.ConfigID}})
		case m.Method == "session/set_config_option":
			config[m.Params.ConfigID] = m.Params.Value
			reply(m.ID, `{"configOptions":`+options()+`}`)
		case m.Method == "session/prompt":
			text := m.Params.Prompt[0].Text
			if promptID != nil {
				if !steering {
					notify(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"overlap"}}`)
				}
				finish("end_turn")
			}
			promptID = m.ID
			promptN++
			switch text {
			case "limited":
				send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32603,
					"message": "You've hit your 5-hour limit", "data": map[string]string{"errorKind": "rate_limit"}}})
				promptID = nil
			case "review":
				notify(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Looked at it.\n- **CONCERN:** the tests were not run\n  after the change.\nNIT: rename x"}}`)
				finish("end_turn")
			case "count":
				// How many prompts this agent process has had: a fresh
				// session runs in a fresh process.
				notify(fmt.Sprintf(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"prompts %d"}}`, promptN))
				finish("end_turn")
			case "hang":
			case "slow":
				n := promptN
				go func() {
					time.Sleep(200 * time.Millisecond)
					mu.Lock()
					defer mu.Unlock()
					if promptN == n {
						finish("end_turn")
					}
				}()
			case "do it", "withdraw":
				nextID++
				asked[fmt.Sprint(nextID)] = text
				notify(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"working"}}`)
				send(map[string]any{"jsonrpc": "2.0", "id": nextID, "method": "session/request_permission",
					"params": json.RawMessage(`{"options":[{"optionId":"no","name":"No","kind":"reject_once"},{"optionId":"yes","name":"Yes","kind":"allow_once"}],"toolCall":{"toolCallId":"t1","title":"Write a.txt","kind":"edit","rawInput":{"file_path":"a.txt"}}}`)})
				if text == "withdraw" {
					send(map[string]any{"jsonrpc": "2.0", "method": "$/cancel_request", "params": map[string]any{"requestId": nextID}})
				}
			case "ask":
				nextID++
				asked[fmt.Sprint(nextID)] = text
				send(map[string]any{"jsonrpc": "2.0", "id": nextID, "method": "elicitation/create",
					"params": json.RawMessage(`{"mode":"form","toolCallId":"t2","message":"Which color?","requestedSchema":{"type":"object","properties":{"question_0":{"type":"string","oneOf":[{"const":"Red"},{"const":"Blue"}]}}}}`)})
			default:
				notify(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"echo: ` + text + `"}}`)
				finish("end_turn")
			}
		case m.Method == "" && asked[string(m.ID)] != "":
			what := asked[string(m.ID)]
			delete(asked, string(m.ID))
			switch {
			case what == "withdraw":
				finish("end_turn")
			case what == "ask" && m.Result.Action == "accept":
				notify(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"answer: ` + m.Result.Content["question_0"] + `"}}`)
				finish("end_turn")
			case what == "ask":
				notify(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"no answer: ` + m.Result.Action + `"}}`)
				finish("end_turn")
			case m.Result.Outcome.Outcome == "cancelled":
				// the turn is being cancelled; session/cancel follows
			case m.Result.Outcome.OptionID == "yes":
				notify(`{"sessionUpdate":"tool_call","toolCallId":"t1","title":"Write a.txt","kind":"edit","status":"completed"}`)
				finish("end_turn")
			default:
				send(map[string]any{"jsonrpc": "2.0", "id": promptID, "error": map[string]any{"code": 1, "message": "permission was not granted"}})
				promptID = nil
			}
		case m.Method == "session/cancel":
			finish("cancelled")
		}
		mu.Unlock()
	}
}

// harness drives a runner backed by the fake agent the way the host does:
// one command at a time, reading events as they arrive.
type harness struct {
	t      *testing.T
	in     *io.PipeWriter
	events chan event.Event
	result chan error
	seen   []event.Event
}

func startSession(t *testing.T, start event.Command) *harness {
	t.Helper()
	t.Setenv("FACTORY_TEST_ROLE", "agent")
	t.Setenv("HOME", t.TempDir())
	if start.Cwd == "" {
		start.Cwd = t.TempDir()
	}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	s := &harness{t: t, in: inW, events: make(chan event.Event, 64), result: make(chan error, 1)}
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

func (s *harness) send(c event.Command) {
	s.t.Helper()
	b, _ := json.Marshal(c)
	if _, err := s.in.Write(append(b, '\n')); err != nil {
		s.t.Fatalf("send %s: %v", c.Type, err)
	}
}

// until reads events up to and including the first of the given type.
func (s *harness) until(typ string) event.Event {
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
func (s *harness) close() []event.Event {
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

// inOrder reports whether want appears in evs in this order, with other
// events in between allowed.
func inOrder(evs []event.Event, want ...string) bool {
	i := 0
	for _, e := range evs {
		if i < len(want) && e.Type == want[i] {
			i++
		}
	}
	return i == len(want)
}

func TestRunnerDrivesATurn(t *testing.T) {
	s := startSession(t, event.Command{})
	s.send(event.Command{Type: "prompt", Text: "do it", Turn: 1})
	asked := s.until(event.PermissionAsked)
	var p event.Permission
	_ = json.Unmarshal(asked.Data, &p)
	if p.ID == "" || p.Tool.ID != "t1" || p.Tool.Title != "Write a.txt" || len(p.Options) != 2 || p.Options[1].ID != "yes" {
		t.Fatalf("permission.requested = %s", asked.Data)
	}
	s.send(event.Command{Type: "answer", RequestID: p.ID, Answer: &event.Answer{OptionID: "yes"}, By: "ada"})
	done := s.until(event.TurnCompleted)
	evs := s.close()

	if !inOrder(evs, event.SessionStarted, event.MessageDelta, event.PermissionAsked, event.RequestResolved, event.ToolStarted, event.TurnCompleted) {
		t.Fatalf("events = %s", types(evs))
	}
	for _, e := range evs {
		switch e.Type {
		case event.SessionStarted:
			if d := string(e.Data); !strings.Contains(d, `"sessionId":"s1"`) || !strings.Contains(d, `"resumed":false`) || !strings.Contains(d, `"version":"1.2.3"`) {
				t.Errorf("session.started = %s", d)
			}
		case event.RequestResolved:
			if d := string(e.Data); !strings.Contains(d, `"outcome":"answered"`) || !strings.Contains(d, `"by":"ada"`) || !strings.Contains(d, `"optionId":"yes"`) {
				t.Errorf("request.resolved = %s", d)
			}
		case event.Commands:
			if d := string(e.Data); !strings.Contains(d, `"name":"review"`) || !strings.Contains(d, `"hint":"what to review"`) {
				t.Errorf("agent.commands = %s", d)
			}
		}
	}
	if d := string(done.Data); !strings.Contains(d, "end_turn") || !strings.Contains(d, `"turn":1`) {
		t.Errorf("turn.completed = %s", d)
	}
}

func TestRunnerReportsTheAgentsOptions(t *testing.T) {
	s := startSession(t, event.Command{})
	first := s.until(event.ConfigUpdated)
	var c event.Config
	_ = json.Unmarshal(first.Data, &c)
	if len(c.Options) != 2 || c.Options[0].ID != "model" || c.Options[0].Value != "a" || len(c.Options[0].Choices) != 2 || c.Options[0].Choices[1].Value != "b" {
		t.Fatalf("session.config = %s; grouped choices must be flattened", first.Data)
	}
	s.send(event.Command{Type: "config", Config: map[string]string{"effort": "high"}})
	changed := s.until(event.ConfigUpdated)
	if !strings.Contains(string(changed.Data), `"currentValue":"high"`) {
		t.Errorf("after the change: %s", changed.Data)
	}
	s.send(event.Command{Type: "config", Config: map[string]string{"model": "bad"}})
	failed := s.until(event.ConfigFailed)
	if !strings.Contains(string(failed.Data), "no such value") {
		t.Errorf("config.failed = %s", failed.Data)
	}
	s.close()
}

// The run's options apply again when a sandbox starts, before any prompt.
func TestRunnerAppliesTheRunsOptionsAtStart(t *testing.T) {
	// "fast" belonged to another model; this agent does not offer it.
	s := startSession(t, event.Command{Config: map[string]string{"model": "b", "effort": "high", "fast": "off"}})
	s.send(event.Command{Type: "prompt", Text: "hi", Turn: 1})
	s.until(event.TurnCompleted)
	var last event.Config
	for _, e := range s.close() {
		if e.Type == event.ConfigUpdated {
			_ = json.Unmarshal(e.Data, &last)
		}
		if e.Type == event.ConfigFailed {
			t.Errorf("an option the agent lacks was set: %s", e.Data)
		}
	}
	if len(last.Options) != 2 || last.Options[0].Value != "b" || last.Options[1].Value != "high" {
		t.Fatalf("options before the first prompt = %+v", last.Options)
	}
}

func TestRunnerAsksAQuestion(t *testing.T) {
	s := startSession(t, event.Command{})
	s.send(event.Command{Type: "prompt", Text: "ask", Turn: 1})
	asked := s.until(event.QuestionAsked)
	var q event.Question
	_ = json.Unmarshal(asked.Data, &q)
	if q.Message != "Which color?" || q.ToolID != "t2" || !strings.Contains(string(q.Schema), "oneOf") {
		t.Fatalf("question.requested = %s", asked.Data)
	}
	s.send(event.Command{Type: "answer", RequestID: q.ID, Answer: &event.Answer{Action: "accept", Content: json.RawMessage(`{"question_0":"Blue"}`)}})
	s.until(event.TurnCompleted)
	evs := s.close()
	found := false
	for _, e := range evs {
		found = found || e.Type == event.MessageDelta && strings.Contains(string(e.Data), "answer: Blue")
	}
	if !found {
		t.Fatalf("the agent did not get the answer; events %s", types(evs))
	}
}

// Cancelling settles open requests as cancelled before the agent stops.
func TestRunnerCancelSettlesOpenRequests(t *testing.T) {
	s := startSession(t, event.Command{})
	s.send(event.Command{Type: "prompt", Text: "do it", Turn: 1})
	s.until(event.PermissionAsked)
	s.send(event.Command{Type: "cancel"})
	resolved := s.until(event.RequestResolved)
	if !strings.Contains(string(resolved.Data), `"outcome":"cancelled"`) {
		t.Errorf("request.resolved = %s", resolved.Data)
	}
	done := s.until(event.TurnCompleted)
	if !strings.Contains(string(done.Data), "cancelled") {
		t.Errorf("turn.completed = %s", done.Data)
	}
	s.close()
}

func TestRunnerReportsAWithdrawnRequest(t *testing.T) {
	s := startSession(t, event.Command{})
	s.send(event.Command{Type: "prompt", Text: "withdraw", Turn: 1})
	s.until(event.PermissionAsked)
	resolved := s.until(event.RequestResolved)
	if !strings.Contains(string(resolved.Data), `"outcome":"withdrawn"`) {
		t.Errorf("request.resolved = %s", resolved.Data)
	}
	s.until(event.TurnCompleted)
	s.close()
}

// An agent with steering gets a message while it works; the earlier prompt
// ends and the new one carries on.
func TestRunnerPassesAMessageToABusyAgentThatSteers(t *testing.T) {
	t.Setenv("FAKE_STEERING", "1")
	s := startSession(t, event.Command{})
	started := s.until(event.SessionStarted)
	if !strings.Contains(string(started.Data), `"steering":true`) {
		t.Fatalf("session.started = %s", started.Data)
	}
	s.send(event.Command{Type: "prompt", Text: "hang", Turn: 1})
	s.send(event.Command{Type: "prompt", Text: "more", Turn: 2})
	first := s.until(event.TurnCompleted)
	second := s.until(event.TurnCompleted)
	if !strings.Contains(string(first.Data), `"turn":1`) || !strings.Contains(string(second.Data), `"turn":2`) {
		t.Fatalf("completions %s then %s", first.Data, second.Data)
	}
	s.close()
}

// Without steering a message waits in the runner until the agent is done.
func TestRunnerQueuesAMessageForAnAgentWithoutSteering(t *testing.T) {
	s := startSession(t, event.Command{})
	s.until(event.SessionStarted)
	s.send(event.Command{Type: "prompt", Text: "slow", Turn: 1})
	s.send(event.Command{Type: "prompt", Text: "more", Turn: 2})
	s.until(event.TurnCompleted)
	second := s.until(event.TurnCompleted)
	evs := s.close()
	if !strings.Contains(string(second.Data), `"turn":2`) {
		t.Fatalf("second completion %s", second.Data)
	}
	for _, e := range evs {
		if strings.Contains(string(e.Data), "overlap") {
			t.Fatal("the agent got a prompt while it was busy")
		}
	}
}

func TestRunnerCancelDropsQueuedMessages(t *testing.T) {
	s := startSession(t, event.Command{})
	s.until(event.SessionStarted)
	s.send(event.Command{Type: "prompt", Text: "hang", Turn: 1})
	s.send(event.Command{Type: "prompt", Text: "more", Turn: 2})
	s.send(event.Command{Type: "cancel"})
	a, b := s.until(event.TurnCompleted), s.until(event.TurnCompleted)
	got := string(a.Data) + string(b.Data)
	if !strings.Contains(got, `"turn":1`) || !strings.Contains(got, `"turn":2`) || strings.Count(got, "cancelled") != 2 {
		t.Fatalf("completions %s and %s", a.Data, b.Data)
	}
	s.close()
}

func TestRunnerTakesABaseline(t *testing.T) {
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := startSession(t, event.Command{Cwd: work})
	s.until(event.SessionStarted)
	s.close()
	home, _ := os.UserHomeDir()
	if _, err := os.Stat(filepath.Join(inspect.Baseline(home), "refs", "heads", "baseline")); err != nil {
		t.Fatalf("no baseline after the first start: %v", err)
	}
}

func TestRunnerResumesWithoutReplayingHistory(t *testing.T) {
	s := startSession(t, event.Command{SessionID: "s1"})
	started := s.until(event.SessionStarted)
	evs := s.close()
	for _, e := range evs {
		if e.Type == event.MessageDelta {
			t.Fatalf("events = %s; history replayed by the agent must not be emitted again", types(evs))
		}
	}
	if !strings.Contains(string(started.Data), `"resumed":true`) {
		t.Errorf("session.started = %s", started.Data)
	}
}

func TestRunnerServesSeveralTurns(t *testing.T) {
	s := startSession(t, event.Command{})
	for i, text := range []string{"one", "two"} {
		s.send(event.Command{Type: "prompt", Text: text, Turn: i + 1})
		s.until(event.TurnCompleted)
	}
	if n := strings.Count(types(s.close()), event.TurnCompleted); n != 2 {
		t.Fatalf("completed %d turns, want 2", n)
	}
}

func TestRunnerCancelsATurn(t *testing.T) {
	s := startSession(t, event.Command{})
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
	s := startSession(t, event.Command{})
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

func TestAdvisorReviewsInASessionOfItsOwn(t *testing.T) {
	s := startSession(t, event.Command{})
	s.until(event.SessionStarted)
	s.send(event.Command{Type: "advise", Turn: 3, Text: "review", Advisor: &event.Advisor{Profile: "p1", Name: "Advisor", Agent: []string{os.Args[0]}, Instructions: "be brief"}})
	got := s.until(event.AdvisorNotes)
	var n event.Notes
	_ = json.Unmarshal(got.Data, &n)
	if n.Turn != 3 || n.Advisor != "Advisor" || n.SessionID == "" || len(n.Notes) != 2 ||
		n.Notes[0] != (event.Note{Severity: "concern", Text: "the tests were not run\n  after the change."}) || n.Notes[1].Severity != "nit" {
		t.Fatalf("notes = %s", got.Data)
	}
	// The advisor's own text is not the worker's.
	for _, e := range s.close() {
		if e.Type == event.MessageDelta && strings.Contains(string(e.Data), "Looked at it") {
			t.Fatal("the advisor's answer appeared as the worker's message")
		}
	}
}

// The advisor keeps its session while the host names it, and starts a
// fresh one when the host hands its context over.
func TestAdvisorStartsAFreshSessionWhenHandedOver(t *testing.T) {
	s := startSession(t, event.Command{})
	s.until(event.SessionStarted)
	spec := event.Advisor{Profile: "p1", Name: "Advisor", Agent: []string{os.Args[0]}}
	review := func(turn int, session string) event.Notes {
		sp := spec
		sp.SessionID = session
		s.send(event.Command{Type: "advise", Turn: turn, Text: "count", Advisor: &sp})
		var n event.Notes
		_ = json.Unmarshal(s.until(event.AdvisorNotes).Data, &n)
		return n
	}
	first := review(1, "")
	if again := review(2, first.SessionID); again.Text != "prompts 2" {
		t.Fatalf("the same session started over: %q", again.Text)
	}
	if fresh := review(3, ""); fresh.Text != "prompts 1" {
		t.Fatalf("a handed-over session went on: %q", fresh.Text)
	}
	s.close()
}

func TestTheWorkersSessionsGetTheRunsMCPServers(t *testing.T) {
	log := filepath.Join(t.TempDir(), "mcp")
	t.Setenv("FAKE_MCP_LOG", log)
	wb := []event.MCPServer{{Name: "workbench", URL: "http://10.0.0.1:47200/mcp/workbench"}}
	s := startSession(t, event.Command{MCP: wb})
	s.until(event.SessionStarted)
	// A fresh session gets the servers as they are now.
	s.send(event.Command{Type: "session", MCP: []event.MCPServer{{Name: "lagebrief", URL: "http://10.0.0.1:47200/mcp/lagebrief"}}})
	s.until(event.SessionStarted)
	// The advisor, which only reads, gets none.
	s.send(event.Command{Type: "advise", Turn: 1, Text: "count", Advisor: &event.Advisor{Profile: "p1", Name: "Advisor", Agent: []string{os.Args[0]}}})
	s.until(event.AdvisorNotes)
	s.close()
	// A resumed session gets them as well.
	r := startSession(t, event.Command{SessionID: "s1", MCP: wb})
	r.until(event.SessionStarted)
	r.close()

	b, _ := os.ReadFile(log)
	want := []string{
		`session/new [{"headers":[],"name":"workbench","type":"http","url":"http://10.0.0.1:47200/mcp/workbench"}]`,
		`session/new [{"headers":[],"name":"lagebrief","type":"http","url":"http://10.0.0.1:47200/mcp/lagebrief"}]`,
		`session/new []`,
		`session/load [{"headers":[],"name":"workbench","type":"http","url":"http://10.0.0.1:47200/mcp/workbench"}]`,
	}
	if got := strings.Split(strings.TrimSpace(string(b)), "\n"); !slices.Equal(got, want) {
		t.Fatalf("sessions got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestAnAgentWithoutHTTPMCPGoesWithoutTheServers(t *testing.T) {
	log := filepath.Join(t.TempDir(), "mcp")
	t.Setenv("FAKE_MCP_LOG", log)
	t.Setenv("FAKE_NO_HTTP_MCP", "1")
	s := startSession(t, event.Command{MCP: []event.MCPServer{{Name: "workbench", URL: "http://10.0.0.1:47200/mcp/workbench"}}})
	s.until(event.SessionStarted)
	s.close()
	if b, _ := os.ReadFile(log); strings.TrimSpace(string(b)) != "session/new []" {
		t.Fatalf("sessions got %s", b)
	}
}

func TestParseNotes(t *testing.T) {
	if n := ParseNotes("Nothing to add; the work is on track."); len(n) != 0 {
		t.Fatalf("silence = %v", n)
	}
	n := ParseNotes("BLOCKER — this deletes prod data\nconcern: x\nnit: a\nnit: b\nnit: c\nnit: d")
	if len(n) != maxNotes || n[0].Severity != "blocker" || n[0].Text != "this deletes prod data" {
		t.Fatalf("notes = %v", n)
	}
}

func TestRunnerStartsAServiceOnRequest(t *testing.T) {
	s := startSession(t, event.Command{})
	s.until(event.SessionStarted)
	s.send(event.Command{Type: "service", Port: 3996, Text: "echo up; exit 0"})
	started := s.until(event.ServiceStarted)
	exited := s.until(event.ServiceExited)
	s.close()
	if !strings.Contains(string(started.Data), `"port":3996`) {
		t.Errorf("service.started = %s", started.Data)
	}
	if !strings.Contains(string(exited.Data), `"output":"up\n"`) {
		t.Errorf("service.exited = %s", exited.Data)
	}
}

func TestFailedTurnCarriesTheAgentsErrorKind(t *testing.T) {
	s := startSession(t, event.Command{})
	s.until(event.SessionStarted)
	s.send(event.Command{Type: "prompt", Text: "limited", Turn: 1})
	failed := s.until(event.TurnFailed)
	s.close()
	if d := string(failed.Data); !strings.Contains(d, `"errorKind":"rate_limit"`) || !strings.Contains(d, "5-hour limit") {
		t.Fatalf("turn.failed = %s", d)
	}
}
