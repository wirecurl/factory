package profile

import (
	"path/filepath"
	"testing"

	"factory/internal/library"
)

// bare is a store with one plain worker profile and nothing shipped.
func bare(t *testing.T) (*Store, string, Profile) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "profiles.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s.list = nil
	first, err := s.Put(Profile{Name: "Claude Code", Role: Worker, Agent: "claude-code"})
	if err != nil || !first.Default {
		t.Fatalf("first profile = %+v %v", first, err)
	}
	return s, path, first
}

func TestEachRoleKeepsADefault(t *testing.T) {
	s, path, first := bare(t)
	if _, err := s.Pick("", Advisor); err == nil {
		t.Fatal("an advisor default without advisor profiles")
	}

	opus, err := s.Put(Profile{Name: " Opus, careful ", Role: Worker, Agent: "claude-code", Default: true,
		Config: map[string]string{"model": "opus", "effort": "high", "mode": "default", "x": ""}})
	if err != nil {
		t.Fatal(err)
	}
	if opus.Name != "Opus, careful" || opus.Config["x"] != "" && len(opus.Config) != 3 {
		t.Fatalf("cleaned = %+v", opus)
	}
	if p, _ := s.Pick("", Worker); p.ID != opus.ID {
		t.Fatalf("default = %s", p.Name)
	}
	adv, err := s.Put(Profile{Name: "Second opinion", Role: Advisor, Agent: "claude-code"})
	if err != nil || !adv.Default || adv.Cadence != "turn" || adv.Strictness != "normal" {
		t.Fatalf("advisor = %+v %v", adv, err)
	}
	if _, err := s.Put(Profile{Name: "x", Role: "boss", Agent: "claude-code"}); err == nil {
		t.Fatal("unknown role taken")
	}
	if _, err := s.Put(Profile{Name: "x", Role: Worker, Agent: "nobody"}); err == nil {
		t.Fatal("unknown agent taken")
	}

	// Removing the default hands it on; the last worker stays.
	if err := s.Remove(opus.ID); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.Pick("", Worker); p.ID != first.ID || !p.Default {
		t.Fatalf("after removing the default: %+v", p)
	}
	if err := s.Remove(first.ID); err == nil {
		t.Fatal("the last worker profile was removed")
	}

	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.List()) != 2 {
		t.Fatalf("stored = %+v", again.List())
	}
}

func TestRolesJoinByDefaultOrByChoice(t *testing.T) {
	s, _, _ := bare(t)
	adv, _ := s.Put(Profile{Name: "GPT second opinion", Role: Advisor, Agent: "claude-code"})
	other, _ := s.Put(Profile{Name: "Strict", Role: Advisor, Agent: "claude-code"})
	worker, _ := s.Pick("", Worker)

	// Off by default: a run gets no advisor unless it asks for one.
	if got, _ := s.Join(nil); len(got) != 0 {
		t.Fatalf("off by default: %v", got)
	}
	if got, _ := s.Join(map[string]string{Advisor: other.ID}); got[Advisor] != other.ID {
		t.Fatalf("asked for one: %v", got)
	}
	if err := s.SetRole(Advisor, true); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Join(nil); got[Advisor] != adv.ID {
		t.Fatalf("on by default: %v", got)
	}
	if got, _ := s.Join(map[string]string{Advisor: ""}); len(got) != 0 {
		t.Fatalf("turned off for one run: %v", got)
	}
	if _, err := s.Join(map[string]string{Advisor: worker.ID}); err == nil {
		t.Fatal("a worker profile taken as advisor")
	}
	if err := s.SetRole(Worker, false); err == nil {
		t.Fatal("the worker was turned off")
	}
	again, _ := Open(s.path)
	if !again.Roles()[Advisor].On {
		t.Fatal("the setting was not kept")
	}
}

func TestShippedProfilesArriveAndStayCurrent(t *testing.T) {
	shipped := library.ShippedFiles("profiles")
	if len(shipped) == 0 {
		t.Skip("no shipped profiles")
	}
	lib, err := library.Open(filepath.Join(t.TempDir(), "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "profiles.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Seed(lib); err != nil {
		t.Fatal(err)
	}
	if len(s.List()) != len(shipped) {
		t.Fatalf("seeded %d of %d", len(s.List()), len(shipped))
	}
	if _, err := s.Pick("", Worker); err != nil {
		t.Fatal("no default worker on a new server")
	}
	for _, p := range MarkChanged(s.List(), lib) {
		if p.Changed || p.Builtin == "" || p.Shipped == "" {
			t.Fatalf("fresh shipped profile looks changed: %+v", p)
		}
	}

	// One changed here, one deleted, one left alone; then Factory ships
	// new texts.
	list := s.List()
	changed, deleted, alone := list[0], list[1], list[len(list)-1]
	changed.Instructions = "Mine."
	if _, err := s.Put(changed); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(deleted.ID); err != nil && deleted.Role != Worker {
		t.Fatal(err)
	}
	s.mu.Lock()
	for _, p := range s.list {
		if p.ID == alone.ID {
			p.Instructions = "older shipped text"
			p.Shipped = p.sum()
		}
	}
	_ = s.saveLocked()
	s.mu.Unlock()

	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := again.Seed(lib); err != nil {
		t.Fatal(err)
	}
	for _, p := range again.List() {
		switch p.ID {
		case changed.ID:
			if p.Instructions != "Mine." {
				t.Fatal("a profile changed here was overwritten")
			}
		case alone.ID:
			if p.Instructions == "older shipped text" {
				t.Fatal("an untouched profile kept the old text")
			}
		case deleted.ID:
			t.Fatal("a deleted profile came back")
		}
	}
	if back, err := again.ResetShipped(changed.ID, lib); err != nil || back.Instructions == "Mine." {
		t.Fatalf("reset = %+v %v", back, err)
	}
}
