package host

import (
	"encoding/json"
	"net"
	"testing"
	"time"

	"factory/internal/event"
)

func appStops(t *testing.T, m *Manager, id string) []event.App {
	t.Helper()
	var out []event.App
	for _, e := range readEvents(t, m.Store, id) {
		if e.Type == event.AppStopped {
			var a event.App
			_ = json.Unmarshal(e.Data, &a)
			out = append(out, a)
		}
	}
	return out
}

func TestWhatTheAgentStartedStopsAfterItsTurn(t *testing.T) {
	old := tidyAfter
	tidyAfter = 100 * time.Millisecond
	t.Cleanup(func() { tidyAfter = old })
	m, _ := newTestManager(t, awake(DefaultSettings()))
	run, err := prompt(t, m, newRun("ada"), "ask for the app")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the app is stopped after the turn", func() bool { return len(appStops(t, m, run.ID)) == 1 })
	got, _ := m.Store.Load(run.ID)
	if got.App == nil || got.App.State != "stopped" {
		t.Fatalf("app = %+v", got.App)
	}
	if s := appStops(t, m, run.ID)[0]; s.By != "agent" || s.Reason == "" {
		t.Fatalf("app.stopped = %+v", s)
	}
}

func TestWhatSomeoneLooksAtStays(t *testing.T) {
	old := tidyAfter
	tidyAfter = 100 * time.Millisecond
	t.Cleanup(func() { tidyAfter = old })
	m, _ := newTestManager(t, awake(DefaultSettings()))
	run, err := prompt(t, m, newRun("ada"), "ask for the app")
	if err != nil {
		t.Fatal(err)
	}
	// Someone has the preview open.
	a, b := net.Pipe()
	defer b.Close()
	conn := m.liveSandbox(run.ID).watchPreview(a)
	time.Sleep(4 * tidyAfter)
	if n := len(appStops(t, m, run.ID)); n != 0 {
		t.Fatalf("%d stops while the preview was open", n)
	}
	// Closing it counts as a visit after the turn: it still stays.
	conn.Close()
	time.Sleep(4 * tidyAfter)
	if n := len(appStops(t, m, run.ID)); n != 0 {
		t.Fatalf("%d stops after a visit", n)
	}
	sb := m.liveSandbox(run.ID)
	sb.mu.Lock()
	app := sb.app
	sb.mu.Unlock()
	if !app {
		t.Fatal("the app is not noted as running")
	}
}
