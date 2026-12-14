package fleet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"factory/internal/event"
	"factory/internal/host"
	"factory/internal/hostapi"
)

// The queue holds the new runs and the messages to sleeping runs that
// found no room for their sandbox. It is one queue for all hosts, on the
// server: a new run goes to whichever host has room first, a message to
// an existing run waits for room on the run's host, where its work state
// is. Messages to runs come first, then new runs, each in the order they
// came; a request that does not fit on a host keeps later ones of the same
// host from overtaking it. The queue is tried again whenever a sandbox
// sleeps, a turn ends or the app stops, and every few seconds, so that
// sandboxes nobody uses any more sleep and make room. It is kept on disk
// and survives a restart of the server.

// queueEvery is how often the queue is tried without a reason.
const queueEvery = 10 * time.Second

// dispatchTimeout bounds starting a turn that waited.
const dispatchTimeout = 3 * time.Minute

// waiting is a turn that waits for room.
type waiting struct {
	Run  string `json:"run"`
	New  bool   `json:"new,omitempty"` // a new run; no host has it yet
	Host string `json:"host,omitempty"`
	// Prio, Repo and App are what admission needs.
	Prio   priority            `json:"prio"`
	Repo   string              `json:"repo,omitempty"`
	App    bool                `json:"app,omitempty"`
	Req    hostapi.TurnRequest `json:"req"`
	Since  time.Time           `json:"since"`
	Reason string              `json:"reason,omitempty"`
	Need   int64               `json:"need,omitempty"`

	done chan turnResult // to the request that queued it, when it still waits
}

type turnResult struct {
	run host.Run
	err error
}

// failedStart is a queued turn that failed when it was its turn.
type failedStart struct {
	Error string    `json:"error"`
	Time  time.Time `json:"time"`
}

// waitQueue is the queue with what failed from it.
type waitQueue struct {
	mu      sync.Mutex
	path    string
	loaded  bool
	Entries []*waiting             `json:"entries"`
	Failed  map[string]failedStart `json:"failed,omitempty"`
	kick    chan struct{}
	drainMu sync.Mutex
}

func (q *waitQueue) loadLocked() {
	if q.loaded {
		return
	}
	q.loaded = true
	if q.path != "" {
		if raw, err := os.ReadFile(q.path); err == nil {
			_ = json.Unmarshal(raw, q)
		}
	}
	if q.Failed == nil {
		q.Failed = map[string]failedStart{}
	}
}

func (q *waitQueue) saveLocked() {
	if q.path != "" {
		_ = writeJSON(q.path, q)
	}
}

// sortLocked puts the entries in the order they go.
func (q *waitQueue) sortLocked() {
	sort.SliceStable(q.Entries, func(i, j int) bool {
		a, b := q.Entries[i], q.Entries[j]
		if a.Prio != b.Prio {
			return a.Prio < b.Prio
		}
		return a.Since.Before(b.Since)
	})
}

func (q *waitQueue) find(runID string) *waiting {
	for _, w := range q.Entries {
		if w.Run == runID {
			return w
		}
	}
	return nil
}

// waitingFor returns the run's entry, nil when it waits for nothing.
func (f *Fleet) waitingFor(runID string) *waiting {
	q := f.waits()
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.find(runID)
}

func (f *Fleet) waits() *waitQueue {
	q := &f.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.path == "" && f.Dir != "" {
		q.path = filepath.Join(f.Dir, "queue.json")
	}
	if q.kick == nil {
		q.kick = make(chan struct{}, 1)
	}
	q.loadLocked()
	return q
}

// kickQueue has the queue tried soon.
func (f *Fleet) kickQueue() {
	q := f.waits()
	select {
	case q.kick <- struct{}{}:
	default:
	}
}

// aheadOf counts what waits before a request of prio for a sandbox on the
// host: entries of that host or of any host that are as urgent or more.
func (f *Fleet) aheadOf(hostID string, prio priority) int {
	q := f.waits()
	q.mu.Lock()
	defer q.mu.Unlock()
	n := 0
	for _, w := range q.Entries {
		if w.Prio <= prio && (w.Host == hostID || w.Host == "") {
			n++
		}
	}
	return n
}

// enqueue puts a turn in the queue and tries the queue at once. When the
// turn could start, it returns the run as the host does; otherwise the
// run with its place in the queue.
func (f *Fleet) enqueue(w *waiting) (host.Run, error) {
	q := f.waits()
	w.Since = time.Now().UTC()
	w.Need = f.book().estimate(w.Repo, w.App)
	w.done = make(chan turnResult, 1)
	q.mu.Lock()
	delete(q.Failed, w.Run)
	q.Entries = append(q.Entries, w)
	q.sortLocked()
	q.saveLocked()
	q.mu.Unlock()
	if w.New {
		f.putQueued(w)
	}
	f.drain()
	select {
	case res := <-w.done:
		if res.err != nil {
			q.mu.Lock()
			delete(q.Failed, w.Run)
			q.saveLocked()
			q.mu.Unlock()
			if w.New {
				f.dropQueued(w.Run, "")
			}
		}
		return res.run, res.err
	default:
	}
	run, err := f.Store.Load(w.Run)
	if err != nil {
		return host.Run{}, err
	}
	f.Decorate(run)
	return *run, nil
}

// putQueued keeps the record of a new run that waits, so that it shows
// like any other.
func (f *Fleet) putQueued(w *waiting) {
	now := time.Now().UTC()
	run := &host.Run{ID: w.Run, Owner: w.Req.Owner, Image: w.Req.Image, Profile: w.Req.Profile, Roles: w.Req.Roles,
		Config: w.Req.Config, Source: w.Req.Source, Repo: w.Req.Repo, StartApp: w.Req.StartApp, AppQuiet: w.Req.AppQuiet,
		Credential: w.Req.Credential, State: host.StateQueued, Created: now, Updated: now}
	_ = f.Store.Put(run)
}

// dropQueued ends the record of a new run that never started: removed
// when why is empty, else kept as failed with why.
func (f *Fleet) dropQueued(runID, why string) {
	run, err := f.Store.Load(runID)
	if err != nil || run.State != host.StateQueued {
		return
	}
	if why == "" {
		_ = os.RemoveAll(filepath.Dir(f.Store.EventsPath(runID)))
		return
	}
	run.State, run.Updated = host.StateFailed, time.Now().UTC()
	_ = f.Store.Put(run)
}

// ErrQueuedSession refuses a message for a new session while another one
// waits for the run: that one belongs to the session it was written for. A
// new run has no session yet, so its first message may be joined.
var ErrQueuedSession = errors.New("a message waits for room on the run's machine; send the one for a new session once it has started")

// sendQueued adds a message to a run whose turn waits already: it joins
// the waiting one.
func (f *Fleet) sendQueued(runID string, req hostapi.TurnRequest) (host.Run, bool, error) {
	q := f.waits()
	q.mu.Lock()
	w := q.find(runID)
	if w != nil && req.NewSession && !w.Req.NewSession && !w.New {
		q.mu.Unlock()
		return host.Run{}, false, ErrQueuedSession
	}
	if w != nil {
		switch {
		case w.Req.Prompt == "":
			w.Req.Prompt = req.Prompt
		case req.Prompt != "":
			w.Req.Prompt += "\n\n" + req.Prompt
		}
		w.Req.Images = append(w.Req.Images, req.Images...)
		q.saveLocked()
	}
	q.mu.Unlock()
	if w == nil {
		return host.Run{}, false, nil
	}
	run, err := f.Store.Load(runID)
	if err != nil {
		return host.Run{}, false, nil
	}
	f.Decorate(run)
	return *run, true, nil
}

// unqueue takes the run's waiting turn out of the queue and tells whether
// there was one. A new run that never started is removed with it.
func (f *Fleet) unqueue(runID string) bool {
	q := f.waits()
	q.mu.Lock()
	w := q.find(runID)
	if w != nil {
		q.Entries = removeWaiting(q.Entries, w)
		q.saveLocked()
	}
	_, failed := q.Failed[runID]
	delete(q.Failed, runID)
	q.mu.Unlock()
	if w != nil && w.New {
		f.dropQueued(runID, "")
	}
	return w != nil || failed
}

func removeWaiting(list []*waiting, w *waiting) []*waiting {
	out := list[:0]
	for _, x := range list {
		if x != w {
			out = append(out, x)
		}
	}
	return out
}

// Decorate fills in the run's place in the queue, or why its waiting
// turn failed.
func (f *Fleet) Decorate(run *host.Run) {
	run.Queue = f.Queued(run.ID)
}

// Queued returns the run's place in the queue; nil when it waits for
// nothing.
func (f *Fleet) Queued(runID string) *host.Queued {
	q := f.waits()
	q.mu.Lock()
	defer q.mu.Unlock()
	for i, w := range q.Entries {
		if w.Run == runID {
			return &host.Queued{Position: i + 1, Of: len(q.Entries), Since: w.Since, Reason: w.Reason, Need: w.Need}
		}
	}
	if fs, ok := q.Failed[runID]; ok {
		return &host.Queued{Since: fs.Time, Error: fs.Error}
	}
	return nil
}

// QueueLength is how many turns wait for room.
func (f *Fleet) QueueLength() int {
	q := f.waits()
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.Entries)
}

// runQueue tries the queue whenever there may be room, until the server
// stops.
func (f *Fleet) runQueue() {
	q := f.waits()
	t := time.NewTicker(queueEvery)
	defer t.Stop()
	for {
		select {
		case <-f.Ctx.Done():
			return
		case <-q.kick:
		case <-t.C:
		}
		if f.QueueLength() > 0 {
			f.drain()
		}
	}
}

// queueKicks are the events after which there may be room.
var queueKicks = map[string]bool{
	event.SandboxStopped: true, event.TurnCompleted: true, event.TurnFailed: true, event.AppStopped: true,
}

// drain starts what fits, in order. A request that does not fit on a
// host holds back the later ones on that host; one for any host holds
// back all later ones.
func (f *Fleet) drain() {
	q := f.waits()
	q.drainMu.Lock()
	defer q.drainMu.Unlock()
	q.mu.Lock()
	entries := append([]*waiting(nil), q.Entries...)
	q.mu.Unlock()
	blocked, all := map[string]bool{}, false
	for _, w := range entries {
		a := ask{run: w.Run, host: w.Host, repo: w.Repo, app: w.App, prio: w.Prio,
			ahead: func(h string) int {
				if all || blocked[h] {
					return 1
				}
				return 0
			}}
		ctx, cancel := context.WithTimeout(f.Ctx, dispatchTimeout)
		hostID, release, err := f.admit(ctx, a)
		var full *FullError
		var off *OfflineError
		switch {
		case errors.As(err, &full):
			f.noteWait(w, full.Reason)
			if w.Host == "" {
				all = true
			} else {
				blocked[w.Host] = true
			}
		case errors.As(err, &off), errors.Is(err, ErrNoHost):
			f.noteWait(w, upper(err.Error())+".")
			if w.Host != "" {
				blocked[w.Host] = true
			} else {
				all = true
			}
		case err != nil:
			f.finish(w, host.Run{}, err)
		default:
			run, err := f.dispatch(ctx, w, hostID)
			release()
			f.finish(w, run, err)
		}
		cancel()
		if f.Ctx.Err() != nil {
			return
		}
	}
}

func upper(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func (f *Fleet) noteWait(w *waiting, reason string) {
	q := f.waits()
	q.mu.Lock()
	defer q.mu.Unlock()
	if w.Reason != reason {
		w.Reason = reason
		q.saveLocked()
	}
}

// finish takes a turn out of the queue once it started or failed, and
// tells the request that queued it.
func (f *Fleet) finish(w *waiting, run host.Run, err error) {
	q := f.waits()
	q.mu.Lock()
	if q.find(w.Run) != w {
		// Cancelled meanwhile.
		q.mu.Unlock()
		return
	}
	q.Entries = removeWaiting(q.Entries, w)
	if err != nil {
		q.Failed[w.Run] = failedStart{Error: err.Error(), Time: time.Now().UTC()}
	}
	q.saveLocked()
	q.mu.Unlock()
	if err != nil {
		logf("queue: run %s could not start: %v", w.Run, err)
		if w.New {
			f.dropQueued(w.Run, err.Error())
		}
	}
	if w.done != nil {
		select {
		case w.done <- turnResult{run, err}:
		default:
		}
	}
}

// dispatch starts a turn that has room on hostID.
func (f *Fleet) dispatch(ctx context.Context, w *waiting, hostID string) (host.Run, error) {
	start := func(id string, req hostapi.TurnRequest) (host.Run, error) {
		// They may have changed while the turn waited.
		req.MCP = f.mcp(id)
		if f.turn != nil {
			return f.turn(ctx, hostID, id, req)
		}
		return f.Client(hostID).Turn(ctx, id, req)
	}
	if !w.New {
		if f.turn == nil {
			if _, _, err := f.hostOf(w.Run); err != nil {
				return host.Run{}, err
			}
		}
		return start(w.Run, w.Req)
	}
	req := w.Req
	req.NewID = w.Run
	run, err := start(w.Run, req)
	if err != nil {
		return host.Run{}, err
	}
	run.Host = hostID
	// The host's own report may have arrived first and is newer.
	if cur, err := f.Store.Load(w.Run); err != nil || cur.State == host.StateQueued {
		_ = f.Store.Put(&run)
	}
	return run, nil
}

// errQueuedRun answers an action on a new run that has not started yet.
var errQueuedRun = fmt.Errorf("the run has not started yet: it waits for room on a host")
