package runner

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"factory/internal/event"
)

// The agent runs the app with "factory app start" instead of starting its
// servers itself: the app then starts once, as factory.yml says, through
// the host like for anyone else, and Factory knows the agent asked for it.
// The command talks to the runner over a socket in the sandbox, waits
// until the app listens and says where; "factory app stop" and "factory
// app status" do what they say. An app the agent started is stopped a few
// minutes after its turn unless someone opens the preview (the host
// decides that, and sends app-tidy).

// controlSocket is where the runner listens for the agent's app commands.
func controlSocket() string {
	return filepath.Join(os.TempDir(), "factory-services", "control.sock")
}

// listenWait is how long "factory app start" waits for the app's ports
// after it started.
const listenWait = 3 * time.Minute

// startWait bounds the whole of "factory app start", setup included.
const startWait = 9 * time.Minute

// appNews is what happened to the app.
type appNews struct {
	typ  string
	info event.App
}

// news reports what happened to the app, as an event and to whoever
// waits for it.
func (s *serviceSet) news(typ string, info event.App) {
	s.em.emit(typ, info)
	s.mu.Lock()
	subs := slices.Clone(s.subs)
	s.mu.Unlock()
	for _, c := range subs {
		select {
		case c <- appNews{typ, info}:
		default:
		}
	}
}

func (s *serviceSet) subscribe() (<-chan appNews, func()) {
	c := make(chan appNews, 16)
	s.mu.Lock()
	s.subs = append(s.subs, c)
	s.mu.Unlock()
	return c, func() {
		s.mu.Lock()
		s.subs = slices.DeleteFunc(s.subs, func(x chan appNews) bool { return x == c })
		s.mu.Unlock()
	}
}

// controlRequest and controlReply are the lines of the socket.
type controlRequest struct {
	Op string `json:"op"` // start, stop, status
}

type controlReply struct {
	Say  string `json:"say,omitempty"`
	Done bool   `json:"done,omitempty"`
	OK   bool   `json:"ok,omitempty"`
}

// serveControl answers the agent's app commands until the sandbox ends.
func (s *serviceSet) serveControl(path string) error {
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	go func() {
		<-s.ctx.Done()
		ln.Close()
	}()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.control(c)
		}
	}()
	return nil
}

func (s *serviceSet) control(c net.Conn) {
	defer c.Close()
	var req controlRequest
	if err := json.NewDecoder(io.LimitReader(c, 1<<12)).Decode(&req); err != nil {
		return
	}
	enc := json.NewEncoder(c)
	say := func(format string, args ...any) { _ = enc.Encode(controlReply{Say: fmt.Sprintf(format, args...)}) }
	done := func(ok bool, format string, args ...any) {
		_ = enc.Encode(controlReply{Say: fmt.Sprintf(format, args...), Done: true, OK: ok})
	}
	switch req.Op {
	case "status":
		s.mu.Lock()
		busy, waiting, running, by := s.appBusy, s.appWaiting, len(s.groups), s.appBy
		s.mu.Unlock()
		switch {
		case waiting:
			done(true, "The app starts once the Compose services are up. %s", s.portsLine())
		case busy:
			done(true, "The app is being set up and started. %s", s.portsLine())
		case running > 0:
			who := "for a person or by the run's setting"
			if by == "agent" {
				who = "for you; it stops a few minutes after your turn unless someone opens the preview"
			}
			done(true, "The app runs, started %s. %s", who, s.portsLine())
		default:
			done(true, "The app does not run; \"factory app start\" starts it. %s", s.portsLine())
		}
	case "stop":
		out := s.stopNow("the agent stopped it", "agent", false)
		if len(out.Stopped) == 0 && !out.Compose {
			done(true, "Nothing of the app was running.")
			return
		}
		what := out.Stopped
		if out.Compose {
			what = append(what, "the Compose services (\"factory app start\" brings them back)")
		}
		done(true, "Stopped %s.", strings.Join(what, ", "))
	case "start":
		s.agentStart(c, say, done)
	default:
		done(false, "unknown request %q", req.Op)
	}
}

// agentStart has the host start the app for the agent and waits until it
// listens, failed, or took too long.
func (s *serviceSet) agentStart(c net.Conn, say func(string, ...any), done func(bool, string, ...any)) {
	news, stop := s.subscribe()
	defer stop()
	s.mu.Lock()
	busy := s.appBusy || s.appWaiting
	s.mu.Unlock()
	if busy {
		say("The app is being set up and started already; waiting for it.")
	} else {
		if _, ok, _ := readApp(s.cwd); ok {
			say("Asking Factory to set up and start the app as %s says.", AppFile)
		} else {
			say("Asking Factory to start the servers the run knows.")
		}
		s.em.emit(event.AppWanted, event.App{By: "agent"})
	}
	// The caller going away ends the wait, not the start.
	gone := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, c)
		close(gone)
	}()
	deadline := time.After(startWait)
	for {
		select {
		case n := <-news:
			switch n.typ {
			case event.AppStarted:
				if n.info.AlreadyRunning {
					done(true, "The app runs already; do not start it again. %s", s.portsLine())
					return
				}
				if n.info.File == "" {
					say("Started the servers the run knows; waiting until they listen.")
				} else {
					say("Set up and started the app as %s says; waiting until it listens.", n.info.File)
				}
				s.awaitPorts(news, gone, done)
				return
			case event.AppFailed:
				done(false, "The app did not start: %s", failure(n.info))
				return
			case event.AppMissing:
				done(false, "The repository has no factory.yml and the run knows no server. Start the app as the README says, and write a factory.yml so that it starts with \"factory app start\" next time.")
				return
			}
		case <-gone:
			return
		case <-deadline:
			done(false, "The app has not started after %s; it goes on starting. See %s and try \"factory app status\".", startWait, s.logDir)
			return
		case <-s.ctx.Done():
			return
		}
	}
}

// awaitPorts waits until the app listens and says where: each of the
// run's known servers it was started from on one of its ports, or else
// as many new ports as it has start commands.
// What listened before the app's own commands, such as the Compose
// services, is not the app.
func (s *serviceSet) awaitPorts(news <-chan appNews, gone <-chan struct{}, done func(bool, string, ...any)) {
	s.mu.Lock()
	want := max(1, s.appRunning)
	known, before := s.appKnown, s.appBefore
	s.mu.Unlock()
	deadline := time.After(listenWait)
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	var fresh []int
	for {
		now := s.listening()
		fresh = fresh[:0]
		up := len(known) > 0
		if up {
			fresh, up = knownUp(known, now)
		} else {
			for _, p := range now {
				if p != event.ForwardPort && !slices.Contains(before, p) {
					fresh = append(fresh, p)
				}
			}
			up = len(fresh) >= want
		}
		if up {
			done(true, "%s", joinSentences(
				"The app runs and listens on "+portList(fresh)+".",
				s.logsLine(),
				"It was started for you: Factory stops it a few minutes after your turn unless someone opens the preview; start it again when you need it."))
			return
		}
		select {
		case n := <-news:
			if n.typ == event.AppExited {
				done(false, "%s ended%s: %s", n.info.Command, codeText(n.info.Code), lastLine(n.info.Output))
				return
			}
		case <-tick.C:
		case <-gone:
			return
		case <-deadline:
			msg := "The app started, but nothing new listens after " + listenWait.String() + "."
			if len(fresh) > 0 {
				msg = "The app started; after " + listenWait.String() + " it listens on " + portList(fresh) + " only."
			}
			done(false, "%s", joinSentences(msg, s.logsLine()))
			return
		case <-s.ctx.Done():
			return
		}
	}
}

// knownUp tells whether each known server listens on one of its ports (a
// command can serve several, and a dev server opens some only for
// itself), and returns those that listen.
func knownUp(known []event.Service, listening []int) ([]int, bool) {
	var up []int
	served := map[string]bool{}
	for _, svc := range known {
		if _, seen := served[svc.Command]; !seen {
			served[svc.Command] = false
		}
		if slices.Contains(listening, svc.Port) {
			served[svc.Command] = true
			up = append(up, svc.Port)
		}
	}
	for _, ok := range served {
		if !ok {
			return up, false
		}
	}
	return up, true
}

func joinSentences(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, " ")
}

// portsLine says which ports listen, for the agent.
func (s *serviceSet) portsLine() string {
	var ports []int
	for _, p := range s.listening() {
		if p != event.ForwardPort {
			ports = append(ports, p)
		}
	}
	if len(ports) == 0 {
		return "Nothing listens on a port."
	}
	return joinSentences("Listening: "+portList(ports)+".", s.logsLine())
}

func (s *serviceSet) logsLine() string {
	// The app's own logs, the known servers' by port, and Compose's.
	logs, _ := filepath.Glob(filepath.Join(s.logDir, "*.log"))
	if len(logs) == 0 {
		return ""
	}
	return "Logs: " + strings.Join(logs, ", ") + "."
}

func portList(ports []int) string {
	slices.Sort(ports)
	out := make([]string, len(ports))
	for i, p := range ports {
		out[i] = "http://localhost:" + strconv.Itoa(p)
	}
	return strings.Join(out, ", ")
}

func failure(a event.App) string {
	switch a.Stage {
	case "file":
		return a.Output
	case "setup":
		return fmt.Sprintf("the setup (%s) ended%s: %s", a.Setup, codeText(a.Code), lastLine(a.Output))
	}
	return fmt.Sprintf("%s could not start: %s", a.Command, a.Output)
}

func codeText(code int) string {
	if code == 0 {
		return ""
	}
	return fmt.Sprintf(" with exit code %d", code)
}

func lastLine(out string) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) > 5 {
		lines = lines[len(lines)-5:]
	}
	return strings.Join(lines, "\n")
}

// AppMain is "factory app start|stop|status" in a sandbox.
func AppMain(ctx context.Context, args []string, out io.Writer) error {
	return appMainAt(ctx, controlSocket(), args, out)
}

func appMainAt(ctx context.Context, socket string, args []string, out io.Writer) error {
	if len(args) != 1 || !slices.Contains([]string{"start", "stop", "status"}, args[0]) {
		return errors.New("usage: factory app start|stop|status")
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", socket)
	if err != nil {
		return fmt.Errorf("no Factory runner to ask in this sandbox (%v)", err)
	}
	defer conn.Close()
	go func() {
		<-ctx.Done()
		conn.Close()
	}()
	if err := json.NewEncoder(conn).Encode(controlRequest{Op: args[0]}); err != nil {
		return err
	}
	sc := bufio.NewScanner(conn)
	for sc.Scan() {
		var r controlReply
		if json.Unmarshal(sc.Bytes(), &r) != nil {
			continue
		}
		fmt.Fprintln(out, r.Say)
		if r.Done {
			if !r.OK {
				return errors.New("the app is not running")
			}
			return nil
		}
	}
	return errors.New("the runner went away before it answered")
}
