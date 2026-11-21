package fleet

import (
	"context"
	"errors"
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

func TestVisitToASleepingRunWithoutWakeOnVisit(t *testing.T) {
	run := &host.Run{ID: "r1", State: host.StateIdle, Services: []host.Service{{Port: 3000, Command: "npm run dev"}}}
	f := visitFleet(t, host.DefaultSettings(), run)
	if err := f.visitWake("r1"); !errors.Is(err, host.ErrAsleep) {
		t.Fatalf("visit = %v, want ErrAsleep", err)
	}
	if err := f.visitWake("missing"); !errors.Is(err, host.ErrAsleep) {
		t.Fatalf("visit to an unknown run = %v, want ErrAsleep", err)
	}
}

func TestVisitWakesTheRunAndReportsAFailedWake(t *testing.T) {
	set := host.DefaultSettings()
	set.WakeOnVisit = true
	run := &host.Run{ID: "r1", State: host.StateIdle, Services: []host.Service{{Port: 3000, Command: "npm run dev"}}}
	f := visitFleet(t, set, run)

	if err := f.visitWake("r1"); !errors.Is(err, host.ErrWaking) {
		t.Fatalf("first visit = %v, want ErrWaking", err)
	}
	// The run has no host here, so the wake fails; the next visitor learns
	// why instead of starting another one.
	deadline := time.Now().Add(5 * time.Second)
	for {
		err := f.visitWake("r1")
		if errors.Is(err, host.ErrWakeFailed) {
			break
		}
		if !errors.Is(err, host.ErrWaking) || time.Now().After(deadline) {
			t.Fatalf("visit after the wake failed = %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
