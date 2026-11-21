package host

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"testing"

	"factory/internal/event"
)

var (
	subscriptionEnv = map[string]string{"CLAUDE_CODE_OAUTH_TOKEN": "placeholder"}
	apiKeyEnv       = map[string]string{"ANTHROPIC_API_KEY": "placeholder"}
)

func subscriptionRun(owner string) TurnOptions {
	o := newRun(owner)
	o.Credential, o.Env = "c-sub", maps.Clone(subscriptionEnv)
	return o
}

func lastOf(t *testing.T, m *Manager, id, typ string) map[string]any {
	t.Helper()
	var d map[string]any
	for _, e := range readEvents(t, m.Store, id) {
		if e.Type == typ {
			d = map[string]any{}
			_ = json.Unmarshal(e.Data, &d)
		}
	}
	if d == nil {
		t.Fatalf("no %s in the run's log", typ)
	}
	return d
}

func TestSwitchingToTheSameKindTakesEffectAtOnce(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	run, _ := prompt(t, m, subscriptionRun("ada"), "hello")

	got, err := m.SetCredential(run.ID, CredentialChange{Credential: "c-sub2", Env: maps.Clone(subscriptionEnv), Name: "Team", From: "Max", By: "ada"})
	if err != nil || got.Credential != "c-sub2" {
		t.Fatalf("switch = %+v, %v", got, err)
	}
	if m.liveSandbox(run.ID) == nil {
		t.Fatal("the sandbox ended, though the agent reads the same variable")
	}
	d := lastOf(t, m, run.ID, event.CredentialChanged)
	if d["credential"] != "Team" || d["from"] != "Max" || d["by"] != "ada" || d["restart"] != nil {
		t.Fatalf("credential.changed = %v", d)
	}
}

func TestSwitchingKindRestartsAnIdleSandbox(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	run, _ := prompt(t, m, subscriptionRun("ada"), "hello")

	got, err := m.SetCredential(run.ID, CredentialChange{Credential: "c-key", Env: maps.Clone(apiKeyEnv)})
	if err != nil || got.Credential != "c-key" || !maps.Equal(got.Env, apiKeyEnv) {
		t.Fatalf("switch = %+v, %v", got, err)
	}
	m.Wait(run.ID)
	if d := lastOf(t, m, run.ID, event.SandboxStopped); d["reason"] != restartReason {
		t.Fatalf("sandbox.stopped = %v", d)
	}
	if d := lastOf(t, m, run.ID, event.CredentialChanged); d["restart"] != "now" {
		t.Fatalf("credential.changed = %v", d)
	}
	// The next message starts a sandbox for the new kind.
	if _, err := prompt(t, m, TurnOptions{RunID: run.ID, Credential: "c-key", Env: maps.Clone(apiKeyEnv)}, "again"); err != nil {
		t.Fatal(err)
	}
	sb := m.liveSandbox(run.ID)
	sb.mu.Lock()
	env := sb.env
	sb.mu.Unlock()
	if !maps.Equal(env, apiKeyEnv) {
		t.Fatalf("the new sandbox got %v", env)
	}
}

func TestSwitchingKindWhileTheAgentWorksWaitsForTheTurn(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	o := subscriptionRun("ada")
	o.Prompt = "hang"
	run, done, err := m.Prompt(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}

	got, err := m.SetCredential(run.ID, CredentialChange{Credential: "c-key", Env: maps.Clone(apiKeyEnv)})
	if err != nil || got.Credential != "c-sub" {
		t.Fatalf("during the turn the run must keep its credential: %+v, %v", got, err)
	}
	if d := lastOf(t, m, run.ID, event.CredentialChanged); d["restart"] != "after the turn" {
		t.Fatalf("credential.changed = %v", d)
	}
	// A message of the old kind may still join the turn; one of the new
	// kind cannot, since the agent cannot change how it signs in mid-turn.
	if _, _, err := m.Prompt(context.Background(), TurnOptions{RunID: run.ID, Prompt: "more", Credential: "c-key", Env: maps.Clone(apiKeyEnv)}); !errors.Is(err, ErrSwitchBusy) {
		t.Fatalf("a message with the new kind during the turn: %v", err)
	}

	if err := m.Cancel(run.ID); err != nil {
		t.Fatal(err)
	}
	awaitTurn(t, done)
	m.Wait(run.ID)
	stored, _ := m.Store.Load(run.ID)
	if stored.Credential != "c-key" || !maps.Equal(stored.Env, apiKeyEnv) {
		t.Fatalf("after the turn the run has %s %v", stored.Credential, stored.Env)
	}
	if d := lastOf(t, m, run.ID, event.SandboxStopped); d["reason"] != restartReason {
		t.Fatalf("sandbox.stopped = %v", d)
	}
}

func TestAMessageWithAnotherKindStartsANewSandbox(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	run, _ := prompt(t, m, subscriptionRun("ada"), "hello")
	if _, err := prompt(t, m, TurnOptions{RunID: run.ID, Credential: "c-key", Env: maps.Clone(apiKeyEnv)}, "go on"); err != nil {
		t.Fatal(err)
	}
	types := eventTypes(readEvents(t, m.Store, run.ID))
	if count(types, event.SandboxStarted) != 2 || count(types, event.TurnCompleted) != 2 {
		t.Fatalf("events = %v", types)
	}
}

func TestSwitchingTheCredentialOfASleepingRun(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	run, _ := prompt(t, m, subscriptionRun("ada"), "hello")
	m.Stop(run.ID, "test")

	got, err := m.SetCredential(run.ID, CredentialChange{Credential: "c-key", Env: maps.Clone(apiKeyEnv), Name: "Team key"})
	if err != nil || got.Credential != "c-key" {
		t.Fatalf("switch = %+v, %v", got, err)
	}
	if d := lastOf(t, m, run.ID, event.CredentialChanged); d["credential"] != "Team key" {
		t.Fatalf("credential.changed = %v", d)
	}
	if _, err := m.SetCredential(run.ID, CredentialChange{}); err == nil {
		t.Fatal("a switch without a credential was accepted")
	}
}
