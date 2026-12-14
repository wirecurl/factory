package host

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"factory/internal/event"
)

// logLocks keep an event log from being appended to while it is pruned.
var logLocks sync.Map // path → *sync.Mutex

func logLock(path string) *sync.Mutex {
	l, _ := logLocks.LoadOrStore(path, new(sync.Mutex))
	return l.(*sync.Mutex)
}

// PruneEvents drops the events of a log from before keepFrom, whole turns
// at a time: a turn goes once all its events are older, as does what came
// before the first turn; a turn with any event since stays whole, and so
// does the latest turn, however old. Events that stay keep their numbers.
// With dryRun it only counts.
func PruneEvents(path string, keepFrom time.Time, dryRun bool) (int, error) {
	l := logLock(path)
	l.Lock()
	defer l.Unlock()
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	lines := bytes.SplitAfter(b, []byte{'\n'})
	// begin is where the turn of the current line begins, or the log.
	begin := -1
	cut := -1
	for i, line := range lines {
		var head struct {
			Time time.Time `json:"time"`
			Type string    `json:"type"`
		}
		if err := json.Unmarshal(line, &head); err != nil {
			if i == 0 {
				return 0, nil // not a log this can read
			}
			continue
		}
		if i == 0 || head.Type == event.TurnStarted {
			begin = i
		}
		if !head.Time.Before(keepFrom) {
			cut = begin
			break
		}
	}
	if cut < 0 {
		cut = begin
	}
	if cut <= 0 {
		return 0, nil
	}
	if dryRun {
		return cut, nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".events-*")
	if err != nil {
		return 0, err
	}
	defer os.Remove(tmp.Name())
	for _, line := range lines[cut:] {
		if _, err := tmp.Write(line); err != nil {
			tmp.Close()
			return 0, err
		}
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return 0, err
	}
	if err := tmp.Close(); err != nil {
		return 0, err
	}
	return cut, os.Rename(tmp.Name(), path)
}

// PruneEvents drops the old events of the standing runs on this host that
// have no sandbox: a sandbox writes its log as long as it lives, so its run
// waits for the next time. No sandbox starts meanwhile.
func (m *Manager) PruneEvents(now time.Time, dryRun bool) []Action {
	m.mu.Lock()
	defer m.mu.Unlock()
	keep := time.Duration(m.settings().StandingEvents)
	runs, err := m.Store.List()
	if err != nil {
		return []Action{{Kind: "events", Do: "drop old events", Error: err.Error()}}
	}
	var actions []Action
	for _, r := range runs {
		if !r.Standing || m.live[r.ID] != nil {
			continue
		}
		n, err := PruneEvents(m.Store.EventsPath(r.ID), now.Add(-keep), dryRun)
		if n == 0 && err == nil {
			continue
		}
		a := Action{Kind: "events", Name: r.ID, Run: r.ID, Do: "drop old events",
			Reason: fmt.Sprintf("%d events of turns older than %s; the run stands", n, Duration(keep))}
		if err != nil {
			a.Error = err.Error()
		}
		actions = append(actions, a)
	}
	return actions
}
