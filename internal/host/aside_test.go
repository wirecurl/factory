package host

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"factory/internal/event"
)

func TestAQuestionAboutLinesWakesTheSandboxAndIsAnswered(t *testing.T) {
	m, _ := newTestManager(t, sleepsRightAway())
	run, err := prompt(t, m, newRun("ada"), "build the parser")
	if err != nil {
		t.Fatal(err)
	}
	m.Wait(run.ID)

	o := newRun("ada")
	o.RunID = run.ID
	q, err := m.Ask(context.Background(), o, event.Aside{Path: "src/parse.go", From: 3, To: 5, Lang: "go", Snippet: "func parse() {}", Text: " Why not a loop? ", By: "Ada"})
	if err != nil {
		t.Fatal(err)
	}
	if q.ID == "" || q.Thread != q.ID || q.Text != "Why not a loop?" || q.Side != "new" {
		t.Fatalf("question = %+v", q)
	}
	evs := waitForEvents(t, m, run.ID, event.AsideAnswered, 1)
	answer := lastAnswer(t, evs)
	for _, want := range []string{
		"preface: The agent working here was given this task:\nbuild the parser",
		"Ada asks about lines src/parse.go:3-5.\n\n```go\nfunc parse() {}\n```\n\nWhy not a loop?",
	} {
		if !strings.Contains(answer.Text, want) {
			t.Fatalf("the session read %q, missing %q", answer.Text, want)
		}
	}
	// Nothing keeps the sandbox awake after the answer.
	m.Wait(run.ID)
	types := eventTypes(readEvents(t, m.Store, run.ID))
	if count(types, event.SandboxStarted) != 2 || count(types, event.SandboxStopped) != 2 || count(types, event.TurnStarted) != 1 {
		t.Fatalf("events = %v", types)
	}

	// A follow-up is about the same lines; a session new to the thread
	// reads what was asked and answered before.
	f, err := m.Ask(context.Background(), o, event.Aside{Thread: q.Thread, Path: "elsewhere.go", From: 1, To: 1, Text: "And with a map?"})
	if err != nil {
		t.Fatal(err)
	}
	if f.Thread != q.ID || f.Path != "src/parse.go" || f.From != 3 {
		t.Fatalf("follow-up = %+v", f)
	}
	evs = waitForEvents(t, m, run.ID, event.AsideAnswered, 2)
	answer = lastAnswer(t, evs)
	if !strings.Contains(answer.Text, "Earlier in this thread:\nAda asks about lines src/parse.go:3-5.") ||
		!strings.Contains(answer.Text, "You answered:\npreface:") || !strings.HasSuffix(answer.Text, "text: And with a map?") {
		t.Fatalf("the follow-up read %q", answer.Text)
	}

	if _, err := m.Ask(context.Background(), o, event.Aside{Thread: "anone", Text: "hm?"}); err == nil {
		t.Fatal("a follow-up to no thread was taken")
	}
	if _, err := m.Ask(context.Background(), o, event.Aside{Path: "a.go", From: 1, To: 1, Text: "  "}); err == nil {
		t.Fatal("an empty question was taken")
	}
}

func lastAnswer(t *testing.T, evs []event.Event) event.AsideAnswer {
	t.Helper()
	var a event.AsideAnswer
	for _, e := range evs {
		if e.Type == event.AsideAnswered {
			_ = json.Unmarshal(e.Data, &a)
		}
	}
	return a
}

func TestQuestionsDoNotWaitForTheWorker(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	o := newRun("ada")
	o.Prompt = "hang"
	run, _, err := m.Prompt(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	q := TurnOptions{RunID: run.ID}
	if _, err := m.Ask(context.Background(), q, event.Aside{Path: "a.go", From: 1, To: 2, Text: "what is this?"}); err != nil {
		t.Fatal(err)
	}
	waitForEvents(t, m, run.ID, event.AsideAnswered, 1)
	if stored, _ := m.Store.Load(run.ID); stored.State != StateRunning {
		t.Fatalf("the worker's turn changed: %s", stored.State)
	}
	if err := m.Cancel(run.ID); err != nil {
		t.Fatal(err)
	}
}
