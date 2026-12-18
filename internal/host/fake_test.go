package host

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"factory/internal/event"
)

// TestMain lets the test binary double as a stand-in for the sandbox: when
// started with FACTORY_TEST_ROLE=runner it behaves like the in-sandbox runner
// and never runs the tests.
func TestMain(m *testing.M) {
	if os.Getenv("FACTORY_TEST_ROLE") == "runner" {
		fakeRunner()
		return
	}
	os.Exit(m.Run())
}

// fakeRunner speaks the host-to-runner protocol. The prompt text selects the
// behaviour: "hang" never finishes, "fail" fails, "ask" waits for an answer
// to a permission request, anything else completes. A cancel ends every
// turn in progress.
func fakeRunner() {
	out := json.NewEncoder(os.Stdout)
	emit := func(typ string, data any) { _ = out.Encode(event.New(typ, data)) }
	var hanging []int
	asked := map[string]int{} // open request to its turn
	advisorSessions := 0
	freshSessions := 0
	var mcp []event.MCPServer
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		var c event.Command
		if json.Unmarshal(in.Bytes(), &c) != nil {
			continue
		}
		// The MCP servers the worker's sessions get, for tests to read.
		if p := os.Getenv("FAKE_RUNNER_MCP"); p != "" && (c.Type == "start" || c.Type == "session") {
			if f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
				b, _ := json.Marshal(c.MCP)
				fmt.Fprintf(f, "%s %s\n", c.Type, b)
				f.Close()
			}
		}
		if c.Type == "start" || c.Type == "session" {
			mcp = c.MCP
		}
		switch c.Type {
		case "start":
			id := c.SessionID
			if id == "" {
				id = "session-1"
			}
			emit(event.SessionStarted, map[string]any{"sessionId": id, "resumed": c.SessionID != "", "agent": map[string]string{"name": "fake"}})
			model := c.Config["model"]
			if model == "" {
				model = "a"
			}
			emit(event.ConfigUpdated, event.Config{Options: []event.ConfigOption{{ID: "model", Type: "select", Value: model}, {ID: "mode", Type: "select", Value: "default"}}})
			emit(event.Commands, map[string]any{"commands": []event.AgentCommand{{Name: "review"}, {Name: "compact"}}})
		case "session":
			freshSessions++
			emit(event.SessionStarted, map[string]any{"sessionId": fmt.Sprintf("fresh-%d", freshSessions), "resumed": false, "fresh": true, "agent": map[string]string{"name": "fake"}})
		case "config":
			emit(event.ConfigUpdated, event.Config{Options: []event.ConfigOption{{ID: "model", Type: "select", Value: c.Config["model"]}, {ID: "mode", Type: "select", Value: "plan"}}})
		case "prompt":
			switch c.Text {
			case "hang":
				hanging = append(hanging, c.Turn)
			case "ask":
				id := fmt.Sprintf("r%d", c.Turn)
				asked[id] = c.Turn
				emit(event.PermissionAsked, event.Permission{ID: id, Options: []event.PermissionOption{{ID: "yes", Kind: "allow_once"}}})
			case "fail":
				emit(event.TurnFailed, map[string]any{"turn": c.Turn, "message": "agent refused"})
			case "fill the context", "fill the context near the limit":
				emit(event.Usage, map[string]any{"used": 300000, "size": 1000000})
				if c.Text == "fill the context near the limit" {
					emit(event.Limits, map[string]any{"status": "allowed_warning"})
				}
				emit(event.TurnCompleted, map[string]any{"turn": c.Turn, "stopReason": "end_turn"})
			case "fill the context a lot":
				emit(event.Plan, map[string]any{"entries": []map[string]string{{"content": "write the parser", "status": "in_progress"}}})
				emit(event.Usage, map[string]any{"used": 500000, "size": 1000000})
				emit(event.TurnCompleted, map[string]any{"turn": c.Turn, "stopReason": "end_turn"})
			case handoverPrompt:
				emit(event.MessageDelta, event.Text{Text: "## Goal\nShip the parser.\n"})
				emit(event.MessageDelta, event.Text{Text: "## Next steps\nRun the tests."})
				emit(event.Usage, map[string]any{"used": 510000, "size": 1000000})
				emit(event.TurnCompleted, map[string]any{"turn": c.Turn, "stopReason": "end_turn"})
			case "/compact":
				emit(event.Usage, map[string]any{"used": 20000, "size": 1000000})
				emit(event.TurnCompleted, map[string]any{"turn": c.Turn, "stopReason": "end_turn"})
			case "ask for the app":
				emit(event.AppWanted, event.App{By: "agent"})
				emit(event.TurnCompleted, map[string]any{"turn": c.Turn, "stopReason": "end_turn"})
			case "use the MCP servers":
				for _, m := range mcp {
					emit(event.MessageDelta, event.Text{Text: callMCP(m) + "\n"})
				}
				emit(event.TurnCompleted, map[string]any{"turn": c.Turn, "stopReason": "end_turn"})
			case "serve":
				emit(event.PreviewPorts, map[string]any{"ports": []event.Port{{Port: 3000}}})
				emit(event.TurnCompleted, map[string]any{"turn": c.Turn, "stopReason": "end_turn"})
			case "serve with commands":
				// Two ports of one dev server and a second server.
				emit(event.PreviewPorts, map[string]any{"ports": []event.Port{
					{Port: 3000, Command: "npm run dev", Dir: "/work/app"},
					{Port: 3001, Command: "npm run dev", Dir: "/work/app"},
					{Port: 8080, Command: "python3 -m http.server 8080", Dir: "/work"},
					{Port: 9000},
				}})
				emit(event.TurnCompleted, map[string]any{"turn": c.Turn, "stopReason": "end_turn"})
			default:
				text := "echo: " + c.Text
				if len(c.Images) > 0 {
					text += fmt.Sprintf(" with %d pictures", len(c.Images))
				}
				emit(event.MessageDelta, event.Text{Text: text})
				emit(event.TurnCompleted, map[string]any{"turn": c.Turn, "stopReason": "end_turn"})
			}
		case "answer":
			if turn, ok := asked[c.RequestID]; ok {
				delete(asked, c.RequestID)
				emit(event.RequestResolved, event.Resolved{ID: c.RequestID, Outcome: "answered", By: c.By, Answer: c.Answer})
				emit(event.TurnCompleted, map[string]any{"turn": turn, "stopReason": "end_turn"})
			}
		case "cancel":
			for id, turn := range asked {
				emit(event.RequestResolved, event.Resolved{ID: id, Outcome: "cancelled"})
				hanging = append(hanging, turn)
			}
			clear(asked)
			for _, n := range hanging {
				emit(event.TurnCompleted, map[string]any{"turn": n, "stopReason": "cancelled"})
			}
			hanging = nil
		case "advise":
			// The advisor objects once to work on a task that asks for it.
			notes := []event.Note{}
			if strings.Contains(c.Text, "please object") {
				notes = append(notes, event.Note{Severity: "concern", Text: "the tests are missing"}, event.Note{Severity: "nit", Text: "name it better"})
			}
			// A new session gets a new id; a task that asks for it fills the
			// advisor's context. The notes' text is the prompt it got.
			session := c.Advisor.SessionID
			if session == "" {
				advisorSessions++
				session = fmt.Sprintf("advisor-%d", advisorSessions)
			}
			var usage json.RawMessage
			if strings.Contains(c.Text, "fill up") {
				usage = json.RawMessage(`{"used":600000,"size":1000000}`)
			}
			emit(event.AdvisorStarted, map[string]any{"turn": c.Turn})
			emit(event.AdvisorNotes, event.Notes{Turn: c.Turn, Notes: notes, Advisor: c.Advisor.Name, SessionID: session, Usage: usage, Text: c.Text})
		case "aside":
			// The answer repeats what the session read.
			emit(event.AsideAnswered, event.AsideAnswer{ID: c.Aside.ID, Thread: c.Aside.Thread, Text: "preface: " + c.Preface + "\ntext: " + c.Text})
		case "service":
			emit(event.ServiceStarted, event.Service{Port: c.Port, Command: c.Text, Dir: c.Cwd})
		case "app-tidy":
			emit(event.AppStopped, event.App{Stopped: []string{"npm run dev"}, By: "agent", Reason: c.Text})
		case "app":
			if c.By == "agent" {
				emit(event.AppStarted, event.App{File: "factory.yml", By: "agent"})
				break
			}
			// Like a repository without factory.yml: the known servers.
			if len(c.Services) == 0 {
				emit(event.AppMissing, event.App{})
				break
			}
			for _, svc := range c.Services {
				emit(event.ServiceStarted, svc)
			}
			emit(event.AppStarted, event.App{})
		case "compose":
			emit(event.ComposeStarted, event.Compose{File: "compose.yaml"})
		case "close":
			return
		}
	}
}

// callMCP calls a tool of an MCP server as the agent would and says how it
// went. FAKE_GATEWAY is where the gateway listens in a test, in place of the
// address sandboxes see.
func callMCP(m event.MCPServer) string {
	url := m.URL
	if gw := os.Getenv("FAKE_GATEWAY"); gw != "" {
		url = "http://" + gw + url[strings.Index(url[len("http://"):], "/")+len("http://"):]
	}
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search"}}`
	req, _ := http.NewRequest("POST", url, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	res, err := (&http.Client{Transport: &http.Transport{}, Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return m.Name + " " + err.Error()
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return fmt.Sprintf("%s %d %s", m.Name, res.StatusCode, strings.TrimSpace(string(b)))
}

// fakeDocker stands in for the Docker CLI. It tracks labelled containers and
// volumes and records what was removed.
type fakeDocker struct {
	mu         sync.Mutex
	containers map[string]container
	volumes    map[string]volume
	procs      map[string]*exec.Cmd // sandbox processes by container name
	spawned    [][]string           // the arguments of each sandbox's docker run
	removed    []string
	inspected  []string // docker exec and docker run calls for inspect
	ips        []string // answers to address lookups, in order
}

func newFakeDocker(t *testing.T) *fakeDocker {
	t.Helper()
	f := &fakeDocker{containers: map[string]container{}, volumes: map[string]volume{}, procs: map[string]*exec.Cmd{}}
	old := execDocker
	execDocker = f.exec
	t.Cleanup(func() { execDocker = old })
	return f
}

func (f *fakeDocker) addContainer(name, run string, created time.Time, running bool, deadline int64) {
	c := container{ID: name, Name: "/" + name, Created: created}
	c.State.Running = running
	c.Config.Labels = map[string]string{LabelManaged: "true", LabelRun: run}
	if deadline != 0 {
		c.Config.Labels[LabelDeadline] = fmt.Sprint(deadline)
	}
	f.containers[name] = c
}

func (f *fakeDocker) addVolume(name, run string, created time.Time) {
	f.volumes[name] = volume{Name: name, CreatedAt: created, Labels: map[string]string{LabelManaged: "true", LabelRun: run}}
}

func (f *fakeDocker) exec(_ context.Context, args ...string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	names := func(a []string) []string {
		var out []string
		for _, x := range a {
			if !strings.HasPrefix(x, "-") {
				out = append(out, x)
			}
		}
		return out
	}
	switch {
	case args[0] == "ps":
		var ids []string
		for id := range f.containers {
			ids = append(ids, id)
		}
		return strings.Join(ids, "\n"), nil
	case args[0] == "inspect" && len(args) > 2 && args[1] == "-f" && strings.Contains(args[2], "IPAddress"):
		// The sandbox's address, as tests queue them; none means not yet.
		if len(f.ips) == 0 {
			return "invalid IP ", nil
		}
		ip := f.ips[0]
		f.ips = f.ips[1:]
		return ip, nil
	case args[0] == "inspect":
		var cs []container
		for _, id := range args[1:] {
			cs = append(cs, f.containers[id])
		}
		b, _ := json.Marshal(cs)
		return string(b), nil
	case args[0] == "rm":
		for _, n := range names(args[1:]) {
			delete(f.containers, n)
			f.removed = append(f.removed, "container:"+n)
		}
	case args[0] == "kill":
		for _, n := range names(args[1:]) {
			if p := f.procs[n]; p != nil && p.Process != nil {
				_ = p.Process.Kill()
			}
		}
	case args[0] == "volume" && args[1] == "ls":
		var ns []string
		for n := range f.volumes {
			ns = append(ns, n)
		}
		return strings.Join(ns, "\n"), nil
	case args[0] == "volume" && args[1] == "inspect":
		var vs []volume
		for _, n := range args[2:] {
			vs = append(vs, f.volumes[n])
		}
		b, _ := json.Marshal(vs)
		return string(b), nil
	case args[0] == "volume" && args[1] == "rm":
		for _, n := range names(args[2:]) {
			delete(f.volumes, n)
			f.removed = append(f.removed, "volume:"+n)
		}
	case args[0] == "exec" || args[0] == "run":
		f.inspected = append(f.inspected, strings.Join(args, " "))
		return `{"entries":[]}`, nil
	case args[0] == "volume" && args[1] == "create":
		name := args[len(args)-1]
		labels := map[string]string{}
		for i, a := range args {
			if a == "--label" {
				k, v, _ := strings.Cut(args[i+1], "=")
				labels[k] = v
			}
		}
		f.volumes[name] = volume{Name: name, CreatedAt: time.Now(), Labels: labels}
	}
	return "", nil
}

func (f *fakeDocker) wasRemoved(what string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.removed {
		if r == what {
			return true
		}
	}
	return false
}

// newTestManager returns a manager whose sandboxes are fake runner processes.
func newTestManager(t *testing.T, set Settings) (*Manager, *fakeDocker) {
	t.Helper()
	f := newFakeDocker(t)
	m := &Manager{Store: Store{Dir: t.TempDir()}, Settings: func() Settings { return set }}
	m.spawn = f.spawn
	t.Cleanup(func() { m.Shutdown("test finished") })
	return m, f
}

// spawn starts a fake runner for a sandbox Docker was asked to run.
func (f *fakeDocker) spawn(args []string) *exec.Cmd {
	cmd := exec.Command(os.Args[0])
	// The race detector would hold every runner for a second as it exits.
	cmd.Env = append(os.Environ(), "FACTORY_TEST_ROLE=runner", "GORACE=atexit_sleep_ms=0")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.spawned = append(f.spawned, slices.Clone(args))
	for i, a := range args {
		if a == "--name" {
			f.procs[args[i+1]] = cmd
		}
	}
	return cmd
}

// readEvents returns the run's event log.
func readEvents(t *testing.T, s Store, id string) []event.Event {
	t.Helper()
	b, err := os.ReadFile(s.EventsPath(id))
	if err != nil {
		t.Fatalf("read events: %v", err)
	}
	var evs []event.Event
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var e event.Event
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("bad event line %q: %v", line, err)
		}
		evs = append(evs, e)
	}
	return evs
}

func eventTypes(evs []event.Event) []string {
	types := make([]string, len(evs))
	for i, e := range evs {
		types[i] = e.Type
	}
	return types
}

func count(types []string, want string) int {
	n := 0
	for _, t := range types {
		if t == want {
			n++
		}
	}
	return n
}

// waitFor polls until cond holds or the test fails.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func awaitTurn(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("turn did not finish")
		return nil
	}
}

// waitForEvents waits until the run's log has n events of a type and
// returns the log.
func waitForEvents(t *testing.T, m *Manager, id, typ string, n int) []event.Event {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		evs := readEvents(t, m.Store, id)
		if count(eventTypes(evs), typ) >= n {
			return evs
		}
		if time.Now().After(deadline) {
			t.Fatalf("waited for %d %s: %v", n, typ, eventTypes(evs))
		}
		time.Sleep(20 * time.Millisecond)
	}
}
