// Package host runs sandboxes on one machine: it starts them, feeds the
// runner, records the event log, and cleans up.
package host

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"time"

	"factory/internal/event"
)

type TurnOptions struct {
	RunID       string // empty starts a new run
	Prompt      string
	Owner       string // the person who triggered the run
	Image       string
	Runtime     string
	Credentials string // env file handed to the sandbox, never read here
	Memory      string
	CPUs        string
	// IdleTimeout and Keep, when set, become the run's own values.
	IdleTimeout *Duration
	Keep        *Duration
	MaxRuntime  time.Duration // hard limit for this turn; zero uses the host setting
	Out         io.Writer     // optional mirror of the run's events from now on
}

// Manager owns the live sandboxes of this process. A sandbox serves any
// number of turns of one run and goes to sleep after the idle timeout: the
// container is removed, the work state stays on volumes, and the next turn
// starts a new sandbox on them.
type Manager struct {
	Store Store
	// Settings supplies the current host settings. It is asked each time a
	// value is needed, so changes apply without a restart.
	Settings func() Settings

	// spawn builds the command that runs a sandbox with its stdio attached.
	// Nil means the Docker CLI; tests replace it.
	spawn func(dockerArgs []string) *exec.Cmd

	mu   sync.Mutex
	live map[string]*sandbox
}

func (m *Manager) settings() Settings {
	if m.Settings != nil {
		return m.Settings()
	}
	return DefaultSettings()
}

type sandbox struct {
	m   *Manager
	run *Run
	cmd *exec.Cmd

	mu         sync.Mutex // guards everything below and writes to stdin
	stdin      io.WriteCloser
	events     *os.File
	seq        int64
	mirror     io.Writer
	turnDone   chan error // non-nil while a turn is in progress
	turnTimer  *time.Timer
	idleTimer  *time.Timer
	lifeTimer  *time.Timer
	stopping   bool
	stopReason string
	gone       chan struct{}
}

func (sb *sandbox) record(e event.Event) {
	e.Seq, e.Run = sb.seq, sb.run.ID
	sb.seq++
	b, _ := json.Marshal(e)
	b = append(b, '\n')
	_, _ = sb.events.Write(b)
	if sb.mirror != nil {
		_, _ = sb.mirror.Write(b)
	}
}

func (sb *sandbox) send(c event.Command) {
	b, _ := json.Marshal(c)
	_, _ = sb.stdin.Write(append(b, '\n'))
}

// acquire returns the run's live sandbox, starting one if needed. The
// caller holds m.mu.
func (m *Manager) acquire(ctx context.Context, o TurnOptions) (*sandbox, error) {
	if m.live == nil {
		m.live = map[string]*sandbox{}
	}
	sb := m.live[o.RunID]
	// A sandbox that is shutting down cannot be used; wait until it is gone.
	for sb != nil {
		sb.mu.Lock()
		stopping := sb.stopping
		sb.mu.Unlock()
		if !stopping {
			break
		}
		m.mu.Unlock()
		<-sb.gone
		m.mu.Lock()
		sb = m.live[o.RunID]
	}

	if sb == nil {
		var run *Run
		created := false
		if o.RunID == "" {
			id := NewRunID()
			run = &Run{
				ID: id, Owner: o.Owner, Image: o.Image, Runtime: o.Runtime, Keep: m.settings().Keep,
				WorkVolume: "factory-" + id + "-work", HomeVolume: "factory-" + id + "-home",
				Created: time.Now().UTC(),
			}
			for _, v := range []string{run.WorkVolume, run.HomeVolume} {
				if err := createVolume(ctx, v, id); err != nil {
					return nil, err
				}
			}
			created = true
		} else {
			var err error
			if run, err = m.Store.Load(o.RunID); err != nil {
				return nil, fmt.Errorf("run %s: %w", o.RunID, err)
			}
			switch run.State {
			case StateRunning:
				return nil, fmt.Errorf("run %s has a turn in progress elsewhere, or was interrupted and cleanup has not released it yet", run.ID)
			case StateExpired:
				return nil, fmt.Errorf("run %s has expired, its work state is gone (%s)", run.ID, run.ExpiredWhy)
			}
		}
		var err error
		if sb, err = m.startSandbox(run, o, created); err != nil {
			return nil, err
		}
		m.live[run.ID] = sb
	}

	sb.mu.Lock()
	if o.IdleTimeout != nil {
		sb.run.IdleTimeout = o.IdleTimeout
	}
	if o.Keep != nil && *o.Keep > 0 {
		sb.run.Keep = *o.Keep
	}
	sb.mu.Unlock()
	return sb, nil
}

// Prompt starts a turn: on the run's live sandbox if there is one, otherwise
// in a fresh sandbox on the run's volumes. It returns once the turn has
// begun. The channel reports how the turn ended.
func (m *Manager) Prompt(ctx context.Context, o TurnOptions) (Run, <-chan error, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sb, err := m.acquire(ctx, o)
	if err != nil {
		return Run{}, nil, err
	}
	sb.mu.Lock()
	defer sb.mu.Unlock()
	run := sb.run
	if sb.turnDone != nil {
		return Run{}, nil, fmt.Errorf("run %s already has a turn in progress", run.ID)
	}
	if sb.idleTimer != nil {
		sb.idleTimer.Stop()
	}
	sb.mirror = o.Out
	run.Turns++
	run.State = StateRunning
	run.ExpiresAt = nil
	if err := m.Store.Save(run); err != nil {
		return Run{}, nil, err
	}
	done := make(chan error, 1)
	sb.turnDone = done
	by := o.Owner
	if by == "" {
		by = run.Owner
	}
	sb.record(event.New(event.TurnStarted, map[string]any{"turn": run.Turns}))
	sb.record(event.New(event.UserMessage, map[string]string{"text": o.Prompt, "owner": by}))
	sb.send(event.Command{Type: "prompt", Text: o.Prompt})
	limit := o.MaxRuntime
	if limit <= 0 {
		limit = time.Duration(m.settings().MaxTurnRuntime)
	}
	sb.turnTimer = time.AfterFunc(limit, func() {
		sb.kill(fmt.Sprintf("turn exceeded the maximum runtime of %s", Duration(limit)))
	})
	return *run, done, nil
}

// Wake starts a sandbox for an existing run without giving it work, so the
// next turn begins without the start-up delay.
func (m *Manager) Wake(ctx context.Context, o TurnOptions) (Run, error) {
	if o.RunID == "" {
		return Run{}, errors.New("wake needs a run")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	sb, err := m.acquire(ctx, o)
	if err != nil {
		return Run{}, err
	}
	sb.mu.Lock()
	defer sb.mu.Unlock()
	if sb.turnDone == nil {
		sb.armIdleLocked(true)
	}
	return *sb.run, m.Store.Save(sb.run)
}

// Update changes a run's own idle timeout and retention. setIdle with a nil
// idle clears the override, so the host setting applies again. A waiting
// sandbox picks up the new idle timeout at once.
func (m *Manager) Update(runID string, setIdle bool, idle, keep *Duration) (Run, error) {
	m.mu.Lock()
	sb := m.live[runID]
	m.mu.Unlock()
	apply := func(r *Run) {
		if setIdle {
			r.IdleTimeout = idle
		}
		if keep != nil && *keep > 0 {
			r.Keep = *keep
			if r.ExpiresAt != nil {
				exp := time.Now().UTC().Add(time.Duration(r.Keep))
				r.ExpiresAt = &exp
			}
		}
	}
	if sb != nil {
		sb.mu.Lock()
		defer sb.mu.Unlock()
		apply(sb.run)
		if setIdle && sb.turnDone == nil && !sb.stopping {
			sb.armIdleLocked(true)
		}
		return *sb.run, m.Store.Save(sb.run)
	}
	run, err := m.Store.Load(runID)
	if err != nil {
		return Run{}, err
	}
	if run.State == StateExpired {
		return Run{}, fmt.Errorf("run %s has expired", runID)
	}
	apply(run)
	return *run, m.Store.Save(run)
}

// Delete stops the run's sandbox and removes its work state now. The record
// and the event log stay.
func (m *Manager) Delete(ctx context.Context, runID string) (Run, error) {
	m.Stop(runID, "run deleted")
	run, err := m.Store.Load(runID)
	if err != nil {
		return Run{}, err
	}
	if run.State == StateRunning {
		return Run{}, fmt.Errorf("run %s has a turn in progress elsewhere", runID)
	}
	if run.State != StateExpired {
		if err := Expire(ctx, m.Store, run, "deleted by request"); err != nil {
			return Run{}, err
		}
	}
	return *run, nil
}

// armIdleLocked (re)starts the countdown to sleep for a sandbox that has no
// turn in progress. With justWoke, a timeout of zero does not put it straight
// back to sleep; it then sleeps after its next turn.
func (sb *sandbox) armIdleLocked(justWoke bool) {
	if sb.idleTimer != nil {
		sb.idleTimer.Stop()
	}
	idle := sb.m.settings().IdleTimeout
	if sb.run.IdleTimeout != nil {
		idle = *sb.run.IdleTimeout
	}
	switch {
	case idle < 0:
	case idle == 0:
		if !justWoke {
			sb.stopLocked("set to sleep right after a turn")
		}
	default:
		sb.idleTimer = time.AfterFunc(time.Duration(idle), func() { sb.stop(fmt.Sprintf("idle for %s", idle)) })
	}
}

func (m *Manager) startSandbox(run *Run, o TurnOptions, created bool) (*sandbox, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(m.Store.runDir(run.ID), 0o700); err != nil {
		return nil, err
	}
	events, err := os.OpenFile(m.Store.EventsPath(run.ID), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	logf, err := os.OpenFile(m.Store.LogPath(run.ID), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		events.Close()
		return nil, err
	}

	lifetime := time.Duration(m.settings().MaxLifetime)
	run.Container = fmt.Sprintf("factory-%s-s%d", run.ID, time.Now().Unix())
	args := []string{
		"run", "-i", "--rm", "--name", run.Container,
		"--label", LabelManaged + "=true",
		"--label", LabelRun + "=" + run.ID,
		"--label", LabelDeadline + "=" + strconv.FormatInt(time.Now().Add(lifetime).Unix(), 10),
		"--runtime", run.Runtime,
		"--memory", o.Memory, "--cpus", o.CPUs,
		"--cap-drop", "ALL", "--security-opt", "no-new-privileges",
		"-v", run.WorkVolume + ":/work",
		"-v", run.HomeVolume + ":/home/node",
		"-v", self + ":/factory/factory:ro",
	}
	if o.Credentials != "" {
		args = append(args, "--env-file", o.Credentials)
	}
	args = append(args, run.Image, "/factory/factory", "runner")

	cmd := exec.Command("docker", args...)
	if m.spawn != nil {
		cmd = m.spawn(args)
	}
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	cmd.Stderr = logf
	if err := cmd.Start(); err != nil {
		events.Close()
		logf.Close()
		return nil, err
	}
	sb := &sandbox{m: m, run: run, cmd: cmd, stdin: stdin, events: events, mirror: o.Out,
		seq: m.Store.eventCount(run.ID), gone: make(chan struct{})}
	sb.mu.Lock()
	if created {
		sb.record(event.New(event.RunCreated, map[string]string{"owner": run.Owner, "image": run.Image}))
	}
	sb.record(event.New(event.SandboxStarted, map[string]any{
		"container": run.Container, "runtime": run.Runtime, "resumed": run.SessionID != ""}))
	sb.send(event.Command{Type: "start", SessionID: run.SessionID, Cwd: "/work"})
	sb.lifeTimer = time.AfterFunc(lifetime, func() {
		sb.kill(fmt.Sprintf("sandbox reached its maximum lifetime of %s", Duration(lifetime)))
	})
	sb.mu.Unlock()
	go sb.readLoop(stdout, logf)
	return sb, nil
}

func (sb *sandbox) readLoop(stdout io.Reader, logf *os.File) {
	br := bufio.NewReaderSize(stdout, 1<<20)
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 1 {
			var e event.Event
			if json.Unmarshal(line, &e) == nil && e.Type != "" {
				sb.handle(e)
			}
		}
		if err != nil {
			break
		}
	}
	waitErr := sb.cmd.Wait()

	sb.mu.Lock()
	for _, t := range []*time.Timer{sb.turnTimer, sb.idleTimer, sb.lifeTimer} {
		if t != nil {
			t.Stop()
		}
	}
	reason := sb.stopReason
	if reason == "" {
		reason = fmt.Sprintf("sandbox ended unexpectedly (%v), see %s", waitErr, sb.m.Store.LogPath(sb.run.ID))
	}
	if sb.turnDone != nil {
		sb.record(event.New(event.TurnFailed, map[string]string{"message": reason}))
		sb.endTurnLocked(reason)
	}
	sb.stopping = true
	sb.run.Container = ""
	expires := time.Now().UTC().Add(time.Duration(sb.run.Keep))
	sb.run.ExpiresAt = &expires
	sb.record(event.New(event.SandboxStopped, map[string]any{"reason": reason, "state": sb.run.State, "expiresAt": expires}))
	_ = sb.m.Store.Save(sb.run)
	sb.events.Close()
	logf.Close()
	sb.mu.Unlock()

	sb.m.mu.Lock()
	if sb.m.live[sb.run.ID] == sb {
		delete(sb.m.live, sb.run.ID)
	}
	sb.m.mu.Unlock()
	close(sb.gone)
}

func (sb *sandbox) handle(e event.Event) {
	sb.mu.Lock()
	defer sb.mu.Unlock()
	failure := ""
	switch e.Type {
	case event.SessionStarted:
		var d struct {
			SessionID string `json:"sessionId"`
		}
		_ = json.Unmarshal(e.Data, &d)
		sb.run.SessionID = d.SessionID
		_ = sb.m.Store.Save(sb.run)
	case event.SessionInfo:
		var d struct {
			Title string `json:"title"`
		}
		_ = json.Unmarshal(e.Data, &d)
		sb.run.Title = d.Title
	case event.TurnFailed:
		var d struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(e.Data, &d)
		if failure = d.Message; failure == "" {
			failure = "turn failed"
		}
	}
	sb.record(e)
	if (e.Type == event.TurnCompleted || e.Type == event.TurnFailed) && sb.turnDone != nil {
		sb.endTurnLocked(failure)
		sb.armIdleLocked(false)
	}
}

// endTurnLocked settles the turn in progress. The sandbox may stay alive.
func (sb *sandbox) endTurnLocked(failure string) {
	if sb.turnTimer != nil {
		sb.turnTimer.Stop()
	}
	sb.run.State = StateIdle
	var err error
	if failure != "" {
		sb.run.State = StateFailed
		err = errors.New(failure)
	}
	expires := time.Now().UTC().Add(time.Duration(sb.run.Keep))
	sb.run.ExpiresAt = &expires
	_ = sb.m.Store.Save(sb.run)
	sb.turnDone <- err
	sb.turnDone = nil
}

// stop asks the runner to exit and removes the container if it does not.
func (sb *sandbox) stop(reason string) {
	sb.mu.Lock()
	defer sb.mu.Unlock()
	sb.stopLocked(reason)
}

func (sb *sandbox) stopLocked(reason string) {
	if sb.stopping || sb.turnDone != nil {
		return // already stopping, or a new turn arrived just before the idle timer fired
	}
	sb.stopping = true
	sb.stopReason = reason
	sb.send(event.Command{Type: "close"})
	_ = sb.stdin.Close()
	name := sb.run.Container
	time.AfterFunc(15*time.Second, func() {
		select {
		case <-sb.gone:
		default:
			_, _ = docker(context.Background(), "kill", name)
		}
	})
}

func (sb *sandbox) kill(reason string) {
	sb.mu.Lock()
	if sb.stopReason == "" {
		sb.stopReason = reason
	}
	sb.stopping = true
	name := sb.run.Container
	sb.mu.Unlock()
	_, _ = docker(context.Background(), "kill", name)
}

// Stop ends a run's sandbox, if it has one, and waits until it is gone.
// A turn in progress is ended as failed.
func (m *Manager) Stop(runID, reason string) {
	m.mu.Lock()
	sb := m.live[runID]
	m.mu.Unlock()
	if sb == nil {
		return
	}
	sb.mu.Lock()
	busy := sb.turnDone != nil
	sb.mu.Unlock()
	if busy {
		sb.kill(reason)
	} else {
		sb.stop(reason)
	}
	<-sb.gone
}

// Wait blocks until the run has no live sandbox in this process.
func (m *Manager) Wait(runID string) {
	m.mu.Lock()
	sb := m.live[runID]
	m.mu.Unlock()
	if sb != nil {
		<-sb.gone
	}
}

// Shutdown stops every live sandbox. Their runs keep their work state.
func (m *Manager) Shutdown(reason string) {
	m.mu.Lock()
	ids := make([]string, 0, len(m.live))
	for id := range m.live {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func() { defer wg.Done(); m.Stop(id, reason) }()
	}
	wg.Wait()
}
