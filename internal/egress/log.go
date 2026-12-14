package egress

import (
	"sync"
	"time"
)

// Entry is one request or connection out of a sandbox. It never holds
// headers or bodies.
type Entry struct {
	ID         int64     `json:"id"`
	Time       time.Time `json:"time"`
	Host       string    `json:"host"`
	Run        string    `json:"run"`
	Kind       string    `json:"kind"`   // api, tunnel, git or mcp
	Target     string    `json:"target"` // provider and path, host:port, repository, or MCP server and host
	Decision   string    `json:"decision"`
	Status     int       `json:"status,omitempty"`
	Up         int64     `json:"up"`
	Down       int64     `json:"down"`
	Millis     int64     `json:"millis"`
	Credential string    `json:"credential,omitempty"`
	Note       string    `json:"note,omitempty"`
	Open       bool      `json:"open,omitempty"` // still in progress
}

// Decisions.
const (
	Allowed = "allowed"
	Denied  = "denied"
	Failed  = "failed"
)

// Totals count what went out since the server started.
type Totals struct {
	Requests int64 `json:"requests"`
	Denied   int64 `json:"denied"`
	Failed   int64 `json:"failed"`
	Up       int64 `json:"up"`
	Down     int64 `json:"down"`
	Open     int64 `json:"open"`
}

// Log keeps the most recent entries.
type Log struct {
	mu      sync.Mutex
	entries []*Entry
	next    int64
	totals  Totals
}

const logSize = 1000

func (l *Log) start(e Entry) *Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.next++
	e.ID = l.next
	e.Time = time.Now().UTC()
	e.Open = true
	p := &e
	l.entries = append(l.entries, p)
	if len(l.entries) > logSize {
		l.entries = l.entries[len(l.entries)-logSize:]
	}
	l.totals.Requests++
	l.totals.Open++
	return p
}

func (l *Log) finish(e *Entry, change func(*Entry)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !e.Open {
		return
	}
	change(e)
	e.Open = false
	e.Millis = time.Since(e.Time).Milliseconds()
	l.totals.Open--
	l.totals.Up += e.Up
	l.totals.Down += e.Down
	switch e.Decision {
	case Denied:
		l.totals.Denied++
	case Failed:
		l.totals.Failed++
	}
}

// Recent returns up to n entries, newest first, optionally of one run.
func (l *Log) Recent(n int, run string) ([]Entry, Totals) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []Entry
	for i := len(l.entries) - 1; i >= 0 && len(out) < n; i-- {
		e := *l.entries[i]
		if run != "" && e.Run != run {
			continue
		}
		if e.Open {
			e.Millis = time.Since(e.Time).Milliseconds()
		}
		out = append(out, e)
	}
	return out, l.totals
}
