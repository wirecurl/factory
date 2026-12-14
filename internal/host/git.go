package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"factory/internal/event"
	"factory/internal/repo"
)

// authorArgs makes the run's commits be by its author. The variables
// outrank Git's settings, so the agent cannot commit as someone else by
// changing them.
func authorArgs(r *Repo) []string {
	if r == nil || r.Author == nil || r.Author.Name == "" || r.Author.Email == "" {
		return nil
	}
	a := r.Author
	return []string{
		"-e", "GIT_AUTHOR_NAME=" + a.Name, "-e", "GIT_AUTHOR_EMAIL=" + a.Email,
		"-e", "GIT_COMMITTER_NAME=" + a.Name, "-e", "GIT_COMMITTER_EMAIL=" + a.Email,
	}
}

// ErrBusy means the agent is working on a turn.
var ErrBusy = errors.New("the agent is working on a turn; wait until it is done, or stop it")

// Git commits all changes (op "commit", with message) or pushes the
// run's branch (op "push") in its live sandbox, for a person, and records
// what happened in the run's log.
func (m *Manager) Git(ctx context.Context, runID, op, message, by string) (repo.Result, error) {
	sb := m.liveSandbox(runID)
	if sb == nil {
		return repo.Result{}, ErrAsleep
	}
	sb.mu.Lock()
	name, busy, stopping, r, other := sb.run.Container, sb.busy(), sb.stopping, sb.run.Repo.clone(), sb.gitOp
	ok := !stopping && name != "" && r != nil && !busy && other == ""
	if ok {
		// No turn starts and no sleep comes in the middle of it.
		sb.gitOp = op
		if sb.idleTimer != nil {
			sb.idleTimer.Stop()
		}
	}
	sb.mu.Unlock()
	switch {
	case stopping || name == "":
		return repo.Result{}, ErrAsleep
	case r == nil:
		return repo.Result{}, errors.New("the run has no repository")
	case busy:
		return repo.Result{}, ErrBusy
	case other != "":
		return repo.Result{}, fmt.Errorf("a %s is running already", other)
	}
	defer func() {
		sb.mu.Lock()
		sb.gitOp = ""
		sb.mu.Unlock()
	}()
	args := []string{"exec", name, "/factory/factory", "git"}
	typ := event.GitPushed
	switch op {
	case "commit":
		if strings.TrimSpace(message) == "" {
			return repo.Result{}, errors.New("a commit needs a message")
		}
		args, typ = append(args, "commit", message), event.GitCommitted
	case "push":
		args = append(args, "push", r.Branch)
	default:
		return repo.Result{}, fmt.Errorf("unknown git operation %q", op)
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	// A sandbox woken for this may not be up yet.
	for i := 0; i < 60; i++ {
		if st, err := docker(ctx, "inspect", "-f", "{{.State.Running}}", name); err == nil && st == "true" {
			break
		}
		select {
		case <-ctx.Done():
			return repo.Result{}, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	out, err := docker(ctx, args...)
	var res repo.Result
	if err == nil {
		err = json.Unmarshal([]byte(out), &res)
	}
	sb.mu.Lock()
	defer sb.mu.Unlock()
	if !sb.busy() && !sb.stopping {
		sb.armIdleLocked(true)
	}
	if err != nil {
		// What the command said, without Docker's wrapping.
		msg := strings.TrimSpace(err.Error())
		if i := strings.Index(msg, ": factory: "); i >= 0 {
			msg = msg[i+len(": factory: "):]
		}
		sb.recordLocked(event.New(event.GitFailed, map[string]string{"op": op, "message": msg, "by": by}))
		return repo.Result{}, errors.New(msg)
	}
	if !res.Nothing {
		d := map[string]any{"by": by, "head": res.Head, "branch": r.Branch}
		if op == "commit" {
			d["message"] = message
		}
		sb.recordLocked(event.New(typ, d))
	}
	return res, nil
}

// recordLocked records an event in the sandbox's log, or, once the sandbox
// has ended, appends it to the run's log directly.
func (sb *sandbox) recordLocked(e event.Event) {
	if sb.closed {
		_ = sb.m.Store.appendEvent(sb.run.ID, e)
		return
	}
	sb.record(e)
}

// NotePush records in the run's log that its branch was pushed from inside
// the sandbox, as the server saw it pass.
func (m *Manager) NotePush(runID string, refs []string) error {
	branch := ""
	if len(refs) > 0 {
		branch = refs[0]
	}
	return m.Note(runID, event.New(event.GitPushed, map[string]any{"by": "agent", "branch": branch, "refs": refs}))
}

// Note adds an event to the run's log: through its sandbox while one is
// awake, else to the log directly.
func (m *Manager) Note(runID string, e event.Event) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if sb := m.live[runID]; sb != nil {
		sb.mu.Lock()
		defer sb.mu.Unlock()
		sb.recordLocked(e)
		return nil
	}
	if _, err := m.Store.Load(runID); err != nil {
		return err
	}
	return m.Store.appendEvent(runID, e)
}

// SetPullRequest records the pull request of the run's branch: a new one
// goes into the run's log as well, a known one only updates its state.
func (m *Manager) SetPullRequest(runID string, pr PullRequest) (Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	data := map[string]any{"number": pr.Number, "url": pr.URL, "title": pr.Title, "draft": pr.Draft, "by": pr.By}
	set := func(r *Run) (bool, error) {
		if r.Repo == nil {
			return false, errors.New("the run has no repository")
		}
		old := r.Repo.PullRequest
		fresh := old == nil || old.Number != pr.Number
		p := pr
		if !fresh {
			p.Opened, p.By = old.Opened, old.By
		}
		r.Repo.PullRequest = &p
		return fresh, nil
	}
	if sb := m.live[runID]; sb != nil {
		sb.mu.Lock()
		defer sb.mu.Unlock()
		fresh, err := set(sb.run)
		if err != nil {
			return Run{}, err
		}
		if fresh {
			sb.recordLocked(event.New(event.PullRequestOpened, data))
		}
		return sb.run.copy(), m.Store.Save(sb.run)
	}
	run, err := m.Store.Load(runID)
	if err != nil {
		return Run{}, err
	}
	fresh, err := set(run)
	if err != nil {
		return Run{}, err
	}
	if err := m.Store.Save(run); err != nil {
		return Run{}, err
	}
	if !fresh {
		return run.copy(), nil
	}
	// No sandbox writes the log now, and none starts while m.mu is held.
	return run.copy(), m.Store.appendEvent(runID, event.New(event.PullRequestOpened, data))
}

// appendEvent adds an event to the log of a run that has no sandbox.
func (s Store) appendEvent(id string, e event.Event) error {
	l := logLock(s.EventsPath(id))
	l.Lock()
	defer l.Unlock()
	e.Seq, e.Run = s.NextSeq(id), id
	b, _ := json.Marshal(e)
	f, err := os.OpenFile(s.EventsPath(id), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	s.changed(id)
	return err
}

// SavedDir is where a run's work is kept when its work state goes.
func (s Store) SavedDir(id string) string { return filepath.Join(s.runDir(id), "saved") }

// saveWork keeps what of a run's work is not on GitHub, its unpushed
// commits and uncommitted changes, in the run's directory before its
// volumes are removed, and notes it in the run's log. A helper container
// reads the volumes without network.
func saveWork(ctx context.Context, s Store, r *Run, hostID string) error {
	if r.Repo == nil {
		return nil
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	dir := s.SavedDir(r.ID)
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// The sandbox's user writes there.
	if err := os.Chmod(dir, 0o777); err != nil {
		return err
	}
	args := []string{
		"run", "--rm", "--network", "none",
		"--label", LabelManaged + "=true",
		"--label", LabelRun + "=" + r.ID,
		"--label", LabelDeadline + "=" + strconv.FormatInt(time.Now().Add(10*time.Minute).Unix(), 10),
	}
	args = append(args, hostLabel(hostID)...)
	args = append(args,
		"--runtime", r.Runtime, "--memory", "1g",
		"--cap-drop", "ALL", "--security-opt", "no-new-privileges",
		"-v", r.WorkVolume+":/work:ro",
		"-v", r.HomeVolume+":/home/node:ro",
		"-v", self+":/factory/factory:ro",
		"-v", dir+":/out",
		r.Image, "/factory/factory", "git", "save", "/out", r.Repo.Base,
	)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	out, err := docker(ctx, args...)
	if err != nil {
		return err
	}
	var sv repo.Saved
	if err := json.Unmarshal([]byte(out), &sv); err != nil {
		return fmt.Errorf("saving the work: %w", err)
	}
	_ = os.Chmod(dir, 0o700)
	if sv.Commits == 0 && sv.Files == 0 {
		return os.RemoveAll(dir)
	}
	return s.appendEvent(r.ID, event.New(event.WorkSaved, sv))
}
