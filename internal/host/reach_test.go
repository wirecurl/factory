package host

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"factory/internal/egress"
	"factory/internal/event"
)

func reachEvents(t *testing.T, m *Manager, runID, typ string) []event.Reach {
	t.Helper()
	var out []event.Reach
	for _, e := range readEvents(t, m.Store, runID) {
		if e.Type == typ {
			var r event.Reach
			must(t, json.Unmarshal(e.Data, &r))
			out = append(out, r)
		}
	}
	return out
}

func TestRefusedDestinationsAreAskedForOnce(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	run, err := prompt(t, m, newRun("ada"), "hello")
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		must(t, m.NoteRefused(run.ID, "dl-cdn.alpinelinux.org", 443))
	}
	must(t, m.NoteRefused(run.ID, "quay.io", 80))
	must(t, m.NoteRefused(run.ID, "db.example.com:5432", 5432))
	waitForEvents(t, m, run.ID, event.ReachAsked, 3)
	want := []event.Reach{
		{Target: "dl-cdn.alpinelinux.org", Host: "dl-cdn.alpinelinux.org", Port: 443},
		{Target: "quay.io", Host: "quay.io", Port: 80},
		{Target: "db.example.com:5432", Host: "db.example.com", Port: 5432},
	}
	if got := reachEvents(t, m, run.ID, event.ReachAsked); !slices.Equal(got, want) {
		t.Fatalf("asked %+v", got)
	}
	stored, _ := m.Store.Load(run.ID)
	if !slices.Equal(stored.Reach.Asked, []string{"dl-cdn.alpinelinux.org", "quay.io", "db.example.com:5432"}) {
		t.Fatalf("asked %v", stored.Reach.Asked)
	}

	// Allowed for the run: it may reach it, and its awake sandbox starts
	// its Compose services again.
	got, err := m.DecideReach(run.ID, ReachDecision{Target: "dl-cdn.alpinelinux.org", Decision: ReachRun, By: "ada"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Reach.Allow, []string{"dl-cdn.alpinelinux.org"}) || !slices.Equal(got.Reach.Asked, []string{"quay.io", "db.example.com:5432"}) {
		t.Fatalf("reach %+v", got.Reach)
	}
	waitForEvents(t, m, run.ID, event.ComposeStarted, 1)
	if d := reachEvents(t, m, run.ID, event.ReachDecided); !slices.Equal(d, []event.Reach{{Target: "dl-cdn.alpinelinux.org", Decision: ReachRun, By: "ada"}}) {
		t.Fatalf("decided %+v", d)
	}

	// Declined: not asked again, and the same decision again records
	// nothing.
	for range 2 {
		if _, err := m.DecideReach(run.ID, ReachDecision{Target: "quay.io", Decision: ReachNo, By: "ada"}); err != nil {
			t.Fatal(err)
		}
	}
	must(t, m.NoteRefused(run.ID, "quay.io", 443))
	if _, err := m.DecideReach(run.ID, ReachDecision{Target: "x.example", Decision: "maybe"}); err == nil {
		t.Fatal("took an unknown decision")
	}
	stored, _ = m.Store.Load(run.ID)
	if !slices.Equal(stored.Reach.Asked, []string{"db.example.com:5432"}) || !slices.Equal(stored.Reach.Refused, []string{"quay.io"}) {
		t.Fatalf("reach %+v", stored.Reach)
	}
	if n := len(reachEvents(t, m, run.ID, event.ReachAsked)); n != 3 {
		t.Fatalf("asked %d times", n)
	}
	if n := len(reachEvents(t, m, run.ID, event.ReachDecided)); n != 2 {
		t.Fatalf("decided %d times", n)
	}
}

func TestARunAsksForSoManyDestinationsAtMost(t *testing.T) {
	m, _ := newTestManager(t, DefaultSettings())
	run, err := prompt(t, m, newRun("ada"), "hello")
	if err != nil {
		t.Fatal(err)
	}
	for i := range egress.MaxAsked + 5 {
		must(t, m.NoteRefused(run.ID, string(rune('a'+i))+".example", 443))
	}
	stored, _ := m.Store.Load(run.ID)
	if len(stored.Reach.Asked) != egress.MaxAsked {
		t.Fatalf("asked %d", len(stored.Reach.Asked))
	}
}

// The caller allows destinations up front, adds and takes back others
// while the run sleeps, and the agent hears of it with its next message.
func TestTheCallerAllowsAndTakesBackDestinationsAndTheAgentHearsOfIt(t *testing.T) {
	m, _ := newTestManager(t, DefaultSettings())
	o := newRun("ada")
	sleepNow := Duration(0)
	o.IdleTimeout = &sleepNow
	o.Reach = []string{"UI.shadcn.com", "*.example.com", "db.example.com:5432", "ui.shadcn.com"}
	run, err := prompt(t, m, o, "hello")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(run.Reach.Allow, []string{"ui.shadcn.com", "*.example.com", "db.example.com:5432"}) {
		t.Fatalf("allowed at the start: %+v", run.Reach)
	}
	if d := reachEvents(t, m, run.ID, event.ReachDecided); len(d) != 3 || d[0] != (event.Reach{Target: "ui.shadcn.com", Decision: ReachRun, By: "ada"}) {
		t.Fatalf("decided at the start: %+v", d)
	}
	m.Wait(run.ID)

	// Not asked for, while the sandbox sleeps.
	if _, err := m.DecideReach(run.ID, ReachDecision{Target: "registry.example.org", Decision: ReachRun, By: "ada"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.DecideReach(run.ID, ReachDecision{Target: "ui.shadcn.com", Decision: ReachNo, By: "bob"}); err != nil {
		t.Fatal(err)
	}
	// Declining what nobody asked for or allowed only keeps the run from
	// asking; the agent has nothing to hear.
	if _, err := m.DecideReach(run.ID, ReachDecision{Target: "tracker.example.net", Decision: ReachNo, By: "ada"}); err != nil {
		t.Fatal(err)
	}
	stored, _ := m.Store.Load(run.ID)
	if !slices.Equal(stored.Reach.Allow, []string{"*.example.com", "db.example.com:5432", "registry.example.org"}) ||
		!slices.Equal(stored.Reach.Refused, []string{"ui.shadcn.com", "tracker.example.net"}) || len(stored.Reach.News) != 2 {
		t.Fatalf("reach %+v", stored.Reach)
	}
	if stored.Container != "" || m.liveSandbox(run.ID) != nil {
		t.Fatal("a decision woke the run")
	}

	if _, err := prompt(t, m, TurnOptions{RunID: run.ID}, "go on"); err != nil {
		t.Fatal(err)
	}
	var said string
	for _, e := range readEvents(t, m.Store, run.ID) {
		if e.Type == event.MessageDelta {
			var x event.Text
			must(t, json.Unmarshal(e.Data, &x))
			said = x.Text
		}
	}
	want := "echo: Factory: ada allowed registry.example.org for this run. You may reach it now; try again what was refused.\n" +
		"Factory: bob took back ui.shadcn.com for this run. You may no longer reach it.\n\n---\ngo on"
	if said != want {
		t.Fatalf("the agent got %q", said)
	}
	if stored, _ := m.Store.Load(run.ID); len(stored.Reach.News) != 0 {
		t.Fatalf("the news was kept after use: %v", stored.Reach.News)
	}
	var user []string
	for _, e := range readEvents(t, m.Store, run.ID) {
		if e.Type == event.UserMessage {
			var x struct{ Text string }
			must(t, json.Unmarshal(e.Data, &x))
			user = append(user, x.Text)
		}
	}
	if !slices.Equal(user, []string{"hello", "go on"}) {
		t.Fatalf("the log has the messages as %q", user)
	}
}

func TestARunHasSoManyDestinationsOfItsOwnAtMost(t *testing.T) {
	m, _ := newTestManager(t, DefaultSettings())
	o := newRun("ada")
	for i := range egress.MaxRunAllow + 1 {
		o.Reach = append(o.Reach, fmt.Sprintf("h%d.example.com", i))
	}
	o.Prompt = "hello"
	if _, _, err := m.Prompt(t.Context(), o); err == nil {
		t.Fatal("a new run took too many destinations")
	}
	o.Reach = []string{"10.0.0.1"}
	if _, _, err := m.Prompt(t.Context(), o); err == nil || !strings.Contains(err.Error(), "not a public address") {
		t.Fatalf("a new run took a private address: %v", err)
	}

	o.Reach = nil
	run, err := prompt(t, m, o, "hello")
	if err != nil {
		t.Fatal(err)
	}
	for i := range egress.MaxRunAllow {
		if _, err := m.DecideReach(run.ID, ReachDecision{Target: fmt.Sprintf("h%d.example.com", i), Decision: ReachRun}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.DecideReach(run.ID, ReachDecision{Target: "one-more.example.com", Decision: ReachRun}); err != egress.ErrRunFull {
		t.Fatalf("one more: %v", err)
	}
	// What is allowed already may be allowed again, and taken back.
	if _, err := m.DecideReach(run.ID, ReachDecision{Target: "h0.example.com", Decision: ReachRun}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.DecideReach(run.ID, ReachDecision{Target: "h0.example.com", Decision: ReachNo}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.DecideReach(run.ID, ReachDecision{Target: "one-more.example.com", Decision: ReachRun}); err != nil {
		t.Fatal(err)
	}
}
