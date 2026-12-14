package host

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"factory/internal/event"
)

// lastEcho is what the fake agent said last: the text it got.
func lastEcho(t *testing.T, m *Manager, id string) string {
	t.Helper()
	echo := ""
	for _, e := range readEvents(t, m.Store, id) {
		if e.Type == event.MessageDelta {
			var d event.Text
			_ = json.Unmarshal(e.Data, &d)
			echo = d.Text
		}
	}
	return echo
}

func sessionNews(t *testing.T, m *Manager, id string) []string {
	t.Helper()
	var out []string
	for _, e := range readEvents(t, m.Store, id) {
		if e.Type == event.SessionNew {
			out = append(out, string(e.Data))
		}
	}
	return out
}

func TestAMessageForANewSessionLeavesTheOldOneBehindInTheSameSandbox(t *testing.T) {
	noted := mcpLog(t)
	m, _ := newTestManager(t, awake(DefaultSettings()))
	m.Egress = &Egress{Network: "factory-sandboxes-test", Gateway: "10.9.0.1"}
	o := newRun("ada")
	o.MCP = []MCPServer{{Name: "workbench", URL: "https://wb.example.com/mcp"}}
	run, err := prompt(t, m, o, "fill the context a lot")
	if err != nil {
		t.Fatal(err)
	}
	// The large context was handed over: a briefing waits for the next
	// message.
	waitFor(t, "the briefing", func() bool {
		r, _ := m.Store.Load(run.ID)
		return r.Briefing != "" && r.SessionID == "fresh-1"
	})
	sandbox := m.liveSandbox(run.ID)

	next := TurnOptions{RunID: run.ID, Owner: "Ada", NewSession: true, MCP: []MCPServer{{Name: "lagebrief", URL: "https://lb.example.com/mcp"}}}
	if _, err := prompt(t, m, next, "the hourly check"); err != nil {
		t.Fatal(err)
	}
	if got := lastEcho(t, m, run.ID); got != "echo: the hourly check" {
		t.Fatalf("the agent got %q", got)
	}
	if m.liveSandbox(run.ID) != sandbox {
		t.Fatal("the sandbox was replaced")
	}
	stored, _ := m.Store.Load(run.ID)
	if stored.SessionID != "fresh-2" || stored.Briefing != "" || stored.Nits != nil {
		t.Fatalf("after the new session: session %q, briefing %q, nits %v", stored.SessionID, stored.Briefing, stored.Nits)
	}
	// It got the servers the message brought.
	if got := noted(); len(got) != 3 || got[2] != `session [{"name":"lagebrief","url":"http://10.9.0.1:47200/mcp/lagebrief"}]` {
		t.Fatalf("sessions = %v", got)
	}
	if got := sessionNews(t, m, run.ID); !slices.Equal(got, []string{`{"by":"Ada","role":"worker","session":"fresh-1"}`}) {
		t.Fatalf("session.new = %v", got)
	}
	// The break comes before the message in the log.
	types := eventTypes(readEvents(t, m.Store, run.ID))
	if i := slices.Index(types, event.SessionNew); i < 0 || slices.Index(types[i:], event.UserMessage) < 0 {
		t.Fatalf("events = %v", types)
	}
}

func TestASleepingRunWakesIntoANewSession(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	run, err := prompt(t, m, newRun("ada"), "hello")
	if err != nil {
		t.Fatal(err)
	}
	m.Stop(run.ID, "test")
	waitFor(t, "sleep", func() bool { return m.liveSandbox(run.ID) == nil })
	// A handover of the sleeping run left a briefing; the new session
	// goes without it.
	if _, err := m.HandOver(run.ID, "Ada"); err != nil {
		t.Fatal(err)
	}
	if _, err := prompt(t, m, TurnOptions{RunID: run.ID, Owner: "Ada", NewSession: true}, "the hourly check"); err != nil {
		t.Fatal(err)
	}
	if got := lastEcho(t, m, run.ID); got != "echo: the hourly check" {
		t.Fatalf("the agent got %q", got)
	}
	var started []string
	for _, e := range readEvents(t, m.Store, run.ID) {
		if e.Type == event.SessionStarted {
			started = append(started, string(e.Data))
		}
	}
	if len(started) != 2 || !strings.Contains(started[1], `"resumed":false`) {
		t.Fatalf("sessions started: %v", started)
	}
	// The handover had dropped the session already.
	if got := sessionNews(t, m, run.ID); !slices.Equal(got, []string{`{"by":"Ada","role":"worker","session":""}`}) {
		t.Fatalf("session.new = %v", got)
	}
}

func TestNoNewSessionWhileTheAgentWorks(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	o := newRun("ada")
	o.Prompt = "hang"
	run, done, err := m.Prompt(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = m.Prompt(context.Background(), TurnOptions{RunID: run.ID, Prompt: "start over", NewSession: true})
	if !errors.Is(err, ErrSessionBusy) {
		t.Fatalf("while working: %v", err)
	}
	if err := m.Cancel(run.ID); err != nil {
		t.Fatal(err)
	}
	awaitTurn(t, done)
	stored, _ := m.Store.Load(run.ID)
	if stored.SessionID != "session-1" || sessionNews(t, m, run.ID) != nil {
		t.Fatalf("the refused message changed the session: %q", stored.SessionID)
	}

	gone := &Run{ID: "20260101-000000-abcdef", Owner: "ada", State: StateExpired, SessionID: "s"}
	if err := m.Store.Save(gone); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.Prompt(context.Background(), TurnOptions{RunID: gone.ID, Prompt: "x", NewSession: true}); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("expired run: %v", err)
	}
	if r, _ := m.Store.Load(gone.ID); r.SessionID != "s" {
		t.Fatal("an expired run lost its session")
	}
}
