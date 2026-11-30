package host

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"factory/internal/event"
)

var gcDefaults = GCOptions{Grace: 2 * time.Minute}

func saveRun(t *testing.T, s Store, id, state string, mutate func(*Run)) *Run {
	t.Helper()
	r := &Run{ID: id, Owner: "ada", State: state, Keep: Duration(time.Hour),
		WorkVolume: "factory-" + id + "-work", HomeVolume: "factory-" + id + "-home", Created: time.Now().UTC()}
	if mutate != nil {
		mutate(r)
	}
	if err := s.Save(r); err != nil {
		t.Fatal(err)
	}
	return r
}

func actionsFor(actions []Action, name string) []Action {
	var out []Action
	for _, a := range actions {
		if a.Name == name {
			out = append(out, a)
		}
	}
	return out
}

func TestGCRemovesOrphansOnlyAfterTheGracePeriod(t *testing.T) {
	f := newFakeDocker(t)
	s := Store{Dir: t.TempDir()}
	old, young := time.Now().Add(-time.Hour), time.Now()
	f.addContainer("old-ctr", "ghost", old, true, 0)
	f.addVolume("old-vol", "ghost", old)
	f.addContainer("young-ctr", "ghost", young, true, 0)
	f.addVolume("young-vol", "ghost", young)

	if _, err := GC(context.Background(), s, gcDefaults); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"container:old-ctr", "volume:old-vol"} {
		if !f.wasRemoved(gone) {
			t.Errorf("%s was not removed", gone)
		}
	}
	for _, kept := range []string{"container:young-ctr", "volume:young-vol"} {
		if f.wasRemoved(kept) {
			t.Errorf("%s was removed although it is younger than the grace period", kept)
		}
	}
}

func TestGCEnforcesTheDeadlineWithoutGrace(t *testing.T) {
	f := newFakeDocker(t)
	s := Store{Dir: t.TempDir()}
	run := saveRun(t, s, "r1", StateRunning, func(r *Run) { r.Container = "late" })
	f.addContainer("late", run.ID, time.Now(), true, time.Now().Add(-time.Minute).Unix())

	actions, err := GC(context.Background(), s, gcDefaults)
	if err != nil {
		t.Fatal(err)
	}
	if !f.wasRemoved("container:late") {
		t.Fatalf("container past its deadline survived; actions: %+v", actions)
	}
}

func TestGCLeavesAWorkingRunAlone(t *testing.T) {
	f := newFakeDocker(t)
	s := Store{Dir: t.TempDir()}
	run := saveRun(t, s, "r1", StateRunning, func(r *Run) { r.Container = "busy" })
	f.addContainer("busy", run.ID, time.Now().Add(-time.Hour), true, time.Now().Add(time.Hour).Unix())
	f.addVolume(run.WorkVolume, run.ID, time.Now().Add(-time.Hour))

	actions, err := GC(context.Background(), s, gcDefaults)
	if err != nil || len(actions) != 0 {
		t.Fatalf("GC touched a healthy run: %+v, %v", actions, err)
	}
}

func TestGCDryRunReportsButChangesNothing(t *testing.T) {
	f := newFakeDocker(t)
	s := Store{Dir: t.TempDir()}
	past := time.Now().Add(-time.Minute)
	run := saveRun(t, s, "r1", StateIdle, func(r *Run) { r.ExpiresAt = &past })
	f.addVolume(run.WorkVolume, run.ID, time.Now().Add(-time.Hour))
	f.addContainer("orphan", "ghost", time.Now().Add(-time.Hour), true, 0)

	opts := gcDefaults
	opts.DryRun = true
	actions, err := GC(context.Background(), s, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(actionsFor(actions, "orphan")) != 1 || len(actionsFor(actions, run.ID)) != 1 {
		t.Fatalf("dry run did not report the expected actions: %+v", actions)
	}
	if len(f.removed) != 0 {
		t.Fatalf("dry run removed %v", f.removed)
	}
	if got, _ := s.Load(run.ID); got.State != StateIdle {
		t.Fatalf("dry run changed the run to %q", got.State)
	}
}

func TestGCExpiresARunWhenItsRetentionEnds(t *testing.T) {
	f := newFakeDocker(t)
	s := Store{Dir: t.TempDir()}
	past, future := time.Now().Add(-time.Minute), time.Now().Add(time.Hour)
	done := saveRun(t, s, "done", StateIdle, func(r *Run) { r.ExpiresAt = &past })
	fresh := saveRun(t, s, "fresh", StateFailed, func(r *Run) { r.ExpiresAt = &future })
	for _, r := range []*Run{done, fresh} {
		f.addVolume(r.WorkVolume, r.ID, time.Now().Add(-time.Hour))
		f.addVolume(r.HomeVolume, r.ID, time.Now().Add(-time.Hour))
	}
	if err := os.WriteFile(s.EventsPath(done.ID), []byte("{\"seq\":0,\"type\":\"run.created\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := GC(context.Background(), s, gcDefaults); err != nil {
		t.Fatal(err)
	}
	if !f.wasRemoved("volume:"+done.WorkVolume) || !f.wasRemoved("volume:"+done.HomeVolume) {
		t.Error("the expired run's volumes were not removed")
	}
	if f.wasRemoved("volume:" + fresh.WorkVolume) {
		t.Error("a run inside its retention lost its work state")
	}
	got, err := s.Load(done.ID)
	if err != nil || got.State != StateExpired || got.ExpiredWhy == "" {
		t.Fatalf("expired run record = %+v, %v", got, err)
	}
	// The log survives, and says so itself.
	evs := readEvents(t, s, done.ID)
	if len(evs) != 2 || evs[1].Type != event.RunExpired || evs[1].Seq != 1 || evs[1].Run != done.ID ||
		!strings.Contains(string(evs[1].Data), "retention") {
		t.Errorf("the event log after expiry = %+v", evs)
	}
}

func TestGCMarksARunInterruptedWhenItsSandboxVanished(t *testing.T) {
	newFakeDocker(t)
	s := Store{Dir: t.TempDir()}
	run := saveRun(t, s, "r1", StateRunning, func(r *Run) { r.Container = "gone" })

	// Inside the grace period the run may simply be starting.
	if actions, _ := GC(context.Background(), s, gcDefaults); len(actions) != 0 {
		t.Fatalf("GC acted on a run that just started: %+v", actions)
	}
	opts := gcDefaults
	opts.Grace = 0
	if _, err := GC(context.Background(), s, opts); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Load(run.ID)
	if got.State != StateInterrupted || got.Container != "" || got.ExpiresAt == nil {
		t.Fatalf("run after its sandbox vanished = %+v", got)
	}
}

// A reader of the log alone learns that the turn ended, just as when a
// sandbox ends mid-turn while its host watches.
func TestGCWritesAnInterruptionToTheLog(t *testing.T) {
	newFakeDocker(t)
	s := Store{Dir: t.TempDir()}
	run := saveRun(t, s, "r1", StateWaiting, func(r *Run) { r.Container = "gone" })
	if err := s.appendEvent(run.ID,
		event.New(event.RunCreated, nil),
		event.New(event.TurnStarted, map[string]any{"turn": 1}),
		event.New(event.TurnCompleted, map[string]any{"turn": 1}),
		event.New(event.TurnStarted, map[string]any{"turn": 2}),
		event.New(event.PermissionAsked, map[string]any{"id": "p1"}),
		event.New(event.PermissionAsked, map[string]any{"id": "p2"}),
		event.New(event.RequestResolved, map[string]any{"id": "p1", "outcome": "answered"}),
		event.New(event.TurnStarted, map[string]any{"turn": 3, "joins": true}),
	); err != nil {
		t.Fatal(err)
	}

	opts := gcDefaults
	opts.Grace = 0
	if _, err := GC(context.Background(), s, opts); err != nil {
		t.Fatal(err)
	}
	evs := readEvents(t, s, run.ID)
	for i, e := range evs {
		if e.Seq != int64(i) || e.Run != run.ID {
			t.Fatalf("event %d has seq %d and run %q", i, e.Seq, e.Run)
		}
	}
	added := evs[8:]
	if got := eventTypes(added); !slices.Equal(got, []string{event.RequestResolved, event.TurnFailed, event.TurnFailed, event.SandboxStopped}) {
		t.Fatalf("GC wrote %v", got)
	}
	var withdrawn event.Resolved
	_ = json.Unmarshal(added[0].Data, &withdrawn)
	if withdrawn.ID != "p2" || withdrawn.Outcome != "withdrawn" {
		t.Errorf("request.resolved = %s", added[0].Data)
	}
	for i, turn := range []int{2, 3} {
		var d struct {
			Turn      int    `json:"turn"`
			Message   string `json:"message"`
			ErrorKind string `json:"errorKind"`
		}
		_ = json.Unmarshal(added[1+i].Data, &d)
		if d.Turn != turn || d.ErrorKind != "interrupted" || d.Message == "" {
			t.Errorf("turn.failed = %s, want turn %d", added[1+i].Data, turn)
		}
	}
	if !strings.Contains(string(added[3].Data), `"state":"interrupted"`) {
		t.Errorf("sandbox.stopped = %s", added[3].Data)
	}

	// Once marked, the run is left alone: nothing is written twice.
	if _, err := GC(context.Background(), s, opts); err != nil {
		t.Fatal(err)
	}
	if n := len(readEvents(t, s, run.ID)); n != len(evs) {
		t.Errorf("a second cleanup wrote %d more events", n-len(evs))
	}
}

func TestGCDryRunWritesNoEvents(t *testing.T) {
	newFakeDocker(t)
	s := Store{Dir: t.TempDir()}
	past := time.Now().Add(-time.Minute)
	saveRun(t, s, "gone", StateRunning, func(r *Run) { r.Container = "gone" })
	saveRun(t, s, "old", StateIdle, func(r *Run) { r.ExpiresAt = &past })

	opts := gcDefaults
	opts.Grace, opts.DryRun = 0, true
	actions, err := GC(context.Background(), s, opts)
	if err != nil || len(actions) == 0 {
		t.Fatalf("dry run = %+v, %v", actions, err)
	}
	for _, id := range []string{"gone", "old"} {
		if n := s.eventCount(id); n != 0 {
			t.Errorf("a dry run wrote %d events for %s", n, id)
		}
	}
}

func TestGCNeverExpiresARunWithALiveSandbox(t *testing.T) {
	f := newFakeDocker(t)
	s := Store{Dir: t.TempDir()}
	past := time.Now().Add(-time.Minute)
	run := saveRun(t, s, "r1", StateIdle, func(r *Run) { r.ExpiresAt, r.Container = &past, "awake" })
	f.addContainer("awake", run.ID, time.Now().Add(-time.Hour), true, time.Now().Add(time.Hour).Unix())
	f.addVolume(run.WorkVolume, run.ID, time.Now().Add(-time.Hour))

	actions, err := GC(context.Background(), s, gcDefaults)
	if err != nil || len(actions) != 0 {
		t.Fatalf("GC acted on a run whose sandbox is awake: %+v, %v", actions, err)
	}
}
