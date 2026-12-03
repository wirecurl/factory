package fleet

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"factory/internal/host"
)

func TestVisitGateWakesARunAtMostOnceAMinute(t *testing.T) {
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	g := &visitGate{now: func() time.Time { return now }}

	if start, _ := g.begin("r1"); !start {
		t.Fatal("the first visit did not start a wake")
	}
	if start, last := g.begin("r1"); start || last.done {
		t.Fatal("a second wake started while the first was running")
	}
	if start, _ := g.begin("r2"); !start {
		t.Fatal("another run was held back")
	}

	g.finish("r1", errors.New("no credential"))
	now = now.Add(30 * time.Second)
	if start, last := g.begin("r1"); start || last.err == nil {
		t.Fatalf("within a minute of a failed wake: start=%v last=%+v", start, last)
	}
	now = now.Add(visitRetry)
	if start, _ := g.begin("r1"); !start {
		t.Fatal("no new wake after a minute")
	}
}

// visitFleet is a fleet without hosts: every wake fails, which is enough to
// follow what a visitor sees.
func visitFleet(t *testing.T, set host.Settings, run *host.Run) *Fleet {
	t.Helper()
	store := host.Store{Dir: t.TempDir()}
	if err := store.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	if run != nil {
		if err := store.Put(run); err != nil {
			t.Fatal(err)
		}
	}
	return &Fleet{Store: store, Ctx: context.Background()}
}

func TestVisitToASleepingRunThatSaysNo(t *testing.T) {
	off := false
	run := &host.Run{ID: "r1", State: host.StateIdle, WakeOnVisit: &off, Services: []host.Service{{Port: 3000, Command: "npm run dev"}}}
	f := visitFleet(t, host.DefaultSettings(), run)
	for _, start := range []bool{false, true} {
		if err := f.visitWake("r1", start); !errors.Is(err, host.ErrAsleep) || errors.Is(err, host.ErrCanStart) {
			t.Fatalf("visit (start %v) = %v, want ErrAsleep alone", start, err)
		}
	}
	if err := f.visitWake("missing", true); !errors.Is(err, host.ErrAsleep) {
		t.Fatalf("visit to an unknown run = %v, want ErrAsleep", err)
	}
}

func TestOpeningAPreviewOnlyOffersToWakeTheRun(t *testing.T) {
	run := &host.Run{ID: "r1", State: host.StateIdle, Services: []host.Service{{Port: 3000, Command: "npm run dev"}}}
	f := visitFleet(t, host.DefaultSettings(), run)
	for range 3 {
		if err := f.visitWake("r1", false); !errors.Is(err, host.ErrAsleep) || !errors.Is(err, host.ErrCanStart) {
			t.Fatalf("visit = %v, want ErrAsleep with ErrCanStart", err)
		}
	}
	if _, ok := f.visits.peek("r1"); ok {
		t.Fatal("opening the preview started a wake")
	}
}

func TestVisitWakesTheRunAndReportsAFailedWake(t *testing.T) {
	run := &host.Run{ID: "r1", State: host.StateIdle, Services: []host.Service{{Port: 3000, Command: "npm run dev"}}}
	f := visitFleet(t, host.DefaultSettings(), run)

	if err := f.visitWake("r1", true); !errors.Is(err, host.ErrWaking) {
		t.Fatalf("asking to start = %v, want ErrWaking", err)
	}
	// The run has no host here, so the wake fails; the next visitor learns
	// why instead of starting another one.
	deadline := time.Now().Add(5 * time.Second)
	for {
		err := f.visitWake("r1", false)
		if errors.Is(err, host.ErrWakeFailed) {
			break
		}
		if !errors.Is(err, host.ErrWaking) || time.Now().After(deadline) {
			t.Fatalf("visit after the wake failed = %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := f.visitWake("r1", true); !errors.Is(err, host.ErrWakeFailed) {
		t.Fatalf("asking again within the minute = %v, want ErrWakeFailed", err)
	}
}

func TestAVisitDoesNotWakeARunWhoseSandboxCrashed(t *testing.T) {
	run := &host.Run{ID: "r1", State: host.StateFailed, Services: []host.Service{{Port: 3000, Command: "npm run dev"}},
		Crash: &host.Crash{Cause: "memory", Message: "The sandbox ran out of memory."}}
	f := visitFleet(t, host.DefaultSettings(), run)
	for _, start := range []bool{false, true} {
		err := f.visitWake("r1", start)
		if !errors.Is(err, host.ErrCrashed) || errors.Is(err, host.ErrCanStart) || !strings.Contains(err.Error(), "out of memory") {
			t.Fatalf("visit (start %v) = %v, want ErrCrashed with the reason", start, err)
		}
	}
	if _, ok := f.visits.peek("r1"); ok {
		t.Fatal("a visit started a wake of a crashed run")
	}
}

func TestVisitToAnAwakeRunStartsItsApp(t *testing.T) {
	nothing := &host.PortError{Msg: "nothing listens on port 3000"}
	run := &host.Run{ID: "r1", State: host.StateIdle, App: &host.AppState{State: "started", File: "factory.yml"}}
	f := visitFleet(t, host.DefaultSettings(), run)
	err := f.visitStart("r1", nothing, false)
	var pe *host.PortError
	if !errors.As(err, &pe) || !errors.Is(err, host.ErrCanStart) {
		t.Fatalf("opening the preview = %v, want the port's error with ErrCanStart", err)
	}
	if err := f.visitStart("r1", nothing, true); !errors.Is(err, host.ErrAppStarting) {
		t.Fatalf("asking to start = %v, want ErrAppStarting", err)
	}

	// Without anything to start the visitor sees what the port said.
	bare := &host.Run{ID: "r2", State: host.StateIdle}
	f = visitFleet(t, host.DefaultSettings(), bare)
	if err := f.visitStart("r2", nothing, true); err != error(nothing) {
		t.Fatalf("visit to a run without an app = %v", err)
	}

	// A failed start is told, and the visitor may try again.
	failed := &host.Run{ID: "r3", State: host.StateIdle, Services: []host.Service{{Port: 3000, Command: "npm run dev"}},
		App: &host.AppState{State: "failed", Stage: "setup", Setup: "make setup", Code: 2, Output: "one\ntwo\nmissing uv\n"}}
	f = visitFleet(t, host.DefaultSettings(), failed)
	err = f.visitStart("r3", nothing, false)
	if !errors.Is(err, host.ErrAppFailed) || !errors.Is(err, host.ErrCanStart) || !strings.Contains(err.Error(), "make setup") || !strings.Contains(err.Error(), "missing uv") {
		t.Fatalf("visit after a failed setup = %v", err)
	}
}
