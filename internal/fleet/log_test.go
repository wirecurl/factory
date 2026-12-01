package fleet

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"factory/internal/event"
	"factory/internal/host"
	"factory/internal/hostapi"
)

// A server that crashed in the middle of writing an event asks its host for
// that event again and writes it whole, on a line of its own.
func TestTheCentralLogTakesAnEventAgainAfterACrashMidWrite(t *testing.T) {
	store := host.Store{Dir: t.TempDir()}
	f := &Fleet{Store: store, nextSeq: map[string]int64{}}
	id := "r1"
	if err := os.MkdirAll(filepath.Dir(store.EventsPath(id)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(&host.Run{ID: id, Host: "h1"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.EventsPath(id), []byte(`{"seq":0,"run":"r1","type":"run.created"}`+"\n"+`{"seq":1,"run":"r1","ty`), 0o600); err != nil {
		t.Fatal(err)
	}

	// What the host is told the server has: the half event is not counted.
	if have := f.have("h1"); have[id] != 1 {
		t.Fatalf("have = %v, want 1 event of r1", have)
	}
	for seq := range int64(3) {
		e := event.New(event.MessageDelta, event.Text{Text: "x"})
		e.Seq, e.Run = seq, id
		appended, err := f.appendEvent(&e)
		if err != nil || appended != (seq > 0) {
			t.Fatalf("event %d: appended %v, %v", seq, appended, err)
		}
	}
	b, _ := os.ReadFile(store.EventsPath(id))
	lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	if len(lines) != 3 || !strings.Contains(lines[0], "run.created") || !strings.HasPrefix(lines[1], `{"seq":1,`) || !strings.HasPrefix(lines[2], `{"seq":2,`) {
		t.Fatalf("central log = %q", b)
	}
}

// An event the host sends again, as after a broken sync, is told to
// webhooks only the first time.
func TestAnEventIsToldOnceAlthoughSentTwice(t *testing.T) {
	store := host.Store{Dir: t.TempDir()}
	var told []int64
	f := &Fleet{Store: store, nextSeq: map[string]int64{}, OnEvent: func(e event.Event) { told = append(told, e.Seq) }}
	s := &syncer{}
	for _, seq := range []int64{0, 1, 0, 1, 2} {
		e := event.New(event.TurnCompleted, map[string]int{"turn": 1})
		e.Seq, e.Run = seq, "r1"
		if err := f.take("h1", s, hostapi.SyncItem{Type: "event", Event: &e}); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(told, []int64{0, 1, 2}) {
		t.Fatalf("told %v", told)
	}
}
