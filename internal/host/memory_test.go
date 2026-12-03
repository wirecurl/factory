package host

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"factory/internal/event"
)

func TestParseCgroupReadsTheUnifiedPath(t *testing.T) {
	got, err := parseCgroup([]byte("0::/system.slice/docker-abc.scope\n"))
	if err != nil || got != filepath.Join(cgroupRoot, "system.slice/docker-abc.scope") {
		t.Fatalf("parseCgroup = %q, %v", got, err)
	}
	if _, err := parseCgroup([]byte("12:memory:/docker/abc\n")); err == nil {
		t.Fatal("cgroup v1 was taken for v2")
	}
}

func TestReadMemory(t *testing.T) {
	dir := t.TempDir()
	write := func(name, s string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("memory.current", "1048576\n")
	write("memory.max", "max\n")
	write("memory.events", "low 0\nhigh 0\nmax 12\noom 1\noom_kill 1\n")
	used, limit, ooms, err := readMemory(dir)
	if err != nil || used != 1<<20 || limit != 0 || ooms != 1 {
		t.Fatalf("readMemory = %d %d %d %v", used, limit, ooms, err)
	}
}

// memSandbox is a sandbox that records into a temporary file.
func memSandbox(t *testing.T) (*sandbox, func() []event.Event) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "events.jsonl")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	sb := &sandbox{m: &Manager{Store: Store{Dir: t.TempDir()}}, run: &Run{ID: "r1"}, events: f}
	return sb, func() []event.Event {
		b, _ := os.ReadFile(path)
		var out []event.Event
		for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			var e event.Event
			if json.Unmarshal([]byte(l), &e) == nil {
				out = append(out, e)
			}
		}
		return out
	}
}

func TestASandboxShortOfMemoryIsToldOnce(t *testing.T) {
	sb, events := memSandbox(t)
	const gb = 1 << 30
	sb.noteMemoryLocked(gb, 2*gb, 0)
	sb.noteMemoryLocked(19*gb/10, 2*gb, 0)
	sb.noteMemoryLocked(195*gb/100, 2*gb, 0)
	sb.noteMemoryLocked(17*gb/10, 2*gb, 0) // still above "ok"
	sb.noteMemoryLocked(gb, 2*gb, 0)
	var levels []string
	for _, e := range events() {
		if e.Type == event.SandboxMemory {
			levels = append(levels, string(e.Data))
		}
	}
	if len(levels) != 2 || !strings.Contains(levels[0], `"level":"high"`) || !strings.Contains(levels[0], "1.9 GB of its 2 GB") || !strings.Contains(levels[1], `"level":"ok"`) {
		t.Fatalf("memory events = %v", levels)
	}
	if sb.mem.peak != 195*gb/100 {
		t.Fatalf("peak = %d", sb.mem.peak)
	}
}

// exitWith returns the error of a process that ended with code.
func exitWith(t *testing.T, code string) error {
	t.Helper()
	err := exec.Command("sh", "-c", "exit "+code).Run()
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		t.Fatalf("sh: %v", err)
	}
	return err
}

func TestHowASandboxEndedIsTold(t *testing.T) {
	const gb = 1 << 30
	sb, _ := memSandbox(t)

	sb.mem = memState{used: 18 * gb / 10, peak: 18 * gb / 10, limit: 2 * gb}
	c := sb.crashLocked(exitWith(t, "137"))
	if c.Cause != "memory" || c.Limit != 2*gb || !strings.Contains(c.Message, "ran out of memory") || !strings.Contains(c.Message, "2 GB") {
		t.Fatalf("killed near the limit: %+v", c)
	}

	sb.mem = memState{used: gb / 2, peak: gb / 2, limit: 2 * gb, ooms: 1}
	if c := sb.crashLocked(exitWith(t, "137")); c.Cause != "memory" {
		t.Fatalf("killed with an OOM kill seen: %+v", c)
	}

	sb.mem = memState{used: gb / 2, peak: gb / 2, limit: 2 * gb}
	if c := sb.crashLocked(exitWith(t, "137")); c.Cause != "killed" || !strings.Contains(c.Message, "137") {
		t.Fatalf("killed well below the limit: %+v", c)
	}

	if c := sb.crashLocked(exitWith(t, "1")); c.Cause != "exited" || !strings.Contains(c.Message, "exit status 1") {
		t.Fatalf("ended by itself: %+v", c)
	}
}

func TestBytes(t *testing.T) {
	for n, want := range map[int64]string{2 << 30: "2 GB", 3 << 29: "1.5 GB", 300 << 20: "300 MB", 12: "12 bytes"} {
		if got := Bytes(n); got != want {
			t.Errorf("Bytes(%d) = %q, want %q", n, got, want)
		}
	}
}
