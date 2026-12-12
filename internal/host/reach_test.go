package host

import (
	"encoding/json"
	"slices"
	"testing"

	"factory/internal/egress"
	"factory/internal/event"
)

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
	evs := waitForEvents(t, m, run.ID, event.ReachAsked, 2)
	if n := count(eventTypes(evs), event.ReachAsked); n != 2 {
		t.Fatalf("asked %d times", n)
	}
	var asked []event.Reach
	for _, e := range evs {
		if e.Type == event.ReachAsked {
			var r event.Reach
			must(t, json.Unmarshal(e.Data, &r))
			asked = append(asked, r)
		}
	}
	if !slices.Equal(asked, []event.Reach{{Target: "dl-cdn.alpinelinux.org", Host: "dl-cdn.alpinelinux.org", Port: 443}, {Target: "quay.io", Host: "quay.io", Port: 80}}) {
		t.Fatalf("asked %+v", asked)
	}
	stored, _ := m.Store.Load(run.ID)
	if !slices.Equal(stored.Reach.Asked, []string{"dl-cdn.alpinelinux.org", "quay.io"}) {
		t.Fatalf("asked %v", stored.Reach.Asked)
	}

	// Allowed for the run: it may reach it, and its awake sandbox starts
	// its Compose services again.
	got, err := m.DecideReach(run.ID, ReachDecision{Target: "dl-cdn.alpinelinux.org", Decision: ReachRun, By: "ada"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Reach.Allow, []string{"dl-cdn.alpinelinux.org"}) || !slices.Equal(got.Reach.Asked, []string{"quay.io"}) {
		t.Fatalf("reach %+v", got.Reach)
	}
	evs = waitForEvents(t, m, run.ID, event.ComposeStarted, 1)
	var decided event.Reach
	for _, e := range evs {
		if e.Type == event.ReachDecided {
			must(t, json.Unmarshal(e.Data, &decided))
		}
	}
	if decided != (event.Reach{Target: "dl-cdn.alpinelinux.org", Decision: ReachRun, By: "ada"}) {
		t.Fatalf("decided %+v", decided)
	}

	// Declined: not asked again, and not decided twice.
	if _, err := m.DecideReach(run.ID, ReachDecision{Target: "quay.io", Decision: ReachNo}); err != nil {
		t.Fatal(err)
	}
	must(t, m.NoteRefused(run.ID, "quay.io", 443))
	if _, err := m.DecideReach(run.ID, ReachDecision{Target: "quay.io", Decision: ReachRun}); err == nil {
		t.Fatal("decided on a destination the run no longer asks for")
	}
	if _, err := m.DecideReach(run.ID, ReachDecision{Target: "x.example", Decision: "maybe"}); err == nil {
		t.Fatal("took an unknown decision")
	}
	stored, _ = m.Store.Load(run.ID)
	if len(stored.Reach.Asked) != 0 || !slices.Equal(stored.Reach.Refused, []string{"quay.io"}) {
		t.Fatalf("reach %+v", stored.Reach)
	}
	if n := count(eventTypes(readEvents(t, m.Store, run.ID)), event.ReachAsked); n != 2 {
		t.Fatalf("asked %d times", n)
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
