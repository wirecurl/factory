package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"factory/internal/event"
	"factory/internal/fleet"
	"factory/internal/host"
)

// fakeDockerCLI puts a docker command first on PATH that knows no
// containers or volumes and does whatever else it is asked.
func fakeDockerCLI(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// writeLog writes a run's event log on the host, one event per type.
func writeLog(t *testing.T, s host.Store, run string, types ...string) {
	t.Helper()
	var b []byte
	for i, typ := range types {
		e := event.New(typ, map[string]any{"turn": 1})
		e.Seq, e.Run = int64(i), run
		line, _ := json.Marshal(e)
		b = append(append(b, line...), '\n')
	}
	if err := os.MkdirAll(filepath.Dir(s.EventsPath(run)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.EventsPath(run), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// readLog returns a run's event log.
func readLog(t *testing.T, s host.Store, run string) []event.Event {
	t.Helper()
	b, err := os.ReadFile(s.EventsPath(run))
	if err != nil {
		t.Fatal(err)
	}
	var evs []event.Event
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var e event.Event
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("bad line %q: %v", line, err)
		}
		evs = append(evs, e)
	}
	return evs
}

// When cleanup finds a run whose sandbox vanished mid-turn, the turn's end
// reaches the central log, gapless, and is told to webhooks once.
func TestCleanupReachesTheCentralLogAndWebhooks(t *testing.T) {
	fakeDockerCLI(t)
	var mu sync.Mutex
	var told []event.Event
	e := newEnvWith(t, func(f *fleet.Fleet) {
		f.OnEvent = func(ev event.Event) {
			mu.Lock()
			told = append(told, ev)
			mu.Unlock()
		}
	})
	run := &host.Run{ID: "20260101-000000-abcdef", Owner: "Ada", State: host.StateRunning, Container: "gone", Turns: 1,
		Keep: host.Duration(time.Hour)}
	writeLog(t, e.hostStore, run.ID, event.RunCreated, event.TurnStarted)
	if err := e.hostStore.Save(run); err != nil {
		t.Fatal(err)
	}
	e.waitFor(t, "the run is mirrored", func() bool { return e.central.EventCount(run.ID) == 2 })

	if status, text := do(t, "POST", e.ts.URL+"/api/gc", ""); status != 200 || !strings.Contains(text, "mark interrupted") {
		t.Fatalf("gc: %d %s", status, text)
	}
	e.waitFor(t, "the interruption is mirrored", func() bool {
		r, err := e.central.Load(run.ID)
		return err == nil && r.State == host.StateInterrupted && e.central.EventCount(run.ID) == 4
	})
	evs := readLog(t, e.central, run.ID)
	for i, ev := range evs {
		if ev.Seq != int64(i) {
			t.Fatalf("central event %d has seq %d", i, ev.Seq)
		}
	}
	if evs[2].Type != event.TurnFailed || evs[3].Type != event.SandboxStopped {
		t.Fatalf("central log ends with %s, %s", evs[2].Type, evs[3].Type)
	}
	e.waitFor(t, "the events are told", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(told) == 4
	})
	mu.Lock()
	defer mu.Unlock()
	var seqs []int64
	for _, ev := range told {
		seqs = append(seqs, ev.Seq)
	}
	if !slices.Equal(seqs, []int64{0, 1, 2, 3}) || told[2].Type != event.TurnFailed {
		t.Fatalf("told %v", seqs)
	}
}
