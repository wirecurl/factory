package host

import (
	"encoding/json"
	"strings"
	"testing"

	"factory/internal/event"
)

func TestALargeContextIsHandedOverToAFreshSession(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	run, err := prompt(t, m, newRun("ada"), "fill the context a lot")
	if err != nil {
		t.Fatal(err)
	}
	evs := waitForEvents(t, m, run.ID, event.SessionStarted, 2)
	var asked, handed map[string]any
	for _, e := range evs {
		switch e.Type {
		case event.UserMessage:
			if strings.Contains(string(e.Data), `"handover":true`) {
				_ = json.Unmarshal(e.Data, &asked)
			}
		case event.ContextHandedOver:
			_ = json.Unmarshal(e.Data, &handed)
		}
	}
	if asked == nil || asked["owner"] != "Factory" {
		t.Fatalf("the worker was not asked for a handover: %v", eventTypes(evs))
	}
	if handed["role"] != "worker" || handed["session"] != "session-1" || handed["before"] != 500000.0 || handed["noNote"] != nil {
		t.Fatalf("handover = %v", handed)
	}
	waitFor(t, "the fresh session in the record", func() bool {
		r, _ := m.Store.Load(run.ID)
		return r.SessionID == "fresh-1"
	})
	stored, _ := m.Store.Load(run.ID)
	if stored.SessionID != "fresh-1" || !strings.Contains(stored.Briefing, "Ship the parser.") {
		t.Fatalf("after the handover: session %q, briefing %q", stored.SessionID, stored.Briefing)
	}

	// The next message goes to the fresh session with the briefing ahead
	// of it; the log keeps the message as written.
	if _, err := prompt(t, m, TurnOptions{RunID: run.ID}, "go on"); err != nil {
		t.Fatal(err)
	}
	evs = readEvents(t, m.Store, run.ID)
	echo, msg := "", ""
	for _, e := range evs {
		var d struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal(e.Data, &d)
		switch e.Type {
		case event.MessageDelta:
			echo = d.Text
		case event.UserMessage:
			msg = d.Text
		}
	}
	for _, want := range []string{
		"The task, as the person first wrote it\nfill the context a lot",
		"Your latest plan\n- [in_progress] write the parser",
		"The earlier session's handover\n## Goal\nShip the parser.\n## Next steps\nRun the tests.",
		"The message that goes on from here:\n\ngo on",
	} {
		if !strings.Contains(echo, want) {
			t.Fatalf("the fresh session got %q, missing %q", echo, want)
		}
	}
	if msg != "go on" {
		t.Fatalf("the log has %q", msg)
	}
	if stored, _ := m.Store.Load(run.ID); stored.Briefing != "" {
		t.Fatalf("the briefing was kept after use: %q", stored.Briefing)
	}
	if n := count(eventTypes(evs), event.ContextHandedOver); n != 1 {
		t.Fatalf("handed over %d times", n)
	}
}

func TestHandOverOfASleepingRunUsesFactorysPart(t *testing.T) {
	m, _ := newTestManager(t, sleepsRightAway())
	run, err := prompt(t, m, newRun("ada"), "build it")
	if err != nil {
		t.Fatal(err)
	}
	m.Wait(run.ID)
	if _, err := m.HandOver(run.ID, "Ada"); err != nil {
		t.Fatal(err)
	}
	stored, _ := m.Store.Load(run.ID)
	if stored.SessionID != "" || !strings.Contains(stored.Briefing, "wrote no handover") || !strings.Contains(stored.Briefing, "build it") {
		t.Fatalf("after the handover: session %q, briefing %q", stored.SessionID, stored.Briefing)
	}
	if _, err := prompt(t, m, TurnOptions{RunID: run.ID}, "go on"); err != nil {
		t.Fatal(err)
	}
	m.Wait(run.ID)
	evs := readEvents(t, m.Store, run.ID)
	var handed map[string]any
	resumed := []bool{}
	for _, e := range evs {
		switch e.Type {
		case event.ContextHandedOver:
			_ = json.Unmarshal(e.Data, &handed)
		case event.SessionStarted:
			var d struct {
				Resumed bool `json:"resumed"`
			}
			_ = json.Unmarshal(e.Data, &d)
			resumed = append(resumed, d.Resumed)
		}
	}
	if handed["by"] != "Ada" || handed["noNote"] != true {
		t.Fatalf("handover = %v", handed)
	}
	if len(resumed) != 2 || resumed[1] {
		t.Fatalf("the second sandbox did not start a fresh session: %v", resumed)
	}
	if _, err := m.HandOver(run.ID, "Ada"); err != nil {
		t.Fatal(err)
	}
}

func TestWhenToHandOver(t *testing.T) {
	c := contextState{used: 500_000}
	if why := c.handOverSkip(400_000); why != "" {
		t.Fatalf("not handed over: %s", why)
	}
	if c.handOverSkip(0) == "" || c.handOverSkip(600_000) == "" {
		t.Fatal("handed over although off or below the setting")
	}
	c.limit = "allowed_warning"
	if c.handOverSkip(400_000) == "" {
		t.Fatal("handed over near the subscription's limit")
	}
	s := DefaultSettings()
	s.HandOverAt = 5000
	if s.Validate() == nil {
		t.Fatal("a tiny handOverAt was accepted")
	}
}

func TestHandOverWaitsForTheAdvisorsReview(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	o := newRun("ada")
	o.Advisor, o.SetAdvisor = &event.Advisor{Profile: "p1", Name: "Advisor"}, true
	run, err := prompt(t, m, o, "fill the context a lot")
	if err != nil {
		t.Fatal(err)
	}
	evs := waitForEvents(t, m, run.ID, event.ContextHandedOver, 1)
	types := eventTypes(evs)
	notes, handed := -1, -1
	for i, typ := range types {
		switch {
		case typ == event.AdvisorNotes && notes < 0:
			notes = i
		case typ == event.ContextHandedOver:
			handed = i
		}
	}
	if notes < 0 || handed < notes {
		t.Fatalf("handed over before the review: %v", types)
	}
}
