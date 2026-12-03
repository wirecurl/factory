package fleet

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"factory/internal/host"
)

// A visitor to a preview may start the run's app: wake its sleeping
// sandbox, or in an awake one start the app when nothing listens on the
// port, unless the run says no. Opening the address only offers that; the
// visitor asks for it with a button, so that link previews, crawlers and
// tabs left open never start anything. Anyone who has the address may ask,
// so it happens at most once a minute per run, and not at all after the
// run's last sandbox crashed: a person in Factory decides then. Meanwhile
// visitors see a page that reloads by itself.

// visitRetry is how long after a wake for a visit no other one starts.
const visitRetry = time.Minute

// visitTimeout bounds one wake, including starting the sandbox.
const visitTimeout = 2 * time.Minute

type visitAttempt struct {
	at   time.Time
	done bool
	err  error
}

// visitGate tracks the wakes started for visits, by run.
type visitGate struct {
	mu   sync.Mutex
	now  func() time.Time
	runs map[string]visitAttempt
}

func (g *visitGate) clock() time.Time {
	if g.now != nil {
		return g.now()
	}
	return time.Now()
}

// begin reports whether a wake for runID should start now; when not, it
// returns the last attempt.
func (g *visitGate) begin(runID string) (bool, visitAttempt) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.clock()
	last, ok := g.runs[runID]
	if ok && (!last.done || now.Sub(last.at) < visitRetry) {
		return false, last
	}
	if g.runs == nil {
		g.runs = map[string]visitAttempt{}
	}
	// Forget attempts nobody will ask about again.
	for id, a := range g.runs {
		if a.done && now.Sub(a.at) > 10*visitRetry {
			delete(g.runs, id)
		}
	}
	g.runs[runID] = visitAttempt{at: now}
	return true, visitAttempt{}
}

// peek returns the run's last attempt while it still counts: running, or
// ended within visitRetry.
func (g *visitGate) peek(runID string) (visitAttempt, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	last, ok := g.runs[runID]
	if !ok || (last.done && g.clock().Sub(last.at) >= visitRetry) {
		return visitAttempt{}, false
	}
	return last, true
}

func (g *visitGate) finish(runID string, err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	a := g.runs[runID]
	a.done, a.err = true, err
	g.runs[runID] = a
}

// wakeForVisit starts a wake of the run with its app in the background.
func (f *Fleet) wakeForVisit(runID, what string) {
	go func() {
		ctx, cancel := context.WithTimeout(f.Ctx, visitTimeout)
		defer cancel()
		_, err := f.wake(ctx, runID, true, forVisitor)
		if err != nil {
			log.Printf("preview: %s of run %s for a visit: %v", what, runID, err)
		}
		f.visits.finish(runID, err)
	}()
}

// errTooSoon answers a visitor who asks for a start within a minute of the
// last one.
var errTooSoon = fmt.Errorf("%w: it was started less than a minute ago", host.ErrWakeFailed)

// visitWake answers a visit to the preview of a sleeping run and says what
// the visitor should see; with start, the visitor asked to start the app,
// and the run is woken when allowed.
func (f *Fleet) visitWake(runID string, start bool) error {
	run, err := f.Store.Load(runID)
	if err != nil || !host.StartsOnVisit(run) {
		return host.ErrAsleep
	}
	if last, ok := f.visits.peek(runID); ok {
		switch {
		case !last.done:
			return host.ErrWaking
		case last.err != nil:
			return fmt.Errorf("%w: %v", host.ErrWakeFailed, last.err)
		}
	}
	if c := run.Crash; c != nil {
		return fmt.Errorf("%w: %s", host.ErrCrashed, c.Message)
	}
	if !start {
		return fmt.Errorf("%w (%w)", host.ErrAsleep, host.ErrCanStart)
	}
	if ok, _ := f.visits.begin(runID); !ok {
		return errTooSoon
	}
	f.wakeForVisit(runID, "waking")
	return host.ErrWaking
}

// visitStart answers a visit to a port of an awake run that nothing
// listens on and says what the visitor should see: err when the run's app
// does not start on visits. With start, the visitor asked to start the
// app, which happens when allowed.
func (f *Fleet) visitStart(runID string, err error, start bool) error {
	run, lerr := f.Store.Load(runID)
	if lerr != nil || !host.StartsOnVisit(run) {
		return err
	}
	if app := run.App; app != nil && app.State == "starting" {
		return host.ErrAppStarting
	}
	if last, ok := f.visits.peek(runID); ok {
		switch {
		case !last.done:
			return host.ErrAppStarting
		case last.err != nil:
			return fmt.Errorf("%w: %v", host.ErrWakeFailed, last.err)
		}
	}
	if !start {
		if app := run.App; app != nil {
			switch app.State {
			case "failed", "exited", "missing":
				return fmt.Errorf("%w: %s (%w)", host.ErrAppFailed, appTrouble(app), host.ErrCanStart)
			}
		}
		return fmt.Errorf("%w (%w)", err, host.ErrCanStart)
	}
	if ok, _ := f.visits.begin(runID); !ok {
		return errTooSoon
	}
	f.wakeForVisit(runID, "starting the app")
	return host.ErrAppStarting
}

// appTrouble says in a sentence or two what went wrong with the app.
func appTrouble(a *host.AppState) string {
	var what string
	switch {
	case a.State == "missing":
		return "the repository has no factory.yml, and the run knows no command that starts a server. Whoever works on the run can start the app in Factory"
	case a.Stage == "file":
		what = "factory.yml could not be read"
	case a.Stage == "setup":
		what = fmt.Sprintf("the setup (%s) ended with code %d", a.Setup, a.Code)
	case a.State == "exited":
		what = fmt.Sprintf("%s ended with code %d", a.Command, a.Code)
	default:
		what = fmt.Sprintf("%s could not start", a.Command)
	}
	if out := lastLines(a.Output, 3); out != "" {
		what += ": " + out
	}
	return what
}

// lastLines is the end of out, at most n non-empty lines joined in one.
func lastLines(out string, n int) string {
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " · ")
}
