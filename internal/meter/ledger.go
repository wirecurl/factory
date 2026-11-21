package meter

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Use is what a run, a credential or an hour used.
type Use struct {
	Requests int64  `json:"requests"`
	Tokens   Tokens `json:"tokens"`
	// Cost is in US dollars at the list prices. Answers from models without
	// a known price add nothing to it and count in Unpriced.
	Cost     float64 `json:"cost"`
	Unpriced int64   `json:"unpriced,omitempty"`
}

func (u *Use) add(a Answer) {
	u.Requests++
	u.Tokens.add(a.Tokens)
	if usd, ok := Cost(a); ok {
		u.Cost += usd
	} else {
		u.Unpriced++
	}
}

func (u *Use) sum(o Use) {
	u.Requests += o.Requests
	u.Tokens.add(o.Tokens)
	u.Cost += o.Cost
	u.Unpriced += o.Unpriced
}

// RunUse is what one run used, in all and per model.
type RunUse struct {
	Use
	Models  map[string]*Use `json:"models"`
	Updated time.Time       `json:"updated"`
}

// hour is what one credential used in one hour.
type hour struct {
	Start time.Time `json:"start"`
	Use
}

// keepHours is how long a credential's hours are kept: a week, the longest
// window a provider counts, and a day more.
const keepHours = 8 * 24

// Ledger keeps the use of runs and credentials. It is safe for concurrent
// use and writes itself to a file a little after each change.
type Ledger struct {
	mu    sync.Mutex
	path  string
	runs  map[string]*RunUse
	creds map[string][]hour
	dirty bool
	now   func() time.Time
}

type stored struct {
	Runs        map[string]*RunUse `json:"runs"`
	Credentials map[string][]hour  `json:"credentials"`
}

// Open reads the ledger in dir, or starts an empty one.
func Open(dir string) (*Ledger, error) {
	l := &Ledger{path: filepath.Join(dir, "usage.json"), runs: map[string]*RunUse{}, creds: map[string][]hour{}, now: time.Now}
	b, err := os.ReadFile(l.path)
	if errors.Is(err, fs.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return nil, err
	}
	var s stored
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	if s.Runs != nil {
		l.runs = s.Runs
	}
	if s.Credentials != nil {
		l.creds = s.Credentials
	}
	return l, nil
}

// Record adds an answer to its run and its credential.
func (l *Ledger) Record(run, credential string, a Answer) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now().UTC()
	if run != "" {
		r := l.runs[run]
		if r == nil {
			r = &RunUse{Models: map[string]*Use{}}
			l.runs[run] = r
		}
		r.add(a)
		m := r.Models[a.Model]
		if m == nil {
			m = &Use{}
			r.Models[a.Model] = m
		}
		m.add(a)
		r.Updated = now
	}
	if credential != "" {
		start := now.Truncate(time.Hour)
		hs := l.creds[credential]
		if n := len(hs); n == 0 || !hs[n-1].Start.Equal(start) {
			hs = append(hs, hour{Start: start})
		}
		hs[len(hs)-1].add(a)
		// Hours too old to matter for any window go.
		cut := 0
		for cut < len(hs) && now.Sub(hs[cut].Start) > keepHours*time.Hour {
			cut++
		}
		l.creds[credential] = hs[cut:]
	}
	l.saveSoonLocked()
}

// Run returns what a run used.
func (l *Ledger) Run(id string) (RunUse, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	r := l.runs[id]
	if r == nil {
		return RunUse{Models: map[string]*Use{}}, false
	}
	out := RunUse{Use: r.Use, Models: make(map[string]*Use, len(r.Models)), Updated: r.Updated}
	for k, v := range r.Models {
		c := *v
		out.Models[k] = &c
	}
	return out, true
}

// Since returns what a credential used from the hour that holds since on.
// Hours are the unit, so the start of a window is rounded down to its hour.
func (l *Ledger) Since(credential string, since time.Time) Use {
	l.mu.Lock()
	defer l.mu.Unlock()
	var u Use
	from := since.UTC().Truncate(time.Hour)
	for _, h := range l.creds[credential] {
		if !h.Start.Before(from) {
			u.sum(h.Use)
		}
	}
	return u
}

// Forget drops a credential's hours, once it is gone.
func (l *Ledger) Forget(credential string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.creds, credential)
	l.saveSoonLocked()
}

func (l *Ledger) saveSoonLocked() {
	if l.dirty {
		return
	}
	l.dirty = true
	time.AfterFunc(2*time.Second, func() { _ = l.Flush() })
}

// Flush writes the ledger now.
func (l *Ledger) Flush() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.dirty = false
	b, err := json.Marshal(stored{Runs: l.runs, Credentials: l.creds})
	if err != nil {
		return err
	}
	tmp := l.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, l.path)
}
