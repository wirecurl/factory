package host

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"factory/internal/event"
)

// writeLog writes a log of events with the given types and ages, numbered
// from first.
func writeLog(t *testing.T, path string, first int64, now time.Time, evs ...any) {
	t.Helper()
	var b strings.Builder
	for i := 0; i < len(evs); i += 2 {
		line, _ := json.Marshal(event.Event{Seq: first + int64(i/2), Time: now.Add(-evs[i+1].(time.Duration)), Type: evs[i].(string)})
		b.Write(append(line, '\n'))
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}

func seqsOf(t *testing.T, path string) []int64 {
	t.Helper()
	b, _ := os.ReadFile(path)
	var out []int64
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var e event.Event
		if json.Unmarshal([]byte(line), &e) == nil {
			out = append(out, e.Seq)
		}
	}
	return out
}

func TestOldTurnsAreDroppedWholeAndTheNumbersGoOn(t *testing.T) {
	now := time.Now()
	day := 24 * time.Hour
	s := Store{Dir: t.TempDir()}
	path := s.EventsPath("r")
	writeLog(t, path, 0, now,
		event.RunCreated, 40*day,
		event.TurnStarted, 40*day, event.TurnCompleted, 40*day,
		event.TurnStarted, 35*day, event.TurnCompleted, 35*day, event.StandingChanged, 33*day,
		// A turn with an event since the cut stays whole, even when that
		// event came after the turn ended.
		event.TurnStarted, 31*day, event.TurnCompleted, 31*day, event.StandingChanged, 10*day,
		event.TurnStarted, 2*day, event.TurnCompleted, 2*day,
	)
	if n, err := PruneEvents(path, now.Add(-30*day), true); err != nil || n != 6 {
		t.Fatalf("dry run = %d, %v", n, err)
	}
	if got := seqsOf(t, path); len(got) != 11 {
		t.Fatalf("a dry run changed the log: %v", got)
	}
	if n, err := PruneEvents(path, now.Add(-30*day), false); err != nil || n != 6 {
		t.Fatalf("prune = %d, %v", n, err)
	}
	if got := seqsOf(t, path); len(got) != 5 || got[0] != 6 || got[4] != 10 {
		t.Fatalf("left %v", got)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", info.Mode())
	}
	if err := s.appendEvent("r", event.New(event.MessageDelta, nil)); err != nil {
		t.Fatal(err)
	}
	if got := seqsOf(t, path); got[len(got)-1] != 11 || s.NextSeq("r") != 12 {
		t.Fatalf("after pruning, the next event got %v", got)
	}
	// Nothing older is left: nothing changes.
	if n, err := PruneEvents(path, now.Add(-30*day), false); err != nil || n != 0 {
		t.Fatalf("again = %d, %v", n, err)
	}
}

func TestTheLatestTurnStaysHoweverOld(t *testing.T) {
	now := time.Now()
	path := filepath.Join(t.TempDir(), "events.jsonl")
	writeLog(t, path, 10, now,
		event.TurnStarted, 90*24*time.Hour, event.TurnCompleted, 90*24*time.Hour,
		event.TurnStarted, 60*24*time.Hour, event.MessageDelta, 60*24*time.Hour,
	)
	if n, err := PruneEvents(path, now.Add(-30*24*time.Hour), false); err != nil || n != 2 {
		t.Fatalf("prune = %d, %v", n, err)
	}
	if got := seqsOf(t, path); len(got) != 2 || got[0] != 12 {
		t.Fatalf("left %v", got)
	}
	// A log of one old turn, or none, keeps everything.
	if n, _ := PruneEvents(path, now, false); n != 0 {
		t.Fatalf("the only turn went: %d", n)
	}
	missing := filepath.Join(t.TempDir(), "none.jsonl")
	if n, err := PruneEvents(missing, now, false); n != 0 || err != nil {
		t.Fatalf("missing log = %d, %v", n, err)
	}
	broken := filepath.Join(t.TempDir(), "broken.jsonl")
	os.WriteFile(broken, []byte("not json\n"), 0o600)
	if n, err := PruneEvents(broken, now, false); n != 0 || err != nil {
		t.Fatalf("broken log = %d, %v", n, err)
	}
}

func TestNextSeqReadsTheLastEventOfALongLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	big := strings.Repeat("x", 300<<10)
	var b strings.Builder
	for i := range 5 {
		line, _ := json.Marshal(map[string]any{"seq": 100 + i, "type": "agent.message.delta", "data": map[string]string{"text": big}})
		b.Write(append(line, '\n'))
	}
	// A line cut off by a crash does not count.
	b.WriteString(`{"seq":105,"type":"agent.mess`)
	os.WriteFile(path, []byte(b.String()), 0o600)
	if got := nextSeq(path); got != 105 {
		t.Fatalf("nextSeq = %d", got)
	}
	if got := nextSeq(filepath.Join(t.TempDir(), "none")); got != 0 {
		t.Fatalf("nextSeq of nothing = %d", got)
	}
}

func TestOnlySleepingStandingRunsArePruned(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	now := time.Now()
	old := 40 * 24 * time.Hour
	asleep := saveRun(t, m.Store, "asleep", StateIdle, func(r *Run) { r.Standing = true })
	other := saveRun(t, m.Store, "other", StateIdle, nil)
	for _, r := range []*Run{asleep, other} {
		writeLog(t, m.Store.EventsPath(r.ID), 0, now, event.TurnStarted, old, event.TurnCompleted, old, event.TurnStarted, time.Hour, event.TurnCompleted, time.Hour)
	}
	o := newRun("ada")
	o.Standing = true
	awakeRun, err := prompt(t, m, o, "hello")
	if err != nil {
		t.Fatal(err)
	}
	before := seqsOf(t, m.Store.EventsPath(awakeRun.ID))

	actions := m.PruneEvents(now.Add(365*24*time.Hour), false)
	if len(actions) != 1 || actions[0].Run != asleep.ID || actions[0].Error != "" || !strings.Contains(actions[0].Reason, "2 events") {
		t.Fatalf("actions = %+v", actions)
	}
	if got := seqsOf(t, m.Store.EventsPath(asleep.ID)); len(got) != 2 || got[0] != 2 {
		t.Fatalf("the sleeping standing run kept %v", got)
	}
	if got := seqsOf(t, m.Store.EventsPath(other.ID)); len(got) != 4 {
		t.Fatalf("a run that does not stand lost events: %v", got)
	}
	if got := seqsOf(t, m.Store.EventsPath(awakeRun.ID)); len(got) != len(before) {
		t.Fatalf("an awake run's log was pruned under its sandbox: %v", got)
	}
}
