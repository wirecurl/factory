package host

import (
	"context"
	"maps"
	"testing"

	"factory/internal/event"
)

var carefulKit = map[string]string{"CLAUDE.md": "Work carefully."}

func profiledRun(owner string) TurnOptions {
	o := newRun(owner)
	o.Profile, o.Kit = "p-builder", map[string]string{"CLAUDE.md": "Build."}
	return o
}

func TestAnotherProfileRestartsAnIdleSandbox(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	run, _ := prompt(t, m, profiledRun("ada"), "hello")

	got, err := m.SetProfile(run.ID, ProfileChange{Profile: "p-careful", Kit: carefulKit, Name: "Careful", From: "Builder", By: "ada"})
	if err != nil || got.Profile != "p-careful" || !maps.Equal(got.Kit, carefulKit) {
		t.Fatalf("switch = %+v, %v", got, err)
	}
	m.Wait(run.ID)
	if d := lastOf(t, m, run.ID, event.SandboxStopped); d["reason"] != profileRestart {
		t.Fatalf("sandbox.stopped = %v", d)
	}
	d := lastOf(t, m, run.ID, event.ProfileChanged)
	if d["profile"] != "Careful" || d["from"] != "Builder" || d["by"] != "ada" || d["restart"] != "now" {
		t.Fatalf("profile.changed = %v", d)
	}
	// The session goes on in the next sandbox.
	stored, _ := m.Store.Load(run.ID)
	if stored.SessionID == "" || stored.Profile != "p-careful" {
		t.Fatalf("after the restart the run has session %q, profile %q", stored.SessionID, stored.Profile)
	}
}

func TestAnotherProfileWhileTheAgentWorksWaitsForTheTurn(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	o := profiledRun("ada")
	o.Prompt = "hang"
	run, done, err := m.Prompt(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}

	got, err := m.SetProfile(run.ID, ProfileChange{Profile: "p-careful", Kit: carefulKit})
	if err != nil || got.Profile != "p-builder" {
		t.Fatalf("during the turn the run must keep its profile: %+v, %v", got, err)
	}
	if d := lastOf(t, m, run.ID, event.ProfileChanged); d["restart"] != "after the turn" {
		t.Fatalf("profile.changed = %v", d)
	}

	if err := m.Cancel(run.ID); err != nil {
		t.Fatal(err)
	}
	awaitTurn(t, done)
	m.Wait(run.ID)
	stored, _ := m.Store.Load(run.ID)
	if stored.Profile != "p-careful" || !maps.Equal(stored.Kit, carefulKit) {
		t.Fatalf("after the turn the run has %s %v", stored.Profile, stored.Kit)
	}
	if d := lastOf(t, m, run.ID, event.SandboxStopped); d["reason"] != profileRestart {
		t.Fatalf("sandbox.stopped = %v", d)
	}
}

func TestAnotherProfileForASleepingRun(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	run, _ := prompt(t, m, profiledRun("ada"), "hello")
	m.Stop(run.ID, "test")
	m.Wait(run.ID)
	before := count(eventTypes(readEvents(t, m.Store, run.ID)), event.SandboxStopped)

	got, err := m.SetProfile(run.ID, ProfileChange{Profile: "p-careful", Kit: carefulKit, Name: "Careful"})
	if err != nil || got.Profile != "p-careful" {
		t.Fatalf("switch = %+v, %v", got, err)
	}
	if d := lastOf(t, m, run.ID, event.ProfileChanged); d["profile"] != "Careful" || d["restart"] != nil {
		t.Fatalf("profile.changed = %v", d)
	}
	if n := count(eventTypes(readEvents(t, m.Store, run.ID)), event.SandboxStopped); n != before {
		t.Fatalf("a sleeping run's switch stopped a sandbox: %d, was %d", n, before)
	}
	if _, err := m.SetProfile(run.ID, ProfileChange{}); err == nil {
		t.Fatal("a switch to no profile was taken")
	}
}
