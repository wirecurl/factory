package fleet

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"factory/internal/host"
)

// Opening a preview of a sleeping sandbox can wake it and start its
// services, when the run or the host settings allow it. Anyone who has the
// address may cause that, so a run is woken at most once a minute; while it
// wakes, visitors see a page that reloads by itself.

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

// begin reports whether a wake for runID should start now; when not, it
// returns the last attempt.
func (g *visitGate) begin(runID string) (bool, visitAttempt) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now
	if g.now != nil {
		now = g.now
	}
	last, ok := g.runs[runID]
	if ok && (!last.done || now().Sub(last.at) < visitRetry) {
		return false, last
	}
	if g.runs == nil {
		g.runs = map[string]visitAttempt{}
	}
	// Forget attempts nobody will ask about again.
	for id, a := range g.runs {
		if a.done && now().Sub(a.at) > 10*visitRetry {
			delete(g.runs, id)
		}
	}
	g.runs[runID] = visitAttempt{at: now()}
	return true, visitAttempt{}
}

func (g *visitGate) finish(runID string, err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	a := g.runs[runID]
	a.done, a.err = true, err
	g.runs[runID] = a
}

// visitWake answers a visit to the preview of a sleeping run: it starts a
// wake when allowed and says what the visitor should see.
func (f *Fleet) visitWake(runID string) error {
	run, err := f.Store.Load(runID)
	if err != nil || !host.WakesOnVisit(run, f.Store.LoadSettings()) {
		return host.ErrAsleep
	}
	start, last := f.visits.begin(runID)
	switch {
	case start:
		go func() {
			ctx, cancel := context.WithTimeout(f.Ctx, visitTimeout)
			defer cancel()
			_, err := f.Wake(ctx, runID, true)
			if err != nil {
				log.Printf("preview: waking run %s for a visit: %v", runID, err)
			}
			f.visits.finish(runID, err)
		}()
		return host.ErrWaking
	case !last.done:
		return host.ErrWaking
	case last.err != nil:
		return fmt.Errorf("%w: %v", host.ErrWakeFailed, last.err)
	}
	return host.ErrAsleep
}
