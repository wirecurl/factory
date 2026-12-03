package runner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"factory/internal/event"
)

func TestStoppingTheAppEndsItsServersQuietly(t *testing.T) {
	s, rec := newServices(t)
	s.ports = func() []int { return nil }
	// A server that ignores SIGTERM is killed after the grace period; this
	// one ends on it, as most do.
	s.start(event.Command{Type: "service", Port: 3997, Text: "sleep 300"})
	rec.waitFor(t, event.ServiceStarted)
	s.mu.Lock()
	var pgid int
	for g := range s.groups {
		pgid = g
	}
	s.mu.Unlock()
	if pgid == 0 {
		t.Fatal("the service's group is not tracked")
	}

	s.stopApp("")
	deadline := time.Now().Add(5 * time.Second)
	var stopped *event.App
	for stopped == nil && time.Now().Before(deadline) {
		for _, e := range rec.events(t) {
			if e.Type == event.AppStopped {
				var a event.App
				_ = json.Unmarshal(e.Data, &a)
				stopped = &a
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if stopped == nil || len(stopped.Stopped) != 1 || stopped.Stopped[0] != "sleep 300" || stopped.Compose {
		t.Fatalf("app.stopped = %+v", stopped)
	}
	if syscall.Kill(-pgid, 0) == nil {
		t.Fatal("the server still runs")
	}
	time.Sleep(100 * time.Millisecond)
	for _, e := range rec.events(t) {
		if e.Type == event.ServiceExited {
			t.Fatalf("a stopped server was reported as ended: %s", e.Data)
		}
	}
}

func TestProcessTree(t *testing.T) {
	root := t.TempDir()
	stat := func(pid, ppid string) {
		dir := filepath.Join(root, pid)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "stat"), []byte(pid+" (sh) S "+ppid+" 1 1"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	stat("10", "1")
	stat("11", "10")
	stat("12", "11")
	stat("13", "1")
	got := procFS{root}.tree(10)
	if len(got) != 3 || got[0] != 10 || got[1] != 11 || got[2] != 12 {
		t.Fatalf("tree = %v", got)
	}
}
