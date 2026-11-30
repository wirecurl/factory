// Package quota keeps the history of a subscription's windows: every
// figure Factory learns about how much of the 5-hour and the weekly window
// is used, with where it came from and when.
//
// Factory never asks the provider for these figures. They come from answers
// it gets anyway (the headers of an agent's model requests), from what the
// agent reports, from a turn the provider refused, from a person's own
// Claude Code session that reports them, or from someone pressing "check".
// Without any of these the newest figure only ages; ViewOf says how far it
// can still be trusted.
package quota

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"factory/internal/vault"
)

// Source is where a sample comes from.
type Source string

const (
	// FromRequest is the rate limit headers of an answer to a model
	// request an agent made anyway.
	FromRequest Source = "request"
	// FromAgent is Claude Code's own rate limit event, as the agent
	// reported it in a run.
	FromAgent Source = "agent"
	// FromTurn is a turn the provider refused because a window ran out.
	FromTurn Source = "turn"
	// FromReport is a report from a person's own Claude Code session.
	FromReport Source = "report"
	// FromCheck is the answer to a check someone asked for.
	FromCheck Source = "check"
)

// passive sources come with every request; they are thinned out.
func (s Source) passive() bool { return s == FromRequest || s == FromAgent }

// Sample is what one source said about a credential's windows at one time.
type Sample struct {
	At     time.Time `json:"at"`
	Source Source    `json:"source"`
	Run    string    `json:"run,omitempty"`
	// Device names the computer a report came from.
	Device string `json:"device,omitempty"`
	// Five and Week are the windows as the source gave them: a window that
	// has reset since is not cleared here.
	Five *vault.Window `json:"five,omitempty"`
	Week *vault.Window `json:"week,omitempty"`
	// Status is the provider's word for the account: allowed,
	// allowed_warning or rejected.
	Status string `json:"status,omitempty"`
	// Other keeps, raw, what the source said beyond the two windows, such
	// as per-model weekly windows or overage, to be read later.
	Other map[string]any `json:"other,omitempty"`
}

// empty says whether a sample tells nothing.
func (x Sample) empty() bool {
	return x.Five == nil && x.Week == nil && x.Status == "" && len(x.Other) == 0
}

// Thinning of passive samples: one is written when a figure moved by at
// least minStep points, or every minGap.
const (
	minStep = 0.5
	minGap  = 5 * time.Minute
)

// DefaultKeep is how long samples are kept.
const DefaultKeep = 120 * 24 * time.Hour

var credPattern = regexp.MustCompile(`^c-[0-9a-f]{1,32}$`)

// Store keeps the samples in one file per credential and month:
// <dir>/samples/<credential>/<YYYY-MM>.jsonl, appended to only. It is safe
// for concurrent use.
type Store struct {
	dir string
	// Keep is how long samples stay; whole months go once they are older.
	Keep time.Duration
	// Now is the clock; time.Now by default.
	Now func() time.Time
	// Logf is where the store says which headers arrived; log.Printf in
	// the server.
	Logf func(format string, args ...any)

	mu     sync.Mutex
	creds  map[string]*state
	pruned time.Time
	// tokens are the report tokens, read when first needed; reported is
	// when each last reported.
	tokens   []*ReportToken
	reported map[string]time.Time
}

// state is what the store remembers of a credential.
type state struct {
	// written is the newest sample written per source, seen the newest one
	// known, written or thinned out.
	written map[Source]Sample
	seen    map[Source]Sample
	// headersOn is the day the header names were last logged.
	headersOn string
}

// Open returns the store in dir.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, "samples"), 0o700); err != nil {
		return nil, err
	}
	return &Store{dir: dir, Keep: DefaultKeep, Now: time.Now, creds: map[string]*state{}}, nil
}

func (s *Store) now() time.Time { return s.Now().UTC() }

func (s *Store) credDir(cred string) string { return filepath.Join(s.dir, "samples", cred) }

func checkCred(cred string) error {
	if !credPattern.MatchString(cred) {
		return fmt.Errorf("quota: %q is not a credential id", cred)
	}
	return nil
}

// stateLocked returns what is known of a credential, reading its newest
// samples the first time.
func (s *Store) stateLocked(cred string) *state {
	if st := s.creds[cred]; st != nil {
		return st
	}
	st := &state{written: map[Source]Sample{}, seen: map[Source]Sample{}}
	months := s.monthsLocked(cred)
	// The newest sample of every source is in the last two files, unless a
	// source has said nothing for longer, and then it no longer matters.
	if len(months) > 2 {
		months = months[len(months)-2:]
	}
	for _, m := range months {
		_ = readFile(filepath.Join(s.credDir(cred), m+".jsonl"), func(x Sample) {
			if last, ok := st.written[x.Source]; !ok || x.At.After(last.At) {
				st.written[x.Source] = x
			}
		})
	}
	for k, v := range st.written {
		st.seen[k] = v
	}
	s.creds[cred] = st
	return st
}

// monthsLocked lists the months a credential has samples of, oldest first.
func (s *Store) monthsLocked(cred string) []string {
	entries, _ := os.ReadDir(s.credDir(cred))
	var out []string
	for _, e := range entries {
		if m, ok := strings.CutSuffix(e.Name(), ".jsonl"); ok && !e.IsDir() {
			if _, err := time.Parse("2006-01", m); err == nil {
				out = append(out, m)
			}
		}
	}
	sort.Strings(out)
	return out
}

// Add keeps a sample of a credential. A passive sample is written only
// when a figure moved by at least half a point, the status changed, or
// five minutes passed since the last one of its source was written. A
// sample no newer than the newest known of its source, such as an event
// mirrored again, is dropped, except a report. Add tells whether it wrote
// the sample.
func (s *Store) Add(cred string, x Sample) (bool, error) {
	if err := checkCred(cred); err != nil {
		return false, err
	}
	if x.Source == "" || x.empty() {
		return false, nil
	}
	now := s.now()
	if x.At.IsZero() {
		x.At = now
	}
	x.At = x.At.UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.stateLocked(cred)
	seen, ok := st.seen[x.Source]
	newer := !ok || x.At.After(seen.At)
	// Reports come from several computers whose clocks differ a little;
	// they are never sent twice.
	if !newer && x.Source != FromReport {
		return false, nil
	}
	if newer {
		st.seen[x.Source] = x
	}
	if last, ok := st.written[x.Source]; ok && x.Source.passive() && !moved(last, x) && x.At.Sub(last.At) < minGap {
		return false, nil
	}
	if err := s.appendLocked(cred, x); err != nil {
		return false, err
	}
	if newer {
		st.written[x.Source] = x
	}
	s.pruneLocked(now)
	return true, nil
}

// moved says whether a sample says something other than the last one
// written. A window the new one leaves out has not moved: a refusal may
// name only the window that ran out.
func moved(last, x Sample) bool {
	return x.Status != "" && x.Status != last.Status || windowMoved(last.Five, x.Five) || windowMoved(last.Week, x.Week)
}

func windowMoved(a, b *vault.Window) bool {
	switch {
	case b == nil:
		return false
	case a == nil:
		return true
	}
	return math.Abs(a.Used-b.Used) >= minStep || a.Full != b.Full || a.Resets != b.Resets
}

func (s *Store) appendLocked(cred string, x Sample) error {
	dir := s.credDir(cred)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, x.At.Format("2006-01")+".jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(x)
	_, err = f.Write(append(b, '\n'))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// pruneLocked removes, once a day, the months that ended longer ago than
// Keep.
func (s *Store) pruneLocked(now time.Time) {
	if now.Sub(s.pruned) < 24*time.Hour {
		return
	}
	s.pruned = now
	cut := now.Add(-s.Keep)
	creds, _ := os.ReadDir(filepath.Join(s.dir, "samples"))
	for _, c := range creds {
		if !c.IsDir() {
			continue
		}
		for _, m := range s.monthsLocked(c.Name()) {
			start, _ := time.Parse("2006-01", m)
			if !start.AddDate(0, 1, 0).After(cut) {
				_ = os.Remove(filepath.Join(s.credDir(c.Name()), m+".jsonl"))
			}
		}
	}
}

// Samples returns a credential's samples from from to to, oldest first.
func (s *Store) Samples(cred string, from, to time.Time) ([]Sample, error) {
	if err := checkCred(cred); err != nil {
		return nil, err
	}
	if keep := s.now().Add(-s.Keep); from.Before(keep) {
		from = keep
	}
	s.mu.Lock()
	months := s.monthsLocked(cred)
	s.mu.Unlock()
	out := []Sample{}
	for _, m := range months {
		start, _ := time.Parse("2006-01", m)
		if !start.AddDate(0, 1, 0).After(from) || start.After(to) {
			continue
		}
		err := readFile(filepath.Join(s.credDir(cred), m+".jsonl"), func(x Sample) {
			if !x.At.Before(from) && !x.At.After(to) {
				out = append(out, x)
			}
		})
		if err != nil {
			return nil, err
		}
	}
	// Agents' events carry their host's time, so a file is nearly but not
	// strictly in order.
	slices.SortStableFunc(out, func(a, b Sample) int { return a.At.Compare(b.At) })
	return out, nil
}

// readFile calls each for every sample in a file. Lines that cannot be
// read, such as a last one cut off by a crash, are skipped.
func readFile(path string, each func(Sample)) error {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var x Sample
		if json.Unmarshal(sc.Bytes(), &x) == nil && !x.At.IsZero() {
			each(x)
		}
	}
	return sc.Err()
}

// Latest returns the newest sample known of each source of a credential.
func (s *Store) Latest(cred string) []Sample {
	if checkCred(cred) != nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.stateLocked(cred)
	out := make([]Sample, 0, len(st.seen))
	for _, x := range st.seen {
		out = append(out, x)
	}
	slices.SortFunc(out, func(a, b Sample) int { return a.At.Compare(b.At) })
	return out
}

// Forget removes everything kept of a credential: its samples and its
// report tokens.
func (s *Store) Forget(cred string) error {
	if err := checkCred(cred); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.creds, cred)
	if err := s.forgetTokensLocked(cred); err != nil {
		return err
	}
	return os.RemoveAll(s.credDir(cred))
}

// Headers keeps what the rate limit headers of an answer say about a
// credential's windows, for a run or none. The first answer of each day
// also logs which header names arrived: they are not documented, and a
// renamed one would otherwise only show as figures that stop coming.
func (s *Store) Headers(cred, run string, source Source, headers map[string]string) {
	if checkCred(cred) != nil || len(headers) == 0 {
		return
	}
	s.logNames(cred, headers)
	l := vault.ReadLimits(headers)
	x := Sample{Source: source, Run: run, Five: l.Five, Week: l.Week, Status: l.Status}
	for k, v := range l.Other {
		if x.Other == nil {
			x.Other = map[string]any{}
		}
		x.Other[k] = v
	}
	if x.Five == nil && x.Week == nil && x.Status == "" {
		return // an API key's limits, not a subscription's windows
	}
	if _, err := s.Add(cred, x); err != nil && s.Logf != nil {
		s.Logf("quota: cannot keep a sample of %s: %v", cred, err)
	}
}

func (s *Store) logNames(cred string, headers map[string]string) {
	day := s.now().Format("2006-01-02")
	s.mu.Lock()
	st := s.stateLocked(cred)
	first := st.headersOn != day
	st.headersOn = day
	s.mu.Unlock()
	if !first || s.Logf == nil {
		return
	}
	names := make([]string, 0, len(headers))
	for k := range headers {
		names = append(names, k)
	}
	sort.Strings(names)
	s.Logf("quota: the provider's answers for %s carry %s", cred, strings.Join(names, ", "))
}
