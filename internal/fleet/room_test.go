package fleet

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"factory/internal/host"
	"factory/internal/hostapi"
)

const gb = 1 << 30

// fakeHosts stands in for connected hosts: their memory, and sandboxes
// that start and sleep.
type fakeHosts struct {
	mu    sync.Mutex
	views []HostView
	mem   map[string]*hostapi.Memory
	slept []string
	turns []string // host/run of every turn started
}

func (h *fakeHosts) memory(_ context.Context, hostID string) (hostapi.Memory, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	m := *h.mem[hostID]
	m.Sandboxes = slices.Clone(m.Sandboxes)
	return m, nil
}

func (h *fakeHosts) sleepIdle(_ context.Context, hostID, runID, _ string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	m := h.mem[hostID]
	i := slices.IndexFunc(m.Sandboxes, func(s host.SandboxMemory) bool { return s.Run == runID })
	if i < 0 {
		return nil
	}
	if m.Sandboxes[i].Busy {
		return host.ErrOccupied
	}
	m.Sandboxes = slices.Delete(m.Sandboxes, i, i+1)
	h.slept = append(h.slept, runID)
	return nil
}

func (h *fakeHosts) hosts() []HostView {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.views)
}

// add puts an awake sandbox on a host.
func (h *fakeHosts) add(hostID string, s host.SandboxMemory) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if s.Active.IsZero() {
		s.Active = time.Now()
	}
	h.mem[hostID].Sandboxes = append(h.mem[hostID].Sandboxes, s)
}

// end lets a sandbox go to sleep by itself.
func (h *fakeHosts) end(hostID, runID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	m := h.mem[hostID]
	m.Sandboxes = slices.DeleteFunc(m.Sandboxes, func(s host.SandboxMemory) bool { return s.Run == runID })
}

func (h *fakeHosts) started() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.turns)
}

// roomFleet is a fleet with hosts of the given budgets in GB, each with
// as much available as its budget.
func roomFleet(t *testing.T, budgets map[string]float64) (*Fleet, *fakeHosts) {
	t.Helper()
	h := &fakeHosts{mem: map[string]*hostapi.Memory{}}
	names := make([]string, 0, len(budgets))
	for id := range budgets {
		names = append(names, id)
	}
	slices.Sort(names)
	for _, id := range names {
		b := int64(budgets[id] * gb)
		h.views = append(h.views, HostView{Host: Host{ID: id, Name: id}, Connected: true})
		h.mem[id] = &hostapi.Memory{Total: b + gb, Available: b + headroom, Budget: b}
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	f := &Fleet{Store: host.Store{Dir: t.TempDir()}, Dir: t.TempDir(), Ctx: ctx, place: h}
	f.turn = func(_ context.Context, hostID, runID string, req hostapi.TurnRequest) (host.Run, error) {
		h.mu.Lock()
		h.turns = append(h.turns, hostID+"/"+runID)
		h.mu.Unlock()
		h.add(hostID, host.SandboxMemory{Run: runID, Used: 200 << 20, Busy: true, App: req.StartApp})
		return host.Run{ID: runID, Host: hostID, State: host.StateRunning}, nil
	}
	return f, h
}

func TestARepositorysEstimateFollowsItsPeaks(t *testing.T) {
	b := &memoryBook{path: t.TempDir() + "/memory.json"}
	if b.estimate("acme/web", true) != defaultAppMemory || b.estimate("acme/web", false) != defaultAgentMemory {
		t.Fatal("no defaults before anything was seen")
	}
	b.learn("acme/web", true, gb, 2*gb)
	if got := b.estimate("acme/web", true); got != gb*11/10 {
		t.Fatalf("estimate after one peak of 1 GB = %d", got)
	}
	if b.estimate("acme/web", false) != defaultAgentMemory {
		t.Fatal("a peak with the app changed the estimate without it")
	}
	// Running out of memory at the limit does not ask for more than it.
	b.learn("acme/web", true, 2*gb, 2*gb)
	if got := b.estimate("acme/web", true); got != 2*gb {
		t.Fatalf("estimate = %s, want the limit", host.Bytes(got))
	}
	for range keepPeaks {
		b.learn("acme/web", true, gb/2, 2*gb)
	}
	if got := b.estimate("acme/web", true); got != gb/2*11/10 {
		t.Fatalf("old peaks still count: %s", host.Bytes(got))
	}
	again := &memoryBook{path: b.path}
	if again.estimate("acme/web", true) != gb/2*11/10 {
		t.Fatal("the book was not kept on disk")
	}
}

func TestANewRunGoesWhereThereIsMostRoom(t *testing.T) {
	f, h := roomFleet(t, map[string]float64{"a": 3, "b": 3})
	h.add("a", host.SandboxMemory{Run: "x", Used: gb, Busy: true})
	run, err := f.Start(context.Background(), "", hostapi.TurnRequest{Prompt: "go", Owner: "ann"})
	if err != nil || run.Queue != nil {
		t.Fatalf("start = %+v, %v", run, err)
	}
	if got := h.started(); len(got) != 1 || !strings.HasPrefix(got[0], "b/") {
		t.Fatalf("started %v, want on b", got)
	}
}

func TestIdleSandboxesSleepToMakeRoom(t *testing.T) {
	f, h := roomFleet(t, map[string]float64{"a": 4})
	old := time.Now().Add(-20 * time.Minute)
	h.add("a", host.SandboxMemory{Run: "working", Used: 1200 << 20, Busy: true, App: true, Active: old})
	h.add("a", host.SandboxMemory{Run: "idle", Used: 1200 << 20, App: true, Active: old})
	h.add("a", host.SandboxMemory{Run: "fresh", Used: 300 << 20, Active: time.Now()})

	// A visitor may not take the room of a sandbox used a minute ago, but
	// of one left alone for long.
	_, release, err := f.admit(context.Background(), ask{run: "v", host: "a", app: true, prio: forVisitor})
	if err != nil {
		t.Fatalf("admit for a visitor: %v", err)
	}
	release()
	if !slices.Equal(h.slept, []string{"idle"}) {
		t.Fatalf("slept %v, want only the long idle one", h.slept)
	}

	// Nothing else is idle long enough for a visitor; a person may have
	// the fresh one's room after a minute, never the working one's.
	h.add("a", host.SandboxMemory{Run: "v", Used: 1200 << 20, App: true, Busy: true})
	_, _, err = f.admit(context.Background(), ask{run: "p", host: "a", prio: forVisitor})
	var full *FullError
	if !errors.As(err, &full) || full.Awake != 3 || full.Busy != 2 {
		t.Fatalf("admit = %v (%+v), want full with 2 of 3 working", err, full)
	}
	if !strings.Contains(full.Reason, "no room") {
		t.Fatalf("reason = %q", full.Reason)
	}
	h.end("a", "fresh")
	h.add("a", host.SandboxMemory{Run: "fresh", Used: 300 << 20, Active: time.Now().Add(-2 * time.Minute)})
	if _, release, err = f.admit(context.Background(), ask{run: "p", host: "a", prio: forPerson}); err != nil {
		t.Fatalf("admit for a person: %v", err)
	}
	release()
	if !slices.Equal(h.slept, []string{"idle", "fresh"}) {
		t.Fatalf("slept %v", h.slept)
	}
}

func TestNothingSleepsWhenItWouldNotMakeEnoughRoom(t *testing.T) {
	// A sandbox a person keeps awake does not sleep for others either.
	f, h := roomFleet(t, map[string]float64{"a": 3.5})
	old := time.Now().Add(-time.Hour)
	h.add("a", host.SandboxMemory{Run: "working", Used: 1500 << 20, Busy: true, Active: old})
	h.add("a", host.SandboxMemory{Run: "idle", Used: 100 << 20, Active: old})
	h.add("a", host.SandboxMemory{Run: "kept", Used: 1500 << 20, Awake: true, Active: old})
	_, _, err := f.admit(context.Background(), ask{run: "p", host: "a", app: true, prio: forPerson})
	var full *FullError
	if !errors.As(err, &full) {
		t.Fatalf("admit = %v, want full", err)
	}
	if len(h.slept) != 0 {
		t.Fatalf("slept %v for nothing", h.slept)
	}
}

func TestASandboxAloneAlwaysStarts(t *testing.T) {
	f, _ := roomFleet(t, map[string]float64{"small": 0.5})
	_, release, err := f.admit(context.Background(), ask{run: "p", app: true, prio: forNew})
	if err != nil {
		t.Fatalf("admit on an empty host: %v", err)
	}
	// While it starts, the next one has to wait.
	_, _, err = f.admit(context.Background(), ask{run: "q", prio: forNew})
	var full *FullError
	if !errors.As(err, &full) {
		t.Fatalf("second admit = %v, want full", err)
	}
	release()
}

func TestTurnsWaitForRoomAndGoInOrder(t *testing.T) {
	f, h := roomFleet(t, map[string]float64{"a": 2})
	h.add("a", host.SandboxMemory{Run: "busy", Used: 1800 << 20, Busy: true})

	first, err := f.Start(context.Background(), "", hostapi.TurnRequest{Prompt: "one", Owner: "ann"})
	if err != nil || first.Queue == nil || first.Queue.Position != 1 || first.State != host.StateQueued {
		t.Fatalf("first = %+v, %v; want queued", first, err)
	}
	if !strings.Contains(first.Queue.Reason, "no room") {
		t.Fatalf("reason = %q", first.Queue.Reason)
	}
	second, _ := f.Start(context.Background(), "", hostapi.TurnRequest{Prompt: "two", Owner: "bob", StartApp: true})
	if second.Queue == nil || second.Queue.Position != 2 {
		t.Fatalf("second = %+v", second.Queue)
	}
	// A message to a sleeping run goes before new runs.
	if err := f.Store.Put(&host.Run{ID: "old", Host: "a", State: host.StateIdle}); err != nil {
		t.Fatal(err)
	}
	msg, err := f.enqueue(&waiting{Run: "old", Host: "a", Prio: forPerson, Req: hostapi.TurnRequest{Prompt: "fix"}})
	if err != nil {
		t.Fatal(err)
	}
	_ = msg
	if q := f.Queued("old"); q == nil || q.Position != 1 || q.Of != 3 {
		t.Fatalf("message queued at %+v, want first of 3", q)
	}
	// A second message joins the first.
	if _, ok, _ := f.sendQueued("old", hostapi.TurnRequest{Prompt: "and this"}); !ok {
		t.Fatal("the second message did not join")
	}
	if w := f.waitingFor("old"); w.Req.Prompt != "fix\n\nand this" {
		t.Fatalf("prompt = %q", w.Req.Prompt)
	}
	// One for a new session does not: the waiting one was written for
	// the session there is.
	if _, ok, err := f.sendQueued("old", hostapi.TurnRequest{Prompt: "start over", NewSession: true}); ok || !errors.Is(err, ErrQueuedSession) {
		t.Fatalf("a message for a new session joined: %v, %v", ok, err)
	}
	// A new run's first message has no session to keep.
	if _, ok, err := f.sendQueued(second.ID, hostapi.TurnRequest{Prompt: "fresh", NewSession: true}); !ok || err != nil {
		t.Fatalf("a message for a new session did not join a new run: %v, %v", ok, err)
	}
	// A wake that a person waits for does not overtake them.
	_, _, err = f.admit(context.Background(), ask{run: "w", host: "a", prio: forPerson, ahead: func(h string) int { return f.aheadOf(h, forPerson) }})
	var full *FullError
	if !errors.As(err, &full) || full.Ahead != 1 {
		t.Fatalf("wake = %v, want full behind one", err)
	}

	h.end("a", "busy")
	f.drain()
	// The message fits, and so does the first new run; the second, with
	// its app, waits for room.
	if got := h.started(); len(got) != 2 || got[0] != "a/old" || got[1] != "a/"+first.ID {
		t.Fatalf("started %v", got)
	}
	if f.Queued("old") != nil || f.Queued(first.ID) != nil {
		t.Fatal("started turns still queued")
	}
	if q := f.Queued(second.ID); q == nil || q.Position != 1 || q.Of != 1 {
		t.Fatalf("second now %+v", q)
	}
	if run, _ := f.Store.Load(first.ID); run.State != host.StateRunning || run.Host != "a" {
		t.Fatalf("the started run's record = %+v", run)
	}

	// Cancelling a new run that waits removes it.
	if !f.unqueue(second.ID) {
		t.Fatal("nothing to cancel")
	}
	if _, err := f.Store.Load(second.ID); err == nil {
		t.Fatal("the cancelled run's record is still there")
	}
}

func TestTheQueueSurvivesARestart(t *testing.T) {
	f, h := roomFleet(t, map[string]float64{"a": 1})
	h.add("a", host.SandboxMemory{Run: "busy", Used: gb, Busy: true})
	run, _ := f.Start(context.Background(), "", hostapi.TurnRequest{Prompt: "one", Owner: "ann"})
	if run.Queue == nil {
		t.Fatal("not queued")
	}
	again := &Fleet{Store: f.Store, Dir: f.Dir, Ctx: f.Ctx, place: h, turn: f.turn}
	if q := again.Queued(run.ID); q == nil || q.Position != 1 {
		t.Fatalf("after a restart: %+v", q)
	}
	h.end("a", "busy")
	again.drain()
	if got := h.started(); len(got) != 1 {
		t.Fatalf("started %v", got)
	}
}

func TestAFailedStartIsReported(t *testing.T) {
	f, h := roomFleet(t, map[string]float64{"a": 1})
	h.add("a", host.SandboxMemory{Run: "busy", Used: gb, Busy: true})
	run, _ := f.Start(context.Background(), "", hostapi.TurnRequest{Prompt: "one", Owner: "ann"})
	f.turn = func(context.Context, string, string, hostapi.TurnRequest) (host.Run, error) {
		return host.Run{}, errors.New("the sandbox image is missing")
	}
	h.end("a", "busy")
	f.drain()
	q := f.Queued(run.ID)
	if q == nil || q.Error != "the sandbox image is missing" || q.Position != 0 {
		t.Fatalf("queue = %+v", q)
	}
	if r, _ := f.Store.Load(run.ID); r.State != host.StateFailed {
		t.Fatalf("state = %s", r.State)
	}
}
