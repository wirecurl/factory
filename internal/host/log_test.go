package host

import (
	"os"
	"strings"
	"testing"

	"factory/internal/event"
)

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A crash in the middle of a write leaves half a line at the end of the
// log. It is no event, and the next event still gets the next seq on a
// line of its own.
func TestALogEndingInHalfALineIsMended(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	id := "r1"
	if err := os.MkdirAll(s.runDir(id), 0o700); err != nil {
		t.Fatal(err)
	}
	whole := `{"seq":0,"type":"run.created"}` + "\n" + `{"seq":1,"type":"turn.started"}` + "\n"
	writeFile(t, s.EventsPath(id), whole+`{"seq":2,"type":"agent.mess`)

	if n := s.EventCount(id); n != 2 {
		t.Fatalf("EventCount = %d, want 2: half a line is no event", n)
	}
	if err := s.appendEvent(id, event.New(event.MessageDelta, event.Text{Text: "hi"})); err != nil {
		t.Fatal(err)
	}
	evs := readEvents(t, s, id)
	if len(evs) != 3 || evs[2].Seq != 2 || evs[2].Type != event.MessageDelta {
		t.Fatalf("log after the next event = %+v", evs)
	}
}

// When only the line's end is missing, the event is whole and stays.
func TestALogMissingOnlyItsLastNewlineKeepsTheEvent(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	id := "r1"
	if err := os.MkdirAll(s.runDir(id), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, s.EventsPath(id), `{"seq":0,"type":"run.created"}`+"\n"+`{"seq":1,"type":"turn.started"}`)

	f, next, err := s.OpenLog(id)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if next != 2 {
		t.Fatalf("next seq = %d, want 2", next)
	}
	b, _ := os.ReadFile(s.EventsPath(id))
	if !strings.HasSuffix(string(b), "}\n") || len(readEvents(t, s, id)) != 2 {
		t.Fatalf("log = %q", b)
	}
}

// An event that could not be written does not use up its seq: a gap would
// stop the server from taking any later event of the run.
func TestAnEventThatCannotBeWrittenKeepsItsSeq(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	id := "r1"
	if err := s.appendEvent(id, event.New(event.RunCreated, nil)); err != nil {
		t.Fatal(err)
	}
	readOnly, err := os.Open(s.EventsPath(id))
	if err != nil {
		t.Fatal(err)
	}
	defer readOnly.Close()
	sb := &sandbox{m: &Manager{Store: s}, run: &Run{ID: id}, events: readOnly, seq: 1}
	sb.record(event.New(event.TurnStarted, map[string]int{"turn": 1}))
	if sb.seq != 1 {
		t.Fatalf("seq after a failed write = %d, want 1", sb.seq)
	}

	f, next, err := s.OpenLog(id)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sb.events = f
	sb.record(event.New(event.TurnStarted, map[string]int{"turn": 1}))
	evs := readEvents(t, s, id)
	if next != 1 || sb.seq != 2 || len(evs) != 2 || evs[1].Seq != 1 || evs[1].Type != event.TurnStarted {
		t.Fatalf("after the write: next %d, seq %d, log %+v", next, sb.seq, evs)
	}
}
