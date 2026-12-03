package fleet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"factory/internal/event"
	"factory/internal/host"
	"factory/internal/hostapi"
)

// Under gVisor everything in a sandbox counts against the machine's memory
// in one block: the agent, the app, its Compose services and the files it
// keeps in memory. Many runs on few machines means throughput, not that
// all of them are awake at once: a sleeping run costs no memory, a working
// one without its app little, one with its app a lot. So before a sandbox
// starts anywhere, the server checks that its host has room for it, from
// what the hosts report and what the run's repository needed before. When
// there is none, sandboxes that nobody is using sleep to make room, and
// what still does not fit waits in a queue (queue.go) rather than pushing
// the machine into killing sandboxes.

// priority orders what asks for a sandbox, most urgent first.
type priority int

const (
	forPerson  priority = iota // a message, answer, wake or commit for a run someone works on
	forNew                     // a new run
	forVisitor                 // a visitor to a preview who asked to start the app
)

func (p priority) String() string {
	switch p {
	case forPerson:
		return "person"
	case forNew:
		return "new"
	}
	return "visitor"
}

// minIdle is how long a sandbox must have been left alone before it sleeps
// to make room for a request of each priority. Visitors only take the room
// of sandboxes that have been idle for a while.
var minIdle = map[priority]time.Duration{
	forPerson:  time.Minute,
	forNew:     3 * time.Minute,
	forVisitor: 10 * time.Minute,
}

// What a repository's sandbox is expected to need before it was seen,
// measured on a web project with a database (2026-12-03): the agent alone,
// and the agent with the app and its Compose services.
const (
	defaultAgentMemory = 640 << 20
	defaultAppMemory   = 1536 << 20
	// headroom is kept free of what the machine reports as available.
	headroom = 256 << 20
)

// keepPeaks is how many of a repository's last sandboxes its estimate
// follows.
const keepPeaks = 5

// FullError means no host has room for a sandbox right now.
type FullError struct {
	Host   string // the host's name, empty when any host would do
	Need   int64
	Free   int64
	Awake  int // sandboxes awake on the host
	Busy   int // of those, working for someone
	Ahead  int // requests that wait before this one
	Reason string
}

func (e *FullError) Error() string { return e.Reason }

// RetryAfter is when it makes sense to ask again.
func (e *FullError) RetryAfter() time.Duration { return 30 * time.Second }

// memoryBook is what the server learned of each repository's memory.
type memoryBook struct {
	mu    sync.Mutex
	path  string
	Repos map[string]*repoMemory `json:"repos"`
}

// repoMemory holds the peaks of a repository's last sandboxes, with and
// without the app.
type repoMemory struct {
	App   []int64 `json:"app,omitempty"`
	Agent []int64 `json:"agent,omitempty"`
	Limit int64   `json:"limit,omitempty"` // the sandbox limit last seen
}

func repoKey(r *host.Repo) string {
	if r == nil {
		return ""
	}
	return strings.ToLower(r.Name)
}

func (b *memoryBook) load() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.Repos != nil {
		return
	}
	b.Repos = map[string]*repoMemory{}
	if raw, err := os.ReadFile(b.path); err == nil {
		_ = json.Unmarshal(raw, b)
		if b.Repos == nil {
			b.Repos = map[string]*repoMemory{}
		}
	}
}

// estimate is what a sandbox of the repository is expected to need: a
// tenth more than the highest of its last peaks, or the default before
// any was seen.
func (b *memoryBook) estimate(repo string, app bool) int64 {
	b.load()
	b.mu.Lock()
	defer b.mu.Unlock()
	def, peaks := int64(defaultAgentMemory), []int64(nil)
	if app {
		def = defaultAppMemory
	}
	rm := b.Repos[repo]
	if rm != nil {
		peaks = rm.Agent
		if app {
			peaks = rm.App
		}
	}
	if len(peaks) == 0 {
		return def
	}
	est := slices.Max(peaks) * 11 / 10
	if rm.Limit > 0 {
		est = min(est, rm.Limit)
	}
	return max(est, 128<<20)
}

// learn keeps a sandbox's peak.
func (b *memoryBook) learn(repo string, app bool, peak, limit int64) {
	if peak <= 0 {
		return
	}
	b.load()
	b.mu.Lock()
	defer b.mu.Unlock()
	rm := b.Repos[repo]
	if rm == nil {
		rm = &repoMemory{}
		b.Repos[repo] = rm
	}
	list := &rm.Agent
	if app {
		list = &rm.App
	}
	*list = append(*list, peak)
	if len(*list) > keepPeaks {
		*list = (*list)[len(*list)-keepPeaks:]
	}
	if limit > 0 {
		rm.Limit = limit
	}
	if b.path != "" {
		_ = writeJSON(b.path, b)
	}
}

// learnFrom takes a sandbox.stopped event's memory into the book.
func (f *Fleet) learnFrom(e *event.Event) {
	var d struct {
		Memory *struct {
			Peak  int64 `json:"peak"`
			Limit int64 `json:"limit"`
			App   bool  `json:"app"`
		} `json:"memory"`
	}
	if json.Unmarshal(e.Data, &d) != nil || d.Memory == nil {
		return
	}
	run, err := f.Store.Load(e.Run)
	if err != nil {
		return
	}
	f.book().learn(repoKey(run.Repo), d.Memory.App, d.Memory.Peak, d.Memory.Limit)
}

func (f *Fleet) book() *memoryBook {
	f.placeOnce.Do(func() {
		if f.mem == nil {
			f.mem = &memoryBook{}
			if f.Dir != "" {
				f.mem.path = filepath.Join(f.Dir, "memory.json")
			}
		}
	})
	return f.mem
}

// wantsApp tells whether a sleeping run's next sandbox starts its app.
func wantsApp(run *host.Run, services bool) bool {
	if services {
		return true
	}
	return run.StartApp && (run.Crash == nil || run.Crash.Cause != "memory")
}

// awake is a sandbox that is up, with what it is expected to need.
type awake struct {
	host.SandboxMemory
	expect int64
}

// room is one host's memory at a moment.
type room struct {
	id, name string
	mem      hostapi.Memory
	awake    []awake
	pending  map[string]int64 // sandboxes being started: run to need
}

// free is what is left on the host for another sandbox: of its budget,
// less what the awake sandboxes are expected to need and what is being
// started; and no more than the machine reports as available, less what
// the awake sandboxes may still grow.
func (r *room) free() int64 {
	used, growth := int64(0), int64(0)
	for _, a := range r.awake {
		used += a.expect
		growth += max(0, a.expect-a.Used)
	}
	for _, n := range r.pending {
		used += n
		growth += n
	}
	free := r.mem.Budget - used
	if r.mem.Available > 0 {
		free = min(free, r.mem.Available-headroom-growth)
	}
	return free
}

// fits tells whether a sandbox that needs need may start: when there is
// room, or when nothing else is awake or starting on the host, as one
// sandbox always may.
func (r *room) fits(need int64) bool {
	return need <= r.free() || (len(r.awake) == 0 && len(r.pending) == 0)
}

func (r *room) busy() int {
	n := 0
	for _, a := range r.awake {
		if a.Busy {
			n++
		}
	}
	return n
}

// plan picks the sandboxes that would sleep so that need fits, longest
// idle first. It returns nil, false when even that would not do.
func (r *room) plan(need int64, prio priority, self string, now time.Time) ([]awake, bool) {
	if r.fits(need) {
		return nil, true
	}
	var idle []awake
	for _, a := range r.awake {
		if a.Busy || a.Awake || a.Run == self || r.pending[a.Run] > 0 || now.Sub(a.Active) < minIdle[prio] {
			continue
		}
		idle = append(idle, a)
	}
	sort.Slice(idle, func(i, j int) bool { return idle[i].Active.Before(idle[j].Active) })
	trial := *r
	trial.awake = slices.Clone(r.awake)
	for i, a := range idle {
		trial.awake = slices.DeleteFunc(trial.awake, func(b awake) bool { return b.Run == a.Run })
		if trial.fits(need) {
			return idle[:i+1], true
		}
	}
	return nil, false
}

// full says why a sandbox does not fit on the host.
func (r *room) full(need int64, ahead int) *FullError {
	e := &FullError{Host: r.name, Need: need, Free: max(0, r.free()), Awake: len(r.awake), Busy: r.busy(), Ahead: ahead}
	switch {
	case ahead > 0:
		e.Reason = fmt.Sprintf("Host %s is full, and %d %s for room before this one.", r.name, ahead, plural(ahead, "request waits", "requests wait"))
	default:
		e.Reason = fmt.Sprintf("Host %s has no room for another sandbox right now: it would need about %s, %s is free, and %d of the %d awake %s working.",
			r.name, host.Bytes(need), host.Bytes(e.Free), e.Busy, e.Awake, plural(e.Awake, "sandbox is", "sandboxes are"))
	}
	return e
}

// minutes says a duration in whole minutes, as people read it.
func minutes(d time.Duration) string {
	n := int(d.Round(time.Minute) / time.Minute)
	if n == 1 {
		return "a minute"
	}
	return fmt.Sprintf("%d minutes", n)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// placer is how the server reaches hosts to place sandboxes; tests replace
// it.
type placer interface {
	memory(ctx context.Context, hostID string) (hostapi.Memory, error)
	sleepIdle(ctx context.Context, hostID, runID, reason string) error
	hosts() []HostView
}

type linkPlacer struct{ f *Fleet }

func (p linkPlacer) memory(ctx context.Context, hostID string) (hostapi.Memory, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return p.f.Client(hostID).Memory(ctx)
}

func (p linkPlacer) sleepIdle(ctx context.Context, hostID, runID, reason string) error {
	return p.f.Client(hostID).SleepIdle(ctx, runID, reason)
}

func (p linkPlacer) hosts() []HostView { return p.f.Hosts() }

func (f *Fleet) placer() placer {
	if f.place != nil {
		return f.place
	}
	return linkPlacer{f}
}

// roomOf reads a host's memory and what its awake sandboxes are expected
// to need. The caller holds f.placeMu.
func (f *Fleet) roomOf(ctx context.Context, hostID, name string) (*room, error) {
	mem, err := f.placer().memory(ctx, hostID)
	if err != nil {
		var re *hostapi.RemoteError
		if errors.As(err, &re) && re.Status == 404 {
			// A host from before memory was reported: no limit is known.
			return &room{id: hostID, name: name, mem: hostapi.Memory{Budget: 1 << 50}}, nil
		}
		return nil, err
	}
	r := &room{id: hostID, name: name, mem: mem, pending: map[string]int64{}}
	for _, s := range mem.Sandboxes {
		repo := ""
		if run, err := f.Store.Load(s.Run); err == nil {
			repo = repoKey(run.Repo)
		}
		r.awake = append(r.awake, awake{SandboxMemory: s, expect: max(s.Used, f.book().estimate(repo, s.App))})
	}
	for run, n := range f.pending[hostID] {
		if !slices.ContainsFunc(r.awake, func(a awake) bool { return a.Run == run }) {
			r.pending[run] = n
		}
	}
	return r, nil
}

// ask is one request for a sandbox.
type ask struct {
	run  string   // the run; for a new one, its id to be
	host string   // the host it must be on; empty: any
	repo string   // the run's repository, for its estimate
	app  bool     // the sandbox runs the app
	prio priority // who asks
	// ahead counts the requests in the queue that come first on that host;
	// the queue sets it to zero when it places its own.
	ahead func(hostID string) int
}

// admit finds room for a sandbox and reserves it: on the run's host, or
// for a new run on the host with the most room. It puts idle sandboxes to
// sleep when that makes room. It returns the host and a function that
// gives the reservation back once the sandbox is up (or did not start);
// when nothing fits, a *FullError.
func (f *Fleet) admit(ctx context.Context, a ask) (string, func(), error) {
	f.placeMu.Lock()
	defer f.placeMu.Unlock()
	if f.pending == nil {
		f.pending = map[string]map[string]int64{}
	}
	var candidates []HostView
	for _, v := range f.placer().hosts() {
		if (a.host == "" || v.ID == a.host) && v.Connected && v.Removed == nil {
			candidates = append(candidates, v)
		}
	}
	if len(candidates) == 0 {
		if a.host != "" {
			name := a.host
			f.mu.Lock()
			if h := f.hosts[a.host]; h != nil {
				name = h.Name
			}
			f.mu.Unlock()
			return "", nil, &OfflineError{Host: name}
		}
		return "", nil, ErrNoHost
	}
	var rooms []*room
	var errs []error
	for _, v := range candidates {
		r, err := f.roomOf(ctx, v.ID, v.Name)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", v.Name, err))
			continue
		}
		rooms = append(rooms, r)
	}
	if len(rooms) == 0 {
		return "", nil, errors.Join(errs...)
	}
	need := f.book().estimate(a.repo, a.app)
	// A run that is awake already needs room only for its app, when it
	// gets it now.
	key := a.run
	for _, r := range rooms {
		if i := slices.IndexFunc(r.awake, func(s awake) bool { return s.Run == a.run }); i >= 0 {
			cur := r.awake[i]
			if !a.app || cur.App {
				return r.id, func() {}, nil
			}
			need, key = max(0, need-cur.expect), a.run+"#app"
			rooms = []*room{r}
			break
		}
	}
	ahead := func(r *room) int {
		if a.ahead == nil {
			return 0
		}
		return a.ahead(r.id)
	}
	// Most room first; a host that fits without anything sleeping wins
	// over one that needs sandboxes put to sleep.
	sort.SliceStable(rooms, func(i, j int) bool { return rooms[i].free() > rooms[j].free() })
	now := time.Now()
	var best *room
	var sleep []awake
	for _, r := range rooms {
		if ahead(r) > 0 {
			continue
		}
		if r.fits(need) {
			best, sleep = r, nil
			break
		}
		if s, ok := r.plan(need, a.prio, a.run, now); ok && best == nil {
			best, sleep = r, s
		}
	}
	if best == nil {
		r := rooms[0]
		return "", nil, r.full(need, ahead(r))
	}
	for _, s := range sleep {
		reason := fmt.Sprintf("put to sleep to make room for another run on host %s, after %s without use", best.name, minutes(time.Since(s.Active)))
		if err := f.placer().sleepIdle(ctx, best.id, s.Run, reason); err != nil {
			// It started working meanwhile; what still does not fit waits.
			return "", nil, best.full(need, 0)
		}
	}
	if len(sleep) > 0 {
		// The machine reports the freed memory only once it is given back;
		// count on the estimate meanwhile.
		best.awake = slices.DeleteFunc(best.awake, func(b awake) bool { return slices.ContainsFunc(sleep, func(s awake) bool { return s.Run == b.Run }) })
	}
	byHost := f.pending[best.id]
	if byHost == nil {
		byHost = map[string]int64{}
		f.pending[best.id] = byHost
	}
	byHost[key] = need
	id := best.id
	return id, func() {
		f.placeMu.Lock()
		delete(f.pending[id], key)
		f.placeMu.Unlock()
	}, nil
}
