package runner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"

	"factory/internal/event"
)

// serviceSet starts servers again in a woken sandbox, as the host asks: the
// command that served a published port before the sandbox slept.
type serviceSet struct {
	ctx    context.Context
	em     *emitter
	cwd    string // the work directory, for services without a directory
	logDir string // where each service's output goes
	// envs has what each service's command had in its environment when
	// the agent started it.
	envs serviceEnv
	// after, when set, is closed once what the services may depend on is
	// up, such as the repository's Compose services; they start after it.
	after <-chan struct{}

	mu      sync.Mutex
	running map[int]bool // ports whose service this runner started and that still runs
	// appBusy is set while the app is being set up and started, appRunning
	// counts its start commands that still run.
	appBusy    bool
	appRunning int
	// groups are the process groups the runner started for the app, with
	// their commands; halted are those ended by stopping the app, whose end
	// is no news. setupCancel stops a setup in progress, and setupHalted
	// says it was.
	groups      map[int]string
	halted      map[int]bool
	setupCancel context.CancelFunc
	setupHalted bool
	// stop finds servers started outside the runner, compose holds the
	// repository's Compose services, and ports, when set, replaces reading
	// the listening ports; all may be nil.
	stop    *stopper
	compose *composer
	ports   func() []int
	// appBy is who started the app that runs: "agent" when the agent
	// asked for it, else Factory for a person, a visitor or the run's
	// setting. subs hear how a start of the app goes.
	appBy string
	subs  []chan appNews
	// appWaiting: the app is to start once what it depends on is up.
	appWaiting bool
	// appKnown are the run's known servers the app was last started
	// from, when the repository has no factory.yml.
	appKnown []event.Service
	// appBefore are the ports that listened just before the app's own
	// commands started, such as the Compose services'.
	appBefore []int
}

// outputTail is how much of a service's output its exit event carries.
const outputTail = 4000

// start runs the service for c.Port in the background, unless something
// already listens there or this runner started it before and it still runs.
func (s *serviceSet) start(c event.Command) {
	if s.after != nil {
		select {
		case <-s.after:
		default:
			go func() {
				select {
				case <-s.after:
					s.startNow(c)
				case <-s.ctx.Done():
				}
			}()
			return
		}
	}
	s.startNow(c)
}

func (s *serviceSet) startNow(c event.Command) {
	svc := event.Service{Port: c.Port, Command: c.Text, Dir: c.Cwd}
	if svc.Dir == "" {
		svc.Dir = s.cwd
	}
	if svc.Port < 1 || svc.Port > 65535 || svc.Port == event.ForwardPort || svc.Command == "" {
		svc.Code, svc.Output = -1, "invalid service"
		s.em.emit(event.ServiceExited, svc)
		return
	}
	s.mu.Lock()
	if s.running == nil {
		s.running = map[int]bool{}
	}
	started := s.running[svc.Port]
	s.mu.Unlock()
	if started || listening(svc.Port) {
		svc.AlreadyRunning = true
		s.em.emit(event.ServiceStarted, svc)
		return
	}

	if err := os.MkdirAll(s.logDir, 0o700); err != nil {
		s.fail(svc, err)
		return
	}
	logPath := filepath.Join(s.logDir, strconv.Itoa(svc.Port)+".log")
	logf, err := os.OpenFile(logPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		s.fail(svc, err)
		return
	}
	cmd := exec.Command("sh", "-c", svc.Command)
	cmd.Dir = svc.Dir
	cmd.Env = withEnv(os.Environ(), s.envs.load(svc.Port, svc.Command, svc.Dir))
	cmd.Stdout, cmd.Stderr = logf, logf
	// A session of its own, as a server started in the background has, so
	// it outlives nothing it should not and gets no signals meant for the
	// runner.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		logf.Close()
		s.fail(svc, err)
		return
	}
	s.mu.Lock()
	s.running[svc.Port] = true
	s.mu.Unlock()
	pgid := cmd.Process.Pid
	s.track(pgid, svc.Command)
	s.em.emit(event.ServiceStarted, svc)

	go func() {
		err := cmd.Wait()
		logf.Close()
		s.mu.Lock()
		delete(s.running, svc.Port)
		s.mu.Unlock()
		if s.untrack(pgid) || s.ctx.Err() != nil {
			return // the app was stopped, or the sandbox is going to sleep
		}
		var exit *exec.ExitError
		switch {
		case err == nil:
			svc.Code = 0
		case errors.As(err, &exit):
			svc.Code = exit.ExitCode()
		default:
			svc.Code = -1
		}
		svc.Output = tail(logPath, outputTail)
		s.em.emit(event.ServiceExited, svc)
	}()
}

func (s *serviceSet) fail(svc event.Service, err error) {
	svc.Code, svc.Output = -1, fmt.Sprintf("could not start: %v", err)
	s.em.emit(event.ServiceExited, svc)
}

func listening(port int) bool {
	c, err := dialLocal(port)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// tail returns at most the last n bytes of a file.
func tail(path string, n int64) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() > n {
		_, _ = f.Seek(-n, io.SeekEnd)
	}
	b, _ := io.ReadAll(io.LimitReader(f, n))
	return string(b)
}
