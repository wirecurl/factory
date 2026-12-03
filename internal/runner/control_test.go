package runner

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"factory/internal/event"
)

// agentApp is a sandbox's services with the control socket, and a host
// that starts the app when the agent asks for it.
func agentApp(t *testing.T) (*serviceSet, *recorder, string, func(...int)) {
	t.Helper()
	s, rec := newServices(t)
	var mu sync.Mutex
	var ports []int
	s.ports = func() []int {
		mu.Lock()
		defer mu.Unlock()
		return append([]int(nil), ports...)
	}
	listen := func(p ...int) {
		mu.Lock()
		ports = p
		mu.Unlock()
	}
	sock := filepath.Join(t.TempDir(), "control.sock")
	if err := s.serveControl(sock); err != nil {
		t.Fatal(err)
	}
	go func() {
		for s.ctx.Err() == nil {
			for _, e := range rec.events(t) {
				if e.Type == event.AppWanted {
					s.app(event.Command{Type: "app", By: "agent"})
					return
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	return s, rec, sock, listen
}

func ask(t *testing.T, sock, op string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := appMainAt(ctx, sock, []string{op}, &out)
	return out.String(), err
}

func TestTheAgentStartsTheAppAndLearnsWhereItListens(t *testing.T) {
	s, rec, sock, listen := agentApp(t)
	writeApp(t, s.cwd, "app:\n  setup: echo ready\n  start: sleep 300\n")
	go func() {
		rec.appEvent(t, event.AppStarted)
		time.Sleep(300 * time.Millisecond)
		listen(4310)
	}()
	out, err := ask(t, sock, "start")
	if err != nil || !strings.Contains(out, "http://localhost:4310") || !strings.Contains(out, "stops it a few minutes after your turn") {
		t.Fatalf("start = %q, %v", out, err)
	}
	if a := rec.appEvent(t, event.AppStarted); a.By != "agent" {
		t.Fatalf("app.started = %+v, want by the agent", a)
	}
	out, _ = ask(t, sock, "status")
	if !strings.Contains(out, "started for you") {
		t.Fatalf("status = %q", out)
	}
	// After the turn, what the agent started goes.
	s.tidy("its turn ended")
	stopped := rec.appEvent(t, event.AppStopped)
	if stopped.By != "agent" || stopped.Partial || len(stopped.Stopped) != 1 || stopped.Reason != "its turn ended" {
		t.Fatalf("app.stopped = %+v", stopped)
	}
}

func TestAnAppAPersonStartedIsNotTidiedAway(t *testing.T) {
	s, rec := newServices(t)
	s.ports = func() []int { return nil }
	writeApp(t, s.cwd, "app:\n  start: sleep 300\n")
	s.runApp(nil, "")
	rec.appEvent(t, event.AppStarted)
	s.mu.Lock()
	var pgid int
	for g := range s.groups {
		pgid = g
	}
	s.mu.Unlock()
	if out := s.stopNow("its turn ended", "agent", true); len(out.Stopped) != 0 {
		t.Fatalf("tidy stopped %+v", out)
	}
	if syscall.Kill(-pgid, 0) != nil {
		t.Fatal("the person's app was stopped")
	}
	for _, e := range rec.events(t) {
		if e.Type == event.AppStopped {
			t.Fatalf("an app.stopped for nothing: %s", e.Data)
		}
	}
	// The agent asking for it while it runs does not make it the agent's.
	s.runApp(nil, "agent")
	if s.appBy != "" {
		t.Fatalf("appBy = %q", s.appBy)
	}
	s.stopNow("", "", false)
}

func TestWithoutARunnerTheCommandSaysSo(t *testing.T) {
	var out bytes.Buffer
	err := appMainAt(context.Background(), filepath.Join(t.TempDir(), "none.sock"), []string{"start"}, &out)
	if err == nil || !strings.Contains(err.Error(), "no Factory runner") {
		t.Fatalf("err = %v", err)
	}
	if err := AppMain(context.Background(), []string{"restart"}, &out); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Fatalf("usage err = %v", err)
	}
}
