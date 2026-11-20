package profile

import (
	"path/filepath"
	"testing"
)

func TestEachRoleKeepsADefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profiles.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.Pick("", Worker)
	if err != nil || first.Name != "Claude Code" || !first.Default {
		t.Fatalf("starting profile = %+v %v", first, err)
	}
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
