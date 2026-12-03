package runner

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"go.yaml.in/yaml/v3"

	"factory/internal/event"
)

// A repository says in its factory.yml how its app is set up and started,
// with commands that best point at the project's own entry points:
//
//	app:
//	  setup: mise run setup   # before every start; may run again, asks nothing
//	  start:                  # run in the background; their ports are found
//	    - mise run dev:api
//	    - mise run dev:web
//
// Factory knows nothing about frameworks: after the Compose services it
// runs the setup, then every start command, each with a log.

// AppFile is the file in the work directory that says how the app starts.
const AppFile = "factory.yml"

// appSpec is the app section of factory.yml.
type appSpec struct {
	Setup string
	Start []string
}

// setupTimeout bounds the setup: installing dependencies of a large
// project the first time takes a while.
const setupTimeout = 30 * time.Minute

// readApp reads the app section of factory.yml in dir; ok is false when
// there is no file or no app section in it.
func readApp(dir string) (spec appSpec, ok bool, err error) {
	b, err := os.ReadFile(filepath.Join(dir, AppFile))
	if errors.Is(err, fs.ErrNotExist) {
		return appSpec{}, false, nil
	}
	if err != nil {
		return appSpec{}, true, err
	}
	return parseApp(b)
}

// commandList is one command or a list of them.
type commandList []string

func (c *commandList) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		var s string
		if err := n.Decode(&s); err != nil {
			return err
		}
		*c = commandList{s}
		return nil
	case yaml.SequenceNode:
		var l []string
		if err := n.Decode(&l); err != nil {
			return err
		}
		*c = l
		return nil
	}
	return fmt.Errorf("line %d: start must be a command or a list of commands", n.Line)
}

func parseApp(b []byte) (appSpec, bool, error) {
	var f struct {
		App *struct {
			Setup string      `yaml:"setup"`
			Start commandList `yaml:"start"`
		} `yaml:"app"`
	}
	if err := yaml.Unmarshal(b, &f); err != nil {
		return appSpec{}, true, fmt.Errorf("%s: %w", AppFile, err)
	}
	if f.App == nil {
		return appSpec{}, false, nil
	}
	spec := appSpec{Setup: strings.TrimSpace(f.App.Setup)}
	for _, c := range f.App.Start {
		if c = strings.TrimSpace(c); c != "" {
			spec.Start = append(spec.Start, c)
		}
	}
	if len(spec.Start) == 0 {
		return appSpec{}, true, fmt.Errorf("%s: app.start names no command", AppFile)
	}
	return spec, true, nil
}

// app starts the repository's app once what it may depend on is up: as
// its factory.yml says, or, without one, the servers the run knows.
func (s *serviceSet) app(c event.Command) {
	s.mu.Lock()
	s.appWaiting = true
	s.mu.Unlock()
	go func() {
		defer func() {
			s.mu.Lock()
			s.appWaiting = false
			s.mu.Unlock()
		}()
		if s.after != nil {
			select {
			case <-s.after:
			case <-s.ctx.Done():
				return
			}
		}
		s.mu.Lock()
		s.appWaiting = false
		s.mu.Unlock()
		s.runApp(c.Services, c.By)
	}()
}

func (s *serviceSet) runApp(known []event.Service, by string) {
	s.mu.Lock()
	if s.appBusy {
		s.mu.Unlock()
		return
	}
	s.appBusy = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.appBusy = false
		s.mu.Unlock()
	}()
	// After the app was stopped, its Compose services come back first.
	if s.compose != nil {
		s.compose.ensure()
	}
	before := s.listening()
	s.mu.Lock()
	s.appBefore = before
	s.mu.Unlock()

	spec, ok, err := readApp(s.cwd)
	if err != nil {
		s.news(event.AppFailed, event.App{File: AppFile, Stage: "file", Code: -1, Output: err.Error()})
		return
	}
	if !ok {
		if len(known) == 0 {
			s.news(event.AppMissing, event.App{})
			return
		}
		s.mu.Lock()
		s.appKnown = known
		s.mu.Unlock()
		if s.appUp(known) {
			s.startedBy(by, true)
			s.news(event.AppStarted, event.App{AlreadyRunning: true})
			return
		}
		s.startedBy(by, false)
		for _, svc := range known {
			s.startNow(event.Command{Type: "service", Port: svc.Port, Text: svc.Command, Cwd: svc.Dir})
		}
		s.news(event.AppStarted, event.App{By: by})
		return
	}

	s.mu.Lock()
	s.appKnown = nil
	s.mu.Unlock()
	info := event.App{File: AppFile, Setup: spec.Setup, Start: spec.Start}
	if s.appUp(known) {
		info.AlreadyRunning = true
		s.startedBy(by, true)
		s.news(event.AppStarted, info)
		return
	}
	s.startedBy(by, false)
	info.By = by
	began := time.Now()
	if spec.Setup != "" {
		code, out := s.runSetup(spec.Setup)
		s.mu.Lock()
		halted := s.setupHalted
		s.setupHalted = false
		s.mu.Unlock()
		if s.ctx.Err() != nil || halted {
			return // the sandbox is going to sleep, or the app was stopped
		}
		if code != 0 {
			s.news(event.AppFailed, event.App{File: AppFile, Setup: spec.Setup, Start: spec.Start, Stage: "setup", Code: code, Output: out})
			return
		}
	}
	info.Seconds = int(time.Since(began).Seconds())
	for i, line := range spec.Start {
		if err := s.startApp(i+1, line); err != nil {
			s.news(event.AppFailed, event.App{File: AppFile, Setup: spec.Setup, Start: spec.Start, Stage: "start", Command: line, Code: -1, Output: err.Error()})
			return
		}
	}
	s.news(event.AppStarted, info)
}

// startedBy notes who starts the app. When it runs already, a start for a
// person still makes it theirs: an app someone asked for is not tidied
// away after the agent's turn.
func (s *serviceSet) startedBy(by string, already bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !already || by != "agent" {
		s.appBy = by
	}
}

// appUp tells whether the app still runs: its start commands or the
// known servers, as this runner started them, even before they listen,
// or a server on any port the run knows, started otherwise, such as by
// the agent or after sleep. Starting it again then
// would only fail on ports in use; and the run's known ports include ones
// a dev server opens for itself, which need not listen.
func (s *serviceSet) appUp(known []event.Service) bool {
	s.mu.Lock()
	running := s.appRunning > 0
	for _, svc := range known {
		running = running || s.running[svc.Port]
	}
	s.mu.Unlock()
	if running {
		return true
	}
	for _, svc := range known {
		if listening(svc.Port) {
			return true
		}
	}
	return false
}

// appLog is the file the setup ("setup") or the n-th start command
// writes to.
func (s *serviceSet) appLog(name string) string {
	return filepath.Join(s.logDir, "app-"+name+".log")
}

// runSetup runs the setup in the work directory and returns its exit code
// and the end of what it printed.
func (s *serviceSet) runSetup(line string) (int, string) {
	if err := os.MkdirAll(s.logDir, 0o700); err != nil {
		return -1, err.Error()
	}
	path := s.appLog("setup")
	logf, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return -1, err.Error()
	}
	defer logf.Close()
	ctx, cancel := context.WithTimeout(s.ctx, setupTimeout)
	defer cancel()
	s.mu.Lock()
	s.setupCancel = cancel
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.setupCancel = nil
		s.mu.Unlock()
	}()
	cmd := exec.CommandContext(ctx, "sh", "-c", line)
	cmd.Dir = s.cwd
	cmd.Stdout, cmd.Stderr = logf, logf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	// The whole group goes on timeout, not only the shell.
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	err = cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0, ""
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		fmt.Fprintf(logf, "\nfactory: the setup took longer than %s and was stopped\n", setupTimeout)
		return -1, tail(path, outputTail)
	case errors.As(err, &exit):
		return exit.ExitCode(), tail(path, outputTail) // -1 when a signal ended it
	}
	return -1, err.Error()
}

// startApp runs the n-th start command in the background, in a session of
// its own like a server started in the background, and reports when it
// ends.
func (s *serviceSet) startApp(n int, line string) error {
	if err := os.MkdirAll(s.logDir, 0o700); err != nil {
		return err
	}
	path := s.appLog(strconv.Itoa(n))
	logf, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	cmd := exec.Command("sh", "-c", line)
	cmd.Dir = s.cwd
	cmd.Stdout, cmd.Stderr = logf, logf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		logf.Close()
		return err
	}
	s.mu.Lock()
	s.appRunning++
	s.mu.Unlock()
	pgid := cmd.Process.Pid
	s.track(pgid, line)
	go func() {
		err := cmd.Wait()
		logf.Close()
		s.mu.Lock()
		s.appRunning--
		s.mu.Unlock()
		if s.untrack(pgid) || s.ctx.Err() != nil {
			return // the app was stopped, or the sandbox is going to sleep
		}
		ended := event.App{File: AppFile, Command: line, Output: tail(path, outputTail)}
		var exit *exec.ExitError
		switch {
		case err == nil:
		case errors.As(err, &exit):
			ended.Code = exit.ExitCode()
		default:
			ended.Code = -1
		}
		s.news(event.AppExited, ended)
	}()
	return nil
}
