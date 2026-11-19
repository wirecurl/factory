package host

import (
	"context"
	"os"
	"testing"
	"time"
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
	if s.eventCount(done.ID) != 1 {
		t.Error("the event log did not survive expiry")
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
