// Package host runs sandboxes on one machine: it starts them, feeds the
// runner, records the event log, and cleans up.
package host

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"factory/internal/event"
	"factory/internal/inspect"
	"factory/internal/repo"
)

type TurnOptions struct {
	RunID string // empty starts a new run
	// NewID, for a new run, is the id the caller chose for it. The central
	// server picks ids so it knows the run before its host reports it.
	NewID       string
	Prompt      string
	Images      []Upload // pictures sent with the prompt
	Owner       string   // the person who triggered the run
	Image       string
	Runtime     string
	Credentials string // env file handed to the sandbox when there is no egress, never read here
	// Credential and Env, when set, become the run's: the id of the
	// credential the central server lends it, and the variables the agent
	// gets in its place (placeholders, never secrets). They apply from the
	// next sandbox on.
	Credential string
	Env        map[string]string
	// Profile is the agent profile the run started from, for the record.
	Profile string
	// Roles, when set, become the run's other agents besides the worker:
	// role to profile id.
	Roles map[string]string
	// Kit, when not nil, becomes the files the agent gets as managed
	// settings, by path: instructions, permission rules, skills, helpers.
	Kit map[string]string
	// Folder, when not nil, becomes the run's: the project whose folder
	// its sandboxes get, "" for none. It applies from the next sandbox on.
	Folder *string
	Memory string
	CPUs   string
	// IdleTimeout and Keep, when set, become the run's own values.
	IdleTimeout *Duration
	Keep        *Duration
	MaxRuntime  time.Duration // hard limit for this turn; zero uses the host setting
	// Config sets agent options (model, effort, mode, ...) by id. They are
	// stored with the run and applied again in every new sandbox.
	Config map[string]string
	Out    io.Writer // optional mirror of the run's events from now on
	// Advisor, with SetAdvisor, becomes the run's advisor; nil removes it.
	// FromAdvisor marks a turn the advisor started with its notes.
	Advisor     *event.Advisor
	SetAdvisor  bool
	FromAdvisor bool
	// Compact marks the turn the host starts to compact the agent's
	// context before the sandbox sleeps.
	Compact bool
	// HandOver marks the turn in which the worker writes its handover to
	// a fresh session.
	HandOver bool
	// Source, for a new run, is where it came from.
	Source *Source
	// Repo, for a new run, is the repository to clone and the branch to
	// work on.
	Repo *Repo
	// StartApp, for a new run, starts the repository's app whenever its
	// sandbox starts. AppQuiet keeps it from asking what to do when the
	// repository has no factory.yml.
	StartApp bool
	AppQuiet bool
	// Reach, for a new run, are destinations it may reach beyond the
	// server's allowlist, as allowlist entries.
	Reach []string
	// MCP, when not nil, become the run's MCP servers; they apply from its
	// next session on.
	MCP []MCPServer
	// NewSession has the worker take the message in a new session, without
	// what was said before and without a briefing. The sandbox stays.
	NewSession bool
	// Standing, for a new run, keeps its work state until it is deleted.
	Standing bool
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
	// attach builds the command that runs a person's shell in a sandbox.
	// Nil means the Docker CLI; tests replace it.
	attach func(dockerArgs []string) *exec.Cmd

	// HostID marks the containers and volumes this manager makes, so cleanup
	// on another host sharing the Docker engine leaves them alone.
	HostID string

	// PreviewDomain, when set, publishes the ports something listens on in a
	// sandbox at <port>-<run's preview key>.<PreviewDomain>. Serving those
	// addresses is up to the caller, through DialPort. PreviewScheme is http
	// unless set.
	PreviewDomain string
	PreviewScheme string

	// Egress, when set, puts sandboxes on a network of their own with no
	// way out but the egress gateway.
	Egress *Egress

	mu   sync.Mutex
	live map[string]*sandbox
	// ImageProblem, when set, says why sandboxes cannot start for want of
	// their image.
	ImageProblem func() string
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

	mu     sync.Mutex // guards everything below and writes to stdin
	stdin  io.WriteCloser
	events *os.File
	seq    int64
	mirror io.Writer
	// turns are the prompts the agent is working on, oldest first. The
	// sandbox is busy while there is one; a message sent meanwhile joins
	// the work in progress.
	turns []*turn
	// open holds the requests waiting for a person, by id, with their kind.
	open       map[string]string
	clock      turnClock
	idleTimer  *time.Timer
	lifeTimer  *time.Timer
	lifeOver   string // why the sandbox ends once nothing works in it
	stopping   bool
	stopReason string
	gone       chan struct{}
	// fwdKey lets the host through the runner to the sandbox's ports; ip is
	// the sandbox's address, looked up when first needed.
	fwdKey string
	ip     string
	// ready: the runner's session started, and with it the listener the
	// host reaches the sandbox's ports through.
	ready bool
	// env is what the agent got for its credential when the sandbox
	// started; pendingCred is a credential of another kind, pendingProfile
	// another profile, that take over once the agent is idle.
	env            map[string]string
	pendingCred    *CredentialChange
	pendingProfile *ProfileChange
	touched        time.Time
	adv            advising
	ctx            contextState
	hand           handing
	// asides is how many questions about the code wait for an answer.
	asides int
	// closed means the sandbox has ended and its log file is closed; gitOp
	// names the commit or push running in it for a person.
	closed bool
	gitOp  string
	// veth is the sandbox's port on the bridge while it is locked to the
	// sandbox's own addresses; only sandboxes with Docker inside are.
	veth string
	// mem is what was last seen of the sandbox's memory.
	mem memState
	// since is when the sandbox started, active when it last had a turn,
	// a visit or a wake; app is whether its app was started and not
	// stopped since.
	since, active time.Time
	app, appRan   bool
	// appBy is "agent" when the app runs because the agent asked for it;
	// visited is when the preview was last opened, previews how many of
	// its connections are open; tidyTimer stops what the agent started a
	// while after its turn (tidy.go).
	appBy     string
	visited   time.Time
	previews  int
	tidyTimer *time.Timer
}

type turn struct {
	n    int
	done chan error
}

// turnClock enforces the maximum runtime of a busy period. It does not run
// while the agent waits for a person.
type turnClock struct {
	timer    *time.Timer
	on       bool
	paused   bool
	left     time.Duration
	deadline time.Time
}

func (sb *sandbox) busy() bool { return len(sb.turns) > 0 }

func (sb *sandbox) startClockLocked(limit time.Duration) {
	if sb.clock.on {
		return
	}
	sb.clock = turnClock{on: true, paused: len(sb.open) > 0, left: limit}
	if !sb.clock.paused {
		sb.runClockLocked()
	}
}

func (sb *sandbox) runClockLocked() {
	c := &sb.clock
	c.paused = false
	c.deadline = time.Now().Add(c.left)
	limit := sb.m.turnLimit()
	c.timer = time.AfterFunc(c.left, func() {
		sb.kill(fmt.Sprintf("turn exceeded the maximum runtime of %s", Duration(limit)))
	})
}

func (sb *sandbox) pauseClockLocked() {
	c := &sb.clock
	if !c.on || c.paused {
		return
	}
	c.timer.Stop()
	c.paused = true
	if c.left = time.Until(c.deadline); c.left < time.Millisecond {
		c.left = time.Millisecond
	}
}

func (sb *sandbox) resumeClockLocked() {
	if sb.clock.on && sb.clock.paused {
		sb.runClockLocked()
	}
}

func (sb *sandbox) stopClockLocked() {
	if sb.clock.timer != nil {
		sb.clock.timer.Stop()
	}
	sb.clock = turnClock{}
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
	sb.m.Store.changed(sb.run.ID)
	sb.note(e)
}

func (sb *sandbox) send(c event.Command) {
	b, _ := json.Marshal(c)
	_, _ = sb.stdin.Write(append(b, '\n'))
}

// acquire returns the run's live sandbox, starting one if needed. The
// caller holds m.mu.
// settledLocked returns the run's live sandbox, if any, once one that is
// shutting down is gone: it cannot be used. The caller holds m.mu, which is
// let go while waiting.
func (m *Manager) settledLocked(runID string) *sandbox {
	sb := m.live[runID]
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
		sb = m.live[runID]
	}
	return sb
}

func (m *Manager) acquire(ctx context.Context, o TurnOptions) (*sandbox, error) {
	if m.live == nil {
		m.live = map[string]*sandbox{}
	}
	sb := m.settledLocked(o.RunID)

	if sb == nil {
		var run *Run
		created := false
		if o.RunID == "" {
			id := o.NewID
			if id == "" {
				id = NewRunID()
			}
			if _, err := m.Store.Load(id); err == nil {
				return nil, fmt.Errorf("run %s exists already", id)
			}
			reach, err := newReach(o.Reach)
			if err != nil {
				return nil, err
			}
			run = &Run{
				ID: id, Owner: o.Owner, Image: o.Image, Runtime: o.Runtime, Keep: m.settings().Keep, Source: o.Source, Repo: o.Repo.clone(),
				StartApp: o.StartApp, AppQuiet: o.AppQuiet, Reach: reach, Standing: o.Standing,
				WorkVolume: "factory-" + id + "-work", HomeVolume: "factory-" + id + "-home",
				Created: time.Now().UTC(),
			}
			mergeConfig(run, o.Config)
			applyCredential(run, o)
			for _, v := range []string{run.WorkVolume, run.HomeVolume} {
				if err := createVolume(ctx, v, id, m.HostID); err != nil {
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
			case StateRunning, StateWaiting:
				return nil, fmt.Errorf("run %s has a turn in progress elsewhere, or was interrupted and cleanup has not released it yet", run.ID)
			case StateExpired:
				return nil, fmt.Errorf("run %s has expired, its work state is gone (%s)", run.ID, run.ExpiredWhy)
			}
			mergeConfig(run, o.Config)
			applyCredential(run, o)
		}
		var err error
		if sb, err = m.startSandbox(run, o, created); err != nil {
			return nil, err
		}
		m.live[run.ID] = sb
	} else if len(o.Config) > 0 {
		sb.mu.Lock()
		mergeConfig(sb.run, o.Config)
		sb.send(event.Command{Type: "config", Config: o.Config})
		sb.mu.Unlock()
	}
	if sb != nil && o.RunID != "" {
		// A message with a credential of another kind than the live sandbox
		// was started for needs a new sandbox.
		sb.mu.Lock()
		stale, busy := sb.staleCredential(o.Env), sb.busy()
		sb.mu.Unlock()
		if stale {
			if busy {
				return nil, ErrSwitchBusy
			}
			sb.stop(restartReason)
			m.mu.Unlock()
			<-sb.gone
			m.mu.Lock()
			return m.acquire(ctx, o)
		}
	}

	sb.mu.Lock()
	applyCredential(sb.run, o)
	if o.IdleTimeout != nil {
		sb.run.IdleTimeout = o.IdleTimeout
	}
	if o.Keep != nil && (*o.Keep > 0 || *o.Keep == Never && sb.run.Standing) {
		sb.run.Keep = *o.Keep
	}
	sb.mu.Unlock()
	return sb, nil
}

// Prompt starts a turn: on the run's live sandbox if there is one, otherwise
// in a fresh sandbox on the run's volumes. It returns once the turn has
// begun. The channel reports how the turn ended.
func (m *Manager) Prompt(ctx context.Context, o TurnOptions) (Run, <-chan error, error) {
	if o.Prompt == "" && len(o.Images) == 0 {
		return Run{}, nil, errors.New("a turn needs a prompt or a picture")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if o.NewSession && o.RunID != "" {
		if err := m.newSessionLocked(o); err != nil {
			return Run{}, nil, err
		}
	}
	sb, err := m.acquire(ctx, o)
	if err != nil {
		return Run{}, nil, err
	}
	sb.mu.Lock()
	defer sb.mu.Unlock()
	if sb.gitOp != "" {
		return Run{}, nil, fmt.Errorf("Factory is running a %s in the sandbox; send the message again in a moment", sb.gitOp)
	}
	if sb.hand.turn != 0 && !o.HandOver {
		return Run{}, nil, ErrHandingOver
	}
	run := sb.run
	atts, imgs, err := m.Store.SaveUploads(run.ID, o.Images)
	if err != nil {
		return Run{}, nil, err
	}
	if sb.idleTimer != nil {
		sb.idleTimer.Stop()
	}
	sb.active = time.Now().UTC()
	sb.stopTidyLocked()
	sb.mirror = o.Out
	if o.SetAdvisor {
		run.Advisor = o.Advisor
	}
	if !o.FromAdvisor && !o.Compact && !o.HandOver {
		sb.adv.base = o
		// Turns of Factory's own leave the MCP servers as the record has
		// them; they may have changed since this message.
		sb.adv.base.MCP = nil
		sb.ctx.personTurn()
	}
	run.Turns++
	if len(sb.open) == 0 {
		run.State = StateRunning
	}
	run.ExpiresAt = nil
	if err := m.Store.Save(run); err != nil {
		return Run{}, nil, err
	}
	t := &turn{n: run.Turns, done: make(chan error, 1)}
	sb.turns = append(sb.turns, t)
	by := o.Owner
	if by == "" {
		by = run.Owner
	}
	sb.record(event.New(event.TurnStarted, map[string]any{"turn": t.n, "joins": len(sb.turns) > 1}))
	msg := map[string]any{"text": o.Prompt, "owner": by, "turn": t.n}
	if len(atts) > 0 {
		msg["images"] = atts
	}
	text := o.Prompt
	if o.HandOver {
		msg["handover"] = true
		sb.hand.turn = t.n
	} else if o.Compact {
		msg["compact"] = true
		sb.ctx.compactTurn = t.n
	} else if o.FromAdvisor {
		msg["advisor"] = true
		if sb.adv.followUp == nil {
			sb.adv.followUp = map[int]bool{}
		}
		sb.adv.followUp[t.n] = true
	} else {
		text = sb.withNitsLocked(text)
	}
	if !o.Compact && !o.HandOver && run.Reach != nil && len(run.Reach.News) > 0 {
		text = sb.withReachNewsLocked(text)
		_ = m.Store.Save(run)
	}
	if !o.Compact && !o.HandOver && run.Briefing != "" {
		text = sb.withBriefingLocked(text)
		msg["briefed"] = true
		_ = m.Store.Save(run)
	}
	sb.record(event.New(event.UserMessage, msg))
	sb.send(event.Command{Type: "prompt", Text: text, Images: imgs, Turn: t.n})
	limit := o.MaxRuntime
	if limit <= 0 {
		limit = m.turnLimit()
	}
	sb.startClockLocked(limit)
	return run.copy(), t.done, nil
}

func (m *Manager) turnLimit() time.Duration { return time.Duration(m.settings().MaxTurnRuntime) }

// ErrNotBusy means the run has no turn in progress.
var ErrNotBusy = errors.New("the run has no turn in progress")

// ErrNoRequest means there is no open request with that id.
var ErrNoRequest = errors.New("no open request with that id")

func (m *Manager) liveSandbox(runID string) *sandbox {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.live[runID]
}

// Cancel stops the agent's current work. The sandbox stays awake and the
// turns in progress end with stop reason "cancelled".
func (m *Manager) Cancel(runID string) error {
	sb := m.liveSandbox(runID)
	if sb == nil {
		return ErrNotBusy
	}
	sb.mu.Lock()
	defer sb.mu.Unlock()
	if !sb.busy() || sb.stopping {
		return ErrNotBusy
	}
	sb.send(event.Command{Type: "cancel"})
	return nil
}

// Answer settles a request the agent is waiting on: a permission request
// with one of its option ids, a question with an action (accept, decline,
// cancel) and, on accept, the form's content.
func (m *Manager) Answer(runID, requestID string, a event.Answer, by string) error {
	sb := m.liveSandbox(runID)
	if sb == nil {
		return ErrNoRequest
	}
	sb.mu.Lock()
	defer sb.mu.Unlock()
	kind, ok := sb.open[requestID]
	if !ok || sb.stopping {
		return ErrNoRequest
	}
	switch kind {
	case event.PermissionAsked:
		if a.OptionID == "" {
			return errors.New("a permission request needs an optionId")
		}
		a.Action, a.Content = "", nil
	case event.QuestionAsked:
		switch a.Action {
		case "accept", "decline", "cancel":
		default:
			return errors.New("a question needs an action: accept, decline or cancel")
		}
		a.OptionID = ""
	}
	sb.send(event.Command{Type: "answer", RequestID: requestID, Answer: &a, By: by})
	return nil
}

// SetConfig changes agent options of a run. They are stored with the run;
// a live sandbox applies them at once, otherwise the next one does. An
// empty value stops Factory from setting that option again.
func (m *Manager) SetConfig(runID string, c map[string]string) (Run, error) {
	if sb := m.liveSandbox(runID); sb != nil {
		sb.mu.Lock()
		defer sb.mu.Unlock()
		if !sb.stopping {
			mergeConfig(sb.run, c)
			set := map[string]string{}
			for k, v := range c {
				if v != "" {
					set[k] = v
				}
			}
			if len(set) > 0 {
				sb.send(event.Command{Type: "config", Config: set})
			}
			return sb.run.copy(), m.Store.Save(sb.run)
		}
	}
	run, err := m.Store.Load(runID)
	if err != nil {
		return Run{}, err
	}
	if run.State == StateExpired {
		return Run{}, fmt.Errorf("run %s has expired", runID)
	}
	mergeConfig(run, c)
	return run.copy(), m.Store.Save(run)
}

func mergeConfig(r *Run, c map[string]string) {
	for k, v := range c {
		if v == "" {
			delete(r.Config, k)
			continue
		}
		if r.Config == nil {
			r.Config = map[string]string{}
		}
		r.Config[k] = v
	}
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
	if !sb.busy() {
		sb.armIdleLocked(true)
	}
	return sb.run.copy(), m.Store.Save(sb.run)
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
		if keep != nil && (*keep > 0 || *keep == Never && r.Standing) {
			r.Keep = *keep
			if r.ExpiresAt != nil {
				r.ExpiresAt = r.expiry(time.Now())
			}
		}
	}
	if sb != nil {
		sb.mu.Lock()
		defer sb.mu.Unlock()
		apply(sb.run)
		if setIdle && !sb.busy() && !sb.stopping {
			sb.armIdleLocked(true)
		}
		return sb.run.copy(), m.Store.Save(sb.run)
	}
	run, err := m.Store.Load(runID)
	if err != nil {
		return Run{}, err
	}
	if run.State == StateExpired {
		return Run{}, fmt.Errorf("run %s has expired", runID)
	}
	apply(run)
	return run.copy(), m.Store.Save(run)
}

// SetRoles replaces the agents beside the worker that take part in a run.
func (m *Manager) SetRoles(runID string, roles map[string]string) (Run, error) {
	m.mu.Lock()
	sb := m.live[runID]
	m.mu.Unlock()
	if sb != nil {
		sb.mu.Lock()
		defer sb.mu.Unlock()
		sb.run.Roles = maps.Clone(roles)
		if roles["advisor"] == "" {
			sb.run.Advisor = nil
		}
		return sb.run.copy(), m.Store.Save(sb.run)
	}
	run, err := m.Store.Load(runID)
	if err != nil {
		return Run{}, err
	}
	run.Roles = maps.Clone(roles)
	if roles["advisor"] == "" {
		run.Advisor = nil
	}
	return run.copy(), m.Store.Save(run)
}

// Delete stops the run's sandbox and removes its work state now. The record
// and the event log stay.
func (m *Manager) Delete(ctx context.Context, runID string) (Run, error) {
	m.Stop(runID, "run deleted")
	run, err := m.Store.Load(runID)
	if err != nil {
		return Run{}, err
	}
	if run.State == StateRunning || run.State == StateWaiting {
		return Run{}, fmt.Errorf("run %s has a turn in progress elsewhere", runID)
	}
	if run.State != StateExpired {
		if err := Expire(ctx, m.Store, run, "deleted by request"); err != nil {
			return Run{}, err
		}
	}
	return run.copy(), nil
}

// armIdleLocked (re)starts the countdown to sleep for a sandbox that has no
// turn in progress. With justWoke, a timeout of zero does not put it straight
// back to sleep; it then sleeps after its next turn.
func (sb *sandbox) armIdleLocked(justWoke bool) {
	sb.active = time.Now().UTC()
	if sb.idleTimer != nil {
		sb.idleTimer.Stop()
	}
	// The turn that compacted the context before sleep has ended.
	if reason := sb.ctx.sleepAfter; reason != "" {
		sb.ctx.sleepAfter = ""
		sb.stopLocked(reason)
		return
	}
	// A standing run's sandbox outlived its lifetime in a turn.
	if reason := sb.lifeOver; reason != "" {
		sb.stopLocked(reason)
		return
	}
	idle := sb.m.settings().IdleTimeout
	if sb.run.IdleTimeout != nil {
		idle = *sb.run.IdleTimeout
	}
	switch {
	case idle < 0:
	case idle == 0:
		if !justWoke {
			sb.sleepLocked("set to sleep right after a turn")
		}
	default:
		sb.idleTimer = time.AfterFunc(time.Duration(idle), func() {
			sb.mu.Lock()
			defer sb.mu.Unlock()
			sb.sleepLocked(fmt.Sprintf("idle for %s", idle))
		})
	}
}

func (m *Manager) startSandbox(run *Run, o TurnOptions, created bool) (*sandbox, error) {
	if e := m.Egress; e != nil && e.Gateway == "" {
		return nil, fmt.Errorf("sandboxes on this host have no way out yet: %s", e.Problem)
	}
	if m.ImageProblem != nil {
		if p := m.ImageProblem(); p != "" {
			return nil, errors.New(p)
		}
	}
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
	if run.PreviewKey == "" {
		run.PreviewKey = newPreviewKey()
	}
	run.Container = fmt.Sprintf("factory-%s-s%d", run.ID, time.Now().Unix())
	// Docker's init is PID 1, so what loses its parent is reaped; the
	// runner cannot do that without taking its own children's exits.
	args := []string{
		"run", "-i", "--rm", "--init", "--name", run.Container,
		"--label", LabelManaged + "=true",
		"--label", LabelRun + "=" + run.ID,
		"--label", LabelDeadline + "=" + strconv.FormatInt(time.Now().Add(lifetime).Unix(), 10),
	}
	args = append(args, hostLabel(m.HostID)...)
	args = append(args, "--runtime", run.Runtime, "--memory", o.Memory, "--cpus", o.CPUs)
	withDocker := m.withDocker(run)
	if withDocker {
		// The runner starts as root to start the sandbox's own Docker, then
		// goes on as the image's user. The rights are those of gVisor's
		// kernel, not the host's.
		if run.DockerVolume == "" {
			run.DockerVolume = "factory-" + run.ID + "-docker"
		}
		if err := createVolume(context.Background(), run.DockerVolume, run.ID, m.HostID); err != nil {
			events.Close()
			logf.Close()
			return nil, fmt.Errorf("the volume for the sandbox's Docker: %w", err)
		}
		args = append(args, "--user", "0:0", "--cap-add", "ALL", "--security-opt", "no-new-privileges",
			"-v", run.DockerVolume+":/var/lib/docker", "-e", "FACTORY_DOCKER=1")
	} else {
		args = append(args, "--cap-drop", "ALL", "--security-opt", "no-new-privileges")
	}
	args = append(args,
		"-v", run.WorkVolume+":/work",
		"-v", run.HomeVolume+":/home/node",
		"-v", self+":/factory/factory:ro",
	)
	// A run of a repository shares the package caches of its other runs
	// on this host. Without the volume it still works, only slower.
	if run.Repo != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		cache, err := m.ensureCache(ctx, run.Repo.Name, run.Image, run.Runtime)
		cancel()
		if err != nil {
			fmt.Fprintf(logf, "factory: the package cache of %s: %v\n", run.Repo.Name, err)
		} else {
			args = append(args, "-v", cache+":"+CacheMount, "-e", "FACTORY_CACHE="+CacheMount)
		}
	}
	if run.Folder != "" {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		folder, err := m.ensureFolder(ctx, run.Folder, run.Image, run.Runtime)
		cancel()
		if err != nil {
			events.Close()
			logf.Close()
			return nil, fmt.Errorf("the project's folder: %w", err)
		}
		args = append(args, "-v", folder+":"+FolderMount)
	}
	kit, err := m.writeKit(run)
	if err != nil {
		events.Close()
		logf.Close()
		return nil, fmt.Errorf("the agent's instructions and settings: %w", err)
	}
	if kit != "" {
		args = append(args, "-v", kit+":"+KitMount+":ro")
	}
	if m.Egress != nil {
		args = append(args, m.Egress.dockerArgs(run.Env)...)
	} else if o.Credentials != "" {
		args = append(args, "--env-file", o.Credentials)
	}
	args = append(args, authorArgs(run.Repo)...)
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
		seq: m.Store.NextSeq(run.ID), open: map[string]string{}, gone: make(chan struct{}),
		fwdKey: newForwardKey(), env: maps.Clone(run.Env)}
	sb.since = time.Now().UTC()
	sb.active = sb.since
	sb.mu.Lock()
	if created {
		sb.record(event.New(event.RunCreated, map[string]string{"owner": run.Owner, "image": run.Image}))
		if run.Reach != nil {
			for _, t := range run.Reach.Allow {
				sb.record(event.New(event.ReachDecided, event.Reach{Target: t, Decision: ReachRun, By: run.Owner}))
			}
		}
	}
	started := map[string]any{"container": run.Container, "runtime": run.Runtime, "resumed": run.SessionID != ""}
	if len(run.Kit) > 0 {
		started["kit"] = kitSummary(run.Kit)
	}
	sb.record(event.New(event.SandboxStarted, started))
	start := event.Command{Type: "start", SessionID: run.SessionID, Cwd: "/work", Config: run.Config, ForwardKey: sb.fwdKey, MCP: m.mcpServers(run, logf)}
	if run.Repo != nil {
		start.Repo = &repo.Spec{URL: repo.URL(run.Repo.Name), Base: run.Repo.Base, Branch: run.Repo.Branch}
	}
	sb.send(start)
	if run.App != nil && run.App.State == "starting" {
		// The last sandbox ended before the app was up.
		run.App.State = "stopped"
	}
	// After the last sandbox ran out of memory, the app waits until it is
	// asked for, so the run does not fall over again by itself.
	held := run.Crash != nil && run.Crash.Cause == "memory"
	run.Crash = nil
	if run.StartApp {
		if held {
			sb.record(event.New(event.AppHeld, map[string]string{
				"message": "The app was not started with the sandbox, because the last one ran out of memory. It starts when someone opens the preview or starts it.",
			}))
		} else {
			sb.startAppLocked("")
		}
	}
	sb.lifeTimer = time.AfterFunc(lifetime, func() { sb.lifeEnded(lifetime) })
	sb.mu.Unlock()
	go sb.readLoop(stdout, logf)
	if m.spawn == nil {
		go sb.watchMemory(run.Container)
	}
	if withDocker {
		go sb.lockNetwork()
	}
	return sb, nil
}

// withDocker tells whether the run's sandbox gets Docker inside: it runs on
// DockerRuntime, and sandboxes reach the outside only through the gateway,
// whose network the host can lock each sandbox's port on.
func (m *Manager) withDocker(run *Run) bool {
	return run.Runtime == DockerRuntime && m.Egress != nil
}

// lockNetwork locks the sandbox's port on the bridge to its own addresses
// and then lets the runner go on; the runner waits for that before it starts
// anything. A sandbox that cannot be locked is stopped.
func (sb *sandbox) lockNetwork() {
	sb.mu.Lock()
	name := sb.run.Container
	sb.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	veth, err := sb.m.Egress.lockSandbox(ctx, name)
	if err != nil {
		sb.kill("could not shield the network of the sandbox's Docker: " + err.Error())
		return
	}
	sb.mu.Lock()
	defer sb.mu.Unlock()
	if sb.closed {
		go unlockSandbox(context.Background(), veth)
		return
	}
	sb.veth = veth
	sb.send(event.Command{Type: "network"})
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
	for _, t := range []*time.Timer{sb.idleTimer, sb.lifeTimer, sb.tidyTimer} {
		if t != nil {
			t.Stop()
		}
	}
	sb.stopClockLocked()
	reason := sb.stopReason
	var crash *Crash
	if reason == "" {
		crash = sb.crashLocked(waitErr)
		reason = crash.Message
		if crash.Cause != "memory" {
			reason += " See " + sb.m.Store.LogPath(sb.run.ID) + "."
		}
		sb.run.Crash = crash
	}
	for _, id := range sortedKeys(sb.open) {
		sb.record(event.New(event.RequestResolved, event.Resolved{ID: id, Outcome: "withdrawn"}))
	}
	clear(sb.open)
	if sb.busy() {
		turns := sb.turns
		sb.turns = nil
		for _, t := range turns {
			sb.record(event.New(event.TurnFailed, map[string]any{"turn": t.n, "message": reason}))
		}
		sb.endBusyLocked(reason)
		for _, t := range turns {
			t.done <- errors.New(reason)
		}
	}
	sb.stopping = true
	sb.run.Container = ""
	if sb.veth != "" {
		go unlockSandbox(context.Background(), sb.veth)
		sb.veth = ""
	}
	sb.run.ExpiresAt = sb.run.expiry(time.Now())
	stopped := map[string]any{"reason": reason, "state": sb.run.State}
	if sb.run.ExpiresAt != nil {
		stopped["expiresAt"] = *sb.run.ExpiresAt
	}
	// What the sandbox used tells the central server how much the run's
	// repository needs, with and without its app.
	mem := map[string]any{"limit": sb.mem.limit, "peak": sb.mem.peak, "app": sb.appRan}
	if crash != nil {
		stopped["cause"] = crash.Cause
		if crash.Limit > 0 {
			mem["limit"], mem["peak"] = crash.Limit, crash.Peak
		}
	}
	if mem["peak"].(int64) > 0 {
		stopped["memory"] = mem
	}
	sb.record(event.New(event.SandboxStopped, stopped))
	_ = sb.m.Store.Save(sb.run)
	sb.events.Close()
	sb.closed = true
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
	save := false
	switch e.Type {
	case event.SessionStarted:
		var d struct {
			SessionID string `json:"sessionId"`
			Agent     struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"agent"`
		}
		_ = json.Unmarshal(e.Data, &d)
		sb.run.SessionID = d.SessionID
		sb.ready = true
		save = true
		sb.m.updateCatalog(func(c *Catalog) { c.Agent.Name, c.Agent.Version = d.Agent.Name, d.Agent.Version })
	case event.SessionInfo:
		var d struct {
			Title string `json:"title"`
		}
		_ = json.Unmarshal(e.Data, &d)
		sb.run.Title = d.Title
	case event.ConfigUpdated:
		var d event.Config
		_ = json.Unmarshal(e.Data, &d)
		// The agent may change an option itself, as when a plan is accepted
		// and the mode leaves "plan". The run keeps what the agent has now.
		for _, o := range d.Options {
			if _, chosen := sb.run.Config[o.ID]; chosen {
				sb.run.Config[o.ID] = o.Value
				save = true
			}
		}
		sb.m.updateCatalog(func(c *Catalog) { c.Options = d.Options })
	case event.Commands:
		var d struct {
			Commands []event.AgentCommand `json:"commands"`
		}
		_ = json.Unmarshal(e.Data, &d)
		sb.m.updateCatalog(func(c *Catalog) { c.Commands = d.Commands })
		sb.ctx.noteCommands(d.Commands)
	case event.Usage:
		sb.ctx.noteUsage(e.Data)
	case event.MessageDelta:
		sb.noteHandOver(e)
	case event.Limits:
		sb.ctx.noteLimits(e.Data)
	case event.PermissionAsked, event.QuestionAsked:
		var d struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(e.Data, &d)
		sb.open[d.ID] = e.Type
		sb.run.State = StateWaiting
		sb.pauseClockLocked()
		save = true
	case event.PreviewPorts:
		if sb.noteServicesLocked(e.Data) {
			save = true
		}
		e.Data = sb.withURLs(e.Data)
	case event.AppWanted:
		if !sb.stopping {
			sb.startAppLocked("agent")
			save = true
		}
	case event.AppStarted, event.AppFailed, event.AppMissing, event.AppExited, event.AppStopped:
		save = sb.noteAppLocked(e)
		if e.Type == event.AppMissing {
			e.Data = missingData(e.Data, sb.run)
		}
	case event.GitCloned:
		var d repo.Cloned
		_ = json.Unmarshal(e.Data, &d)
		if r := sb.run.Repo; r != nil {
			if r.Base == "" {
				r.Base = d.Base
			}
			r.Commit = d.Commit
			save = true
		}
	case event.GitFailed:
		var d struct {
			Op      string `json:"op"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(e.Data, &d)
		if d.Op == "clone" && sb.stopReason == "" && sb.run.Repo != nil {
			// The runner ends after this; its turns fail for this reason.
			sb.stopReason = fmt.Sprintf("cannot clone %s: %s", sb.run.Repo.Name, d.Message)
		}
	case event.AsideAnswered, event.AsideFailed:
		sb.record(e)
		sb.asideDoneLocked()
		return
	case event.AdvisorNotes, event.AdvisorFailed:
		sb.record(e)
		followUp := sb.adviseDoneLocked(e)
		if !sb.busy() && !sb.adv.busy {
			// The review held back a handover the turn before asked for.
			if !followUp {
				var n struct {
					Turn int `json:"turn"`
				}
				_ = json.Unmarshal(e.Data, &n)
				sb.maybeHandOverLocked(n.Turn, "")
			}
			sb.armIdleLocked(false)
		}
		return
	case event.RequestResolved:
		var d event.Resolved
		_ = json.Unmarshal(e.Data, &d)
		delete(sb.open, d.ID)
		if len(sb.open) == 0 && sb.busy() {
			sb.run.State = StateRunning
			sb.resumeClockLocked()
			save = true
		}
	}
	sb.record(e)
	if e.Type == event.TurnCompleted || e.Type == event.TurnFailed {
		var d struct {
			Turn       int    `json:"turn"`
			Message    string `json:"message"`
			StopReason string `json:"stopReason"`
		}
		_ = json.Unmarshal(e.Data, &d)
		failure := ""
		if e.Type == event.TurnFailed {
			if failure = d.Message; failure == "" {
				failure = "turn failed"
			}
		}
		sb.compactedLocked(d.Turn, failure)
		handTurn := sb.hand.turn
		sb.handedOverLocked(d.Turn, d.StopReason, failure)
		if t := sb.takeTurnLocked(d.Turn); t != nil {
			// The record is saved before the caller learns the outcome.
			var err error
			if failure != "" {
				err = errors.New(failure)
			}
			if !sb.busy() {
				sb.endBusyLocked(failure)
				t.done <- err
				if sb.applyPendingLocked() {
					return
				}
				if failure == "" && d.Turn != handTurn {
					sb.maybeAdviseLocked(d.Turn, d.StopReason)
					sb.maybeHandOverLocked(d.Turn, d.StopReason)
				}
				if !sb.adv.busy {
					sb.armIdleLocked(false)
				}
				sb.armTidyLocked()
				return
			}
			if save {
				_ = sb.m.Store.Save(sb.run)
			}
			t.done <- err
			return
		}
	}
	if save {
		_ = sb.m.Store.Save(sb.run)
	}
}

// takeTurnLocked removes turn n from the turns in progress, or the oldest
// one when n is unknown.
func (sb *sandbox) takeTurnLocked(n int) *turn {
	for i, t := range sb.turns {
		if t.n == n {
			sb.turns = append(sb.turns[:i], sb.turns[i+1:]...)
			return t
		}
	}
	if n == 0 && len(sb.turns) > 0 {
		t := sb.turns[0]
		sb.turns = sb.turns[1:]
		return t
	}
	return nil
}

// endBusyLocked records that the agent has nothing left to do. The sandbox
// may stay alive.
func (sb *sandbox) endBusyLocked(failure string) {
	sb.stopClockLocked()
	sb.run.State = StateIdle
	if failure != "" {
		sb.run.State = StateFailed
	}
	sb.run.ExpiresAt = sb.run.expiry(time.Now())
	_ = sb.m.Store.Save(sb.run)
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// stop asks the runner to exit and removes the container if it does not.
func (sb *sandbox) stop(reason string) {
	sb.mu.Lock()
	defer sb.mu.Unlock()
	sb.stopLocked(reason)
}

func (sb *sandbox) stopLocked(reason string) {
	if sb.stopping || sb.busy() {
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
	busy := sb.busy()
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

// updateCatalog changes the host's record of its agent.
func (m *Manager) updateCatalog(change func(*Catalog)) { _ = m.Store.UpdateCatalog(change) }

// Inspect runs "factory inspect" with args on the run's work state and
// returns its JSON output.
func (m *Manager) Inspect(ctx context.Context, runID string, args ...string) ([]byte, error) {
	dargs, err := m.inspectCommand(runID)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	out, err := docker(ctx, append(dargs, args...)...)
	if err != nil {
		return nil, err
	}
	return []byte(out), nil
}

// ReadRaw returns one file of the run's work state as it is. A refusal
// wraps one of inspect's errors (inspect.ErrNoFile and the like).
func (m *Manager) ReadRaw(ctx context.Context, runID, rel string) ([]byte, error) {
	dargs, err := m.inspectCommand(runID)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", append(dargs, "raw", rel)...)
	out := &cappedBuffer{max: inspect.MaxRawBytes}
	var errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			if kind := inspect.ExitError(ee.ExitCode()); kind != nil {
				return nil, &rawError{kind: kind, msg: strings.TrimPrefix(msg, "factory: ")}
			}
		}
		if out.over {
			return nil, &rawError{kind: inspect.ErrTooLarge, msg: "the sandbox sent more than a raw read hands out"}
		}
		return nil, fmt.Errorf("docker %s: %w: %s", dargs[0], err, msg)
	}
	return out.b, nil
}

// inspectCommand is the Docker command line up to "factory inspect" for
// the run: in its live sandbox when there is one, and otherwise in a
// short-lived helper container that mounts the volumes read-only, without
// network.
func (m *Manager) inspectCommand(runID string) ([]string, error) {
	run, err := m.Store.Load(runID)
	if err != nil {
		return nil, err
	}
	if run.State == StateExpired {
		return nil, fmt.Errorf("run %s has expired, its work state is gone", runID)
	}
	name := ""
	if sb := m.liveSandbox(runID); sb != nil {
		sb.mu.Lock()
		if !sb.stopping {
			name = sb.run.Container
		}
		sb.mu.Unlock()
	}
	if name != "" {
		return []string{"exec", name, "/factory/factory", "inspect"}, nil
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	dargs := []string{
		"run", "--rm", "--network", "none",
		"--label", LabelManaged + "=true",
		"--label", LabelRun + "=" + run.ID,
		"--label", LabelDeadline + "=" + strconv.FormatInt(time.Now().Add(2*time.Minute).Unix(), 10),
	}
	dargs = append(dargs, hostLabel(m.HostID)...)
	return append(dargs,
		"--runtime", run.Runtime, "--memory", "512m",
		"--cap-drop", "ALL", "--security-opt", "no-new-privileges",
		"-v", run.WorkVolume+":/work:ro",
		"-v", run.HomeVolume+":/home/node:ro",
		"-v", self+":/factory/factory:ro",
		run.Image, "/factory/factory", "inspect",
	), nil
}

// rawError is a refusal of "factory inspect raw" with the sandbox's message.
type rawError struct {
	kind error
	msg  string
}

func (e *rawError) Error() string { return e.msg }
func (e *rawError) Unwrap() error { return e.kind }

// cappedBuffer takes up to max bytes and fails the write that would pass
// it, so a sandbox cannot make the host hold more.
type cappedBuffer struct {
	b    []byte
	max  int
	over bool
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	if len(c.b)+len(p) > c.max {
		c.over = true
		return 0, errors.New("output too large")
	}
	c.b = append(c.b, p...)
	return len(p), nil
}

// Busy is how many sandboxes are in a turn or advising; restarting the
// host now would end their work.
func (m *Manager) Busy() int {
	m.mu.Lock()
	live := make([]*sandbox, 0, len(m.live))
	for _, sb := range m.live {
		live = append(live, sb)
	}
	m.mu.Unlock()
	n := 0
	for _, sb := range live {
		sb.mu.Lock()
		if sb.busy() || sb.adv.busy {
			n++
		}
		sb.mu.Unlock()
	}
	return n
}

// LiveCount is how many sandboxes are awake.
func (m *Manager) LiveCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.live)
}
