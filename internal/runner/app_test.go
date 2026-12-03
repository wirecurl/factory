package runner

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"factory/internal/event"
)

func TestParseApp(t *testing.T) {
	cases := []struct {
		name  string
		src   string
		want  appSpec
		ok    bool
		error string
	}{
		{"list", "app:\n  setup: mise run setup\n  start:\n    - mise run dev:api\n    - ' mise run dev:web '\n",
			appSpec{Setup: "mise run setup", Start: []string{"mise run dev:api", "mise run dev:web"}}, true, ""},
		{"one command", "# the app\napp:\n  start: npm run dev\n", appSpec{Start: []string{"npm run dev"}}, true, ""},
		{"block setup", "app:\n  setup: |\n    uv sync\n    uv run alembic upgrade head\n  start: [make dev]\n",
			appSpec{Setup: "uv sync\nuv run alembic upgrade head", Start: []string{"make dev"}}, true, ""},
		{"other sections only", "something: else\n", appSpec{}, false, ""},
		{"empty", "", appSpec{}, false, ""},
		{"no start", "app:\n  setup: make setup\n", appSpec{}, true, "names no command"},
		{"start is a map", "app:\n  start:\n    api: x\n", appSpec{}, true, "start must be"},
		{"broken", "app: [\n", appSpec{}, true, "factory.yml"},
	}
	for _, c := range cases {
		got, ok, err := parseApp([]byte(c.src))
		switch {
		case c.error != "":
			if err == nil || !strings.Contains(err.Error(), c.error) {
				t.Errorf("%s: error %v, want one with %q", c.name, err, c.error)
			}
		case err != nil:
			t.Errorf("%s: %v", c.name, err)
		case ok != c.ok || got.Setup != c.want.Setup || !slices.Equal(got.Start, c.want.Start):
			t.Errorf("%s: %+v %v, want %+v %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

// appEvent waits for an event of typ and returns its payload.
func (r *recorder) appEvent(t *testing.T, typ string) event.App {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		for _, e := range r.events(t) {
			if e.Type == typ {
				var a event.App
				if err := json.Unmarshal(e.Data, &a); err != nil {
					t.Fatal(err)
				}
				return a
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no %s event; got %v", typ, r.events(t))
	return event.App{}
}

func writeApp(t *testing.T, dir, src string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, AppFile), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTheAppIsSetUpThenStarted(t *testing.T) {
	s, rec := newServices(t)
	writeApp(t, s.cwd, "app:\n  setup: echo ready > setup.done\n  start:\n    - test -f setup.done && echo up && sleep 10\n    - echo second; exit 4\n")
	s.app(event.Command{Type: "app"})

	started := rec.appEvent(t, event.AppStarted)
	if started.File != AppFile || started.Setup == "" || len(started.Start) != 2 || started.AlreadyRunning {
		t.Fatalf("app.started = %+v", started)
	}
	// The second command ends; the first runs on, after the setup.
	ended := rec.appEvent(t, event.AppExited)
	if ended.Command != "echo second; exit 4" || ended.Code != 4 || !strings.Contains(ended.Output, "second") {
		t.Fatalf("app.exited = %+v", ended)
	}
	waitForFile(t, filepath.Join(s.logDir, "app-1.log"), "up")

	// Asked again while it runs, nothing starts a second time.
	s.app(event.Command{Type: "app"})
	deadline := time.Now().Add(5 * time.Second)
	for count(rec.events(t), event.AppStarted) < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	var again event.App
	for _, e := range rec.events(t) {
		if e.Type == event.AppStarted {
			_ = json.Unmarshal(e.Data, &again)
		}
	}
	if !again.AlreadyRunning {
		t.Fatalf("second start = %+v, want already running", again)
	}
}

func TestTheAppIsNotStartedTwiceWhenAKnownPortListens(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	s, rec := newServices(t)
	writeApp(t, s.cwd, "app:\n  setup: touch setup.ran\n  start: touch started\n")
	s.app(event.Command{Type: "app", Services: []event.Service{{Port: 1, Command: "x"}, {Port: port, Command: "npm run dev"}}})
	if got := rec.appEvent(t, event.AppStarted); !got.AlreadyRunning {
		t.Fatalf("app.started = %+v, want already running", got)
	}
	if _, err := os.Stat(filepath.Join(s.cwd, "setup.ran")); err == nil {
		t.Fatal("the setup ran although the app was up")
	}
}

func TestAFailingSetupStopsTheStart(t *testing.T) {
	s, rec := newServices(t)
	writeApp(t, s.cwd, "app:\n  setup: echo no database >&2; exit 2\n  start: touch started\n")
	s.app(event.Command{Type: "app"})

	failed := rec.appEvent(t, event.AppFailed)
	if failed.Stage != "setup" || failed.Code != 2 || !strings.Contains(failed.Output, "no database") {
		t.Fatalf("app.failed = %+v", failed)
	}
	if _, err := os.Stat(filepath.Join(s.cwd, "started")); err == nil {
		t.Fatal("the start command ran after a failed setup")
	}
}

func TestWithoutFactoryYmlTheKnownServersStart(t *testing.T) {
	s, rec := newServices(t)
	s.app(event.Command{Type: "app", Services: []event.Service{{Port: 3998, Command: "sleep 10"}}})
	if svc := rec.waitFor(t, event.ServiceStarted); svc.Port != 3998 {
		t.Fatalf("service.started = %+v", svc)
	}
	rec.appEvent(t, event.AppStarted)

	bare, rec2 := newServices(t)
	bare.app(event.Command{Type: "app"})
	rec2.appEvent(t, event.AppMissing)

	broken, rec3 := newServices(t)
	writeApp(t, broken.cwd, "app: [\n")
	broken.app(event.Command{Type: "app"})
	if failed := rec3.appEvent(t, event.AppFailed); failed.Stage != "file" {
		t.Fatalf("app.failed = %+v", failed)
	}
}

func TestTheAppWaitsForWhatItDependsOn(t *testing.T) {
	s, rec := newServices(t)
	after := make(chan struct{})
	s.after = after
	writeApp(t, s.cwd, "app:\n  start: sleep 10\n")
	s.app(event.Command{Type: "app"})
	time.Sleep(100 * time.Millisecond)
	if n := len(rec.events(t)); n != 0 {
		t.Fatalf("%d events before the Compose services were up", n)
	}
	close(after)
	rec.appEvent(t, event.AppStarted)
}

func waitForFile(t *testing.T, path, text string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(path); err == nil && strings.Contains(string(b), text) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s never said %q", path, text)
}

func count(evs []event.Event, typ string) int {
	n := 0
	for _, e := range evs {
		if e.Type == typ {
			n++
		}
	}
	return n
}
