package runner

import (
	"os"
	"path/filepath"
	"testing"
)

func TestKitIsLinkedAndTidied(t *testing.T) {
	kit := t.TempDir()
	home := filepath.Join(t.TempDir(), ".claude")
	write := func(p string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(kit, "skills", "deploy", "SKILL.md"))
	write(filepath.Join(kit, "agents", "scout.md"))
	write(filepath.Join(kit, "agents", "reviewer.md"))
	// The agent's own helper of the same name stays as it is.
	write(filepath.Join(home, "agents", "reviewer.md"))

	if err := linkKit(kit, home); err != nil {
		t.Fatal(err)
	}
	if target, _ := os.Readlink(filepath.Join(home, "skills", "deploy")); target != filepath.Join(kit, "skills", "deploy") {
		t.Fatalf("skill link = %q", target)
	}
	if _, err := os.ReadFile(filepath.Join(home, "agents", "scout.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Readlink(filepath.Join(home, "agents", "reviewer.md")); err == nil {
		t.Fatal("the agent's own helper was replaced")
	}

	// A helper the profile no longer has goes; linking again is harmless.
	if err := os.Remove(filepath.Join(kit, "agents", "scout.md")); err != nil {
		t.Fatal(err)
	}
	if err := linkKit(kit, home); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(home, "agents", "scout.md")); !os.IsNotExist(err) {
		t.Fatalf("stale link left: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(home, "skills", "deploy")); err != nil {
		t.Fatal(err)
	}
}
