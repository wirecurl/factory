package host

import (
	"encoding/json"
	"strings"
	"testing"

	"factory/internal/event"
)

// sleepsRightAway puts a sandbox to sleep after every turn, so a test sees
// what happens before it sleeps.
func sleepsRightAway() Settings {
	set := DefaultSettings()
	set.IdleTimeout = 0
	return set
}

func TestALargeContextIsCompactedBeforeTheSandboxSleeps(t *testing.T) {
	m, _ := newTestManager(t, sleepsRightAway())
	run, _ := prompt(t, m, newRun("ada"), "fill the context")
	m.Wait(run.ID)

	evs := readEvents(t, m.Store, run.ID)
	var compactMsg, compacted map[string]any
	compactedAt, stoppedAt := -1, -1
	for i, e := range evs {
		switch e.Type {
		case event.UserMessage:
			if strings.Contains(string(e.Data), `"compact":true`) {
				_ = json.Unmarshal(e.Data, &compactMsg)
			}
		case event.ContextCompacted:
			_ = json.Unmarshal(e.Data, &compacted)
			compactedAt = i
		case event.SandboxStopped:
			stoppedAt = i
		}
	}
	if compactMsg == nil || compactMsg["text"] != "/compact" || compactMsg["owner"] != "Factory" {
		t.Fatalf("compaction turn = %v (events %v)", compactMsg, eventTypes(evs))
	}
	if compacted["before"] != 300000.0 || compacted["after"] != 20000.0 || compacted["role"] != "worker" {
		t.Fatalf("compacted = %v", compacted)
	}
	if compactedAt < 0 || stoppedAt < compactedAt || !strings.Contains(string(evs[stoppedAt].Data), "right after a turn") {
		t.Fatalf("the sandbox did not sleep after compacting: %v", eventTypes(evs))
	}

	// After the sleep, the next message starts as usual and compacts no
	// more: the context is small now.
	if _, err := prompt(t, m, TurnOptions{RunID: run.ID}, "hello"); err != nil {
		t.Fatal(err)
	}
	m.Wait(run.ID)
	if n := count(eventTypes(readEvents(t, m.Store, run.ID)), event.ContextCompacted); n != 1 {
		t.Fatalf("compacted %d times", n)
	}
}

func TestNoCompactionWhenTheSubscriptionIsNearItsLimit(t *testing.T) {
	m, _ := newTestManager(t, sleepsRightAway())
	run, _ := prompt(t, m, newRun("ada"), "fill the context near the limit")
	m.Wait(run.ID)
	types := eventTypes(readEvents(t, m.Store, run.ID))
	if count(types, event.ContextCompacted) != 0 || count(types, event.SandboxStopped) != 1 {
		t.Fatalf("events = %v", types)
	}
}

func TestWhenToCompact(t *testing.T) {
	ready := contextState{used: 250_000, size: 1_000_000, compact: true, limit: "allowed"}
	for _, c := range []struct {
		name string
		edit func(*contextState)
		at   int64
		want string // part of the reason, "" to compact
	}{
		{"large enough", func(*contextState) {}, 200_000, ""},
		{"no report of limits yet", func(c *contextState) { c.limit = "" }, 200_000, ""},
		{"off", func(*contextState) {}, 0, "off"},
		{"small", func(*contextState) {}, 300_000, "below"},
		{"no command", func(c *contextState) { c.compact = false }, 200_000, "no compact command"},
		{"done since the last message", func(c *contextState) { c.compacted = true }, 200_000, "already"},
		{"refused by the subscription", func(c *contextState) { c.limit = "rejected" }, 200_000, "limit"},
	} {
		s := ready
		c.edit(&s)
		got := s.skip(c.at)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	// A person's message allows the next compaction.
	s := ready
	s.compacted, s.sleepAfter = true, "idle"
	s.personTurn()
	if s.skip(200_000) != "" || s.sleepAfter != "" {
		t.Fatalf("after a person's turn: %+v", s)
	}
}

func TestCompactAtIsValidated(t *testing.T) {
	for _, v := range []int{-1, 500} {
		s := DefaultSettings()
		s.CompactAt = v
		if s.Validate() == nil {
			t.Errorf("compactAt %d was taken", v)
		}
	}
	s := DefaultSettings()
	s.CompactAt = 0
	if s.Validate() != nil || DefaultSettings().CompactAt != 200_000 {
		t.Fatal("off or the default was refused")
	}
}
