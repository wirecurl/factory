package host

import (
	"context"
	"strings"
	"testing"
	"time"

	"factory/internal/event"
)

func TestCleanupNeverExpiresAStandingRun(t *testing.T) {
	f := newFakeDocker(t)
	s := Store{Dir: t.TempDir()}
	past := time.Now().Add(-time.Hour)
	// A record from before it stood, with a retention that ran out, and
	// one idle for long, the first to go when the disk fills up.
	standing := saveRun(t, s, "standing", StateIdle, func(r *Run) { r.Standing, r.ExpiresAt, r.Updated = true, &past, past })
	other := saveRun(t, s, "other", StateIdle, nil)
	for _, r := range []*Run{standing, other} {
		f.addVolume(r.WorkVolume, r.ID, past)
	}
	opts := gcDefaults
	opts.MinFree, opts.DockerRoot = 1<<62, t.TempDir()
	if _, err := GC(context.Background(), s, opts); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Load(standing.ID); got.State != StateIdle || f.wasRemoved("volume:"+standing.WorkVolume) {
		t.Fatalf("the standing run expired: %+v", got)
	}
	if got, _ := s.Load(other.ID); got.State != StateExpired || !strings.HasPrefix(got.ExpiredWhy, "disk pressure") {
		t.Fatalf("disk pressure spared the other run: %+v", got)
	}
}

func TestCleanupLeavesAStandingRunsSandboxPastItsDeadlineToItsTurn(t *testing.T) {
	f := newFakeDocker(t)
	s := Store{Dir: t.TempDir()}
	late := time.Now().Add(-time.Minute).Unix()
	working := saveRun(t, s, "working", StateRunning, func(r *Run) { r.Standing, r.Container = true, "working-ctr" })
	idle := saveRun(t, s, "idle", StateIdle, func(r *Run) { r.Standing, r.Container = true, "idle-ctr" })
	f.addContainer("working-ctr", working.ID, time.Now().Add(-time.Hour), true, late)
	f.addContainer("idle-ctr", idle.ID, time.Now().Add(-time.Hour), true, late)
	if _, err := GC(context.Background(), s, gcDefaults); err != nil {
		t.Fatal(err)
	}
	if f.wasRemoved("container:working-ctr") {
		t.Fatal("cleanup ended a standing run's sandbox in a turn")
	}
	if !f.wasRemoved("container:idle-ctr") {
		t.Fatal("an idle standing run's sandbox outlived its deadline")
	}
}

func TestAStandingRunsSandboxOutlivesItsLifetimeUntilTheTurnEnds(t *testing.T) {
	set := awake(DefaultSettings())
	set.MaxLifetime = Duration(300 * time.Millisecond)
	m, _ := newTestManager(t, set)
	o := newRun("ada")
	o.Standing, o.Prompt = true, "hang"
	run, done, err := m.Prompt(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(600 * time.Millisecond)
	if m.liveSandbox(run.ID) == nil {
		t.Fatal("the lifetime ended a standing run's sandbox in a turn")
	}
	if err := m.Cancel(run.ID); err != nil {
		t.Fatal(err)
	}
	awaitTurn(t, done)
	waitFor(t, "the sandbox to end after the turn", func() bool { return m.liveSandbox(run.ID) == nil })
	evs := readEvents(t, m.Store, run.ID)
	last := evs[len(evs)-1]
	if last.Type != event.SandboxStopped || !strings.Contains(string(last.Data), "maximum lifetime") || strings.Contains(string(last.Data), "expiresAt") {
		t.Fatalf("last event = %s %s", last.Type, last.Data)
	}
	if got, _ := m.Store.Load(run.ID); got.ExpiresAt != nil || got.State != StateIdle {
		t.Fatalf("after the turn: %+v", got)
	}

	// Another run's sandbox ends when its lifetime does, turn or not.
	o = newRun("ada")
	o.Prompt = "hang"
	other, done, err := m.Prompt(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if err := awaitTurn(t, done); err == nil {
		t.Fatal("the turn outlived the sandbox's lifetime")
	}
	waitFor(t, "the other sandbox to end", func() bool { return m.liveSandbox(other.ID) == nil })
}

func TestARunStandsAndStopsStandingWithWhoDidIt(t *testing.T) {
	set := DefaultSettings()
	m, _ := newTestManager(t, set)
	run, err := prompt(t, m, newRun("ada"), "hello")
	if err != nil {
		t.Fatal(err)
	}
	m.Stop(run.ID, "test")
	never := Never
	// "never" is for standing runs only.
	if got, err := m.Update(run.ID, false, nil, &never); err != nil || got.Keep != set.Keep || got.ExpiresAt == nil {
		t.Fatalf("keep never on a run that does not stand: %+v, %v", got, err)
	}
	got, err := m.SetStanding(run.ID, StandingChange{Standing: true, By: "Ada"})
	if err != nil || !got.Standing || got.ExpiresAt != nil {
		t.Fatalf("standing: %+v, %v", got, err)
	}
	if got, err = m.Update(run.ID, false, nil, &never); err != nil || got.Keep != Never || got.ExpiresAt != nil {
		t.Fatalf("keep never on a standing run: %+v, %v", got, err)
	}
	// Asking again changes nothing and records nothing.
	if _, err := m.SetStanding(run.ID, StandingChange{Standing: true, By: "Bob"}); err != nil {
		t.Fatal(err)
	}
	got, err = m.SetStanding(run.ID, StandingChange{Standing: false, By: "Bob"})
	if err != nil || got.Standing || got.Keep != set.Keep || got.ExpiresAt == nil || time.Until(*got.ExpiresAt) < time.Duration(set.Keep)-time.Minute {
		t.Fatalf("no longer standing: %+v, %v", got, err)
	}
	var changes []string
	for _, e := range readEvents(t, m.Store, run.ID) {
		if e.Type == event.StandingChanged {
			changes = append(changes, string(e.Data))
		}
	}
	if strings.Join(changes, " ") != `{"by":"Ada","standing":true} {"by":"Bob","standing":false}` {
		t.Fatalf("changes = %v", changes)
	}

	// A new standing run never gets an expiry.
	o := newRun("ada")
	o.Standing, o.Keep = true, &never
	fresh, err := prompt(t, m, o, "hello")
	if err != nil {
		t.Fatal(err)
	}
	m.Stop(fresh.ID, "test")
	if got, _ := m.Store.Load(fresh.ID); !got.Standing || got.Keep != Never || got.ExpiresAt != nil {
		t.Fatalf("new standing run = %+v", got)
	}
}
