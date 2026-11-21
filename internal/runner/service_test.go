package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"factory/internal/event"
)

// recorder collects what an emitter writes.
type recorder struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (r *recorder) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.Write(p)
}

func (r *recorder) events(t *testing.T) []event.Event {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	var evs []event.Event
	for _, line := range strings.Split(strings.TrimSpace(r.buf.String()), "\n") {
		if line == "" {
			continue
		}
		var e event.Event
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("bad event %q: %v", line, err)
		}
		evs = append(evs, e)
	}
	return evs
}

func (r *recorder) waitFor(t *testing.T, typ string) event.Service {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		for _, e := range r.events(t) {
			if e.Type == typ {
				var svc event.Service
				if err := json.Unmarshal(e.Data, &svc); err != nil {
					t.Fatal(err)
				}
				return svc
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no %s event; got %v", typ, r.events(t))
	return event.Service{}
}

func newServices(t *testing.T) (*serviceSet, *recorder) {
	t.Helper()
	rec := &recorder{}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return &serviceSet{ctx: ctx, em: &emitter{enc: json.NewEncoder(rec)}, cwd: t.TempDir(), logDir: t.TempDir()}, rec
}

func TestServiceRunsInItsDirectoryAndReportsItsEnd(t *testing.T) {
	s, rec := newServices(t)
	dir := t.TempDir()
	s.start(event.Command{Type: "service", Port: 3999, Text: "pwd; echo failing >&2; exit 3", Cwd: dir})

	started := rec.waitFor(t, event.ServiceStarted)
	if started.Port != 3999 || started.Dir != dir || started.AlreadyRunning {
		t.Fatalf("service.started = %+v", started)
	}
	exited := rec.waitFor(t, event.ServiceExited)
	if exited.Code != 3 || !strings.Contains(exited.Output, dir) || !strings.Contains(exited.Output, "failing") {
		t.Fatalf("service.exited = %+v", exited)
	}
}

func TestServiceWithoutDirectoryRunsInTheWorkDirectory(t *testing.T) {
	s, rec := newServices(t)
	s.start(event.Command{Type: "service", Port: 3998, Text: "pwd"})
	if exited := rec.waitFor(t, event.ServiceExited); !strings.Contains(exited.Output, s.cwd) || exited.Code != 0 {
		t.Fatalf("service.exited = %+v, want output %q", exited, s.cwd)
	}
}

func TestServiceIsNotStartedWhenItsPortIsTaken(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	s, rec := newServices(t)
	s.start(event.Command{Type: "service", Port: port, Text: "touch started"})
	if started := rec.waitFor(t, event.ServiceStarted); !started.AlreadyRunning {
		t.Fatalf("service.started = %+v, want alreadyRunning", started)
	}
}

func TestServiceIsNotStartedTwice(t *testing.T) {
	s, rec := newServices(t)
	s.start(event.Command{Type: "service", Port: 3997, Text: "sleep 5"})
	rec.waitFor(t, event.ServiceStarted)
	s.start(event.Command{Type: "service", Port: 3997, Text: "sleep 5"})
	n := 0
	for _, e := range rec.events(t) {
		if e.Type == event.ServiceStarted && strings.Contains(string(e.Data), `"alreadyRunning":true`) {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("second start was not recognised: %v", rec.events(t))
	}
}

func TestInvalidServicesAreRefused(t *testing.T) {
	for _, c := range []event.Command{
		{Port: 0, Text: "x"},
		{Port: 70000, Text: "x"},
		{Port: event.ForwardPort, Text: "x"},
		{Port: 3000, Text: ""},
	} {
		s, rec := newServices(t)
		c.Type = "service"
		s.start(c)
		if exited := rec.waitFor(t, event.ServiceExited); exited.Code != -1 {
			t.Errorf("%+v: service.exited = %+v", c, exited)
		}
	}
}
