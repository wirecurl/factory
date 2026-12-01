package server

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"factory/internal/event"
	"factory/internal/fleet"
	"factory/internal/host"
)

// fakeDockerCLI puts a docker command first on PATH that knows no
// containers or volumes and does whatever else it is asked.
func fakeDockerCLI(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// writeLog writes a run's event log on the host, one event per type.
func writeLog(t *testing.T, s host.Store, run string, types ...string) {
	t.Helper()
	var b []byte
	for i, typ := range types {
		e := event.New(typ, map[string]any{"turn": 1})
		e.Seq, e.Run = int64(i), run
		line, _ := json.Marshal(e)
		b = append(append(b, line...), '\n')
	}
	if err := os.MkdirAll(filepath.Dir(s.EventsPath(run)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.EventsPath(run), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// readLog returns a run's event log.
func readLog(t *testing.T, s host.Store, run string) []event.Event {
	t.Helper()
	b, err := os.ReadFile(s.EventsPath(run))
	if err != nil {
		t.Fatal(err)
	}
	var evs []event.Event
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var e event.Event
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("bad line %q: %v", line, err)
		}
		evs = append(evs, e)
	}
	return evs
}

// When cleanup finds a run whose sandbox vanished mid-turn, the turn's end
// reaches the central log, gapless, and is told to webhooks once.
func TestCleanupReachesTheCentralLogAndWebhooks(t *testing.T) {
	fakeDockerCLI(t)
	var mu sync.Mutex
	var told []event.Event
	e := newEnvWith(t, func(f *fleet.Fleet) {
		f.OnEvent = func(ev event.Event) {
			mu.Lock()
			told = append(told, ev)
			mu.Unlock()
		}
	})
	run := &host.Run{ID: "20260101-000000-abcdef", Owner: "Ada", State: host.StateRunning, Container: "gone", Turns: 1,
		Keep: host.Duration(time.Hour)}
	writeLog(t, e.hostStore, run.ID, event.RunCreated, event.TurnStarted)
	if err := e.hostStore.Save(run); err != nil {
		t.Fatal(err)
	}
	e.waitFor(t, "the run is mirrored", func() bool { return e.central.EventCount(run.ID) == 2 })

	if status, text := do(t, "POST", e.ts.URL+"/api/gc", ""); status != 200 || !strings.Contains(text, "mark interrupted") {
		t.Fatalf("gc: %d %s", status, text)
	}
	e.waitFor(t, "the interruption is mirrored", func() bool {
		r, err := e.central.Load(run.ID)
		return err == nil && r.State == host.StateInterrupted && e.central.EventCount(run.ID) == 4
	})
	evs := readLog(t, e.central, run.ID)
	for i, ev := range evs {
		if ev.Seq != int64(i) {
			t.Fatalf("central event %d has seq %d", i, ev.Seq)
		}
	}
	if evs[2].Type != event.TurnFailed || evs[3].Type != event.SandboxStopped {
		t.Fatalf("central log ends with %s, %s", evs[2].Type, evs[3].Type)
	}
	e.waitFor(t, "the events are told", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(told) == 4
	})
	mu.Lock()
	defer mu.Unlock()
	var seqs []int64
	for _, ev := range told {
		seqs = append(seqs, ev.Seq)
	}
	if !slices.Equal(seqs, []int64{0, 1, 2, 3}) || told[2].Type != event.TurnFailed {
		t.Fatalf("told %v", seqs)
	}
}

// centralRun puts a run and its log straight into the server's store; the
// lines are written as they are.
func centralRun(t *testing.T, e *env, id string, lines ...string) {
	t.Helper()
	if err := e.central.Put(&host.Run{ID: id, Owner: "Ada", State: host.StateIdle}); err != nil {
		t.Fatal(err)
	}
	if len(lines) == 0 {
		return
	}
	if err := os.WriteFile(e.central.EventsPath(id), []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func eventLine(id string, seq int64, typ string) string {
	e := event.New(typ, map[string]string{"text": "x"})
	e.Seq, e.Run = seq, id
	b, _ := json.Marshal(e)
	return string(b)
}

type page struct {
	Events  []event.Event `json:"events"`
	LastSeq int64         `json:"lastSeq"`
	Next    *int64        `json:"next"`
}

func getPage(t *testing.T, url string) page {
	t.Helper()
	status, text := do(t, "GET", url, "")
	if status != 200 {
		t.Fatalf("GET %s = %d %s", url, status, text)
	}
	var p page
	if err := json.Unmarshal([]byte(text), &p); err != nil {
		t.Fatalf("GET %s: %v: %s", url, err, text)
	}
	return p
}

func seqsOf(evs []event.Event) []int64 {
	out := []int64{}
	for _, e := range evs {
		out = append(out, e.Seq)
	}
	return out
}

// A receiver reads the log to its current end, a page at a time, and
// knows when it has all of it.
func TestEventsCanBeReadToTheEnd(t *testing.T) {
	e := newEnv(t)
	id := "20260101-000000-abcdef"
	var lines []string
	for i := range 5 {
		lines = append(lines, eventLine(id, int64(i), event.MessageDelta))
	}
	centralRun(t, e, id, lines...)
	base := e.ts.URL + "/api/runs/" + id + "/events?follow=false"

	all := getPage(t, base)
	if !slices.Equal(seqsOf(all.Events), []int64{0, 1, 2, 3, 4}) || all.LastSeq != 4 || all.Next != nil {
		t.Fatalf("whole log = %v, lastSeq %d, next %v", seqsOf(all.Events), all.LastSeq, all.Next)
	}
	p := getPage(t, base+"&after=1&limit=2")
	if !slices.Equal(seqsOf(p.Events), []int64{2, 3}) || p.LastSeq != 4 || p.Next == nil || *p.Next != 3 {
		t.Fatalf("page after 1 = %v, lastSeq %d, next %v", seqsOf(p.Events), p.LastSeq, p.Next)
	}
	p = getPage(t, base+"&after="+strconv.FormatInt(*p.Next, 10)+"&limit=2")
	if !slices.Equal(seqsOf(p.Events), []int64{4}) || p.Next != nil {
		t.Fatalf("last page = %v, next %v", seqsOf(p.Events), p.Next)
	}
	// Last-Event-ID works as after, as for the stream.
	req, _ := http.NewRequest("GET", base, nil)
	req.Header.Set("Last-Event-ID", "3")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var byHeader page
	_ = json.NewDecoder(res.Body).Decode(&byHeader)
	res.Body.Close()
	if !slices.Equal(seqsOf(byHeader.Events), []int64{4}) {
		t.Fatalf("after Last-Event-ID 3 = %v", seqsOf(byHeader.Events))
	}
	if p := getPage(t, base+"&after=4"); len(p.Events) != 0 || p.LastSeq != 4 || p.Next != nil {
		t.Fatalf("a caught-up reader got %+v", p)
	}

	// The run says how far its log goes.
	status, text := do(t, "GET", e.ts.URL+"/api/runs/"+id, "")
	if status != 200 || !strings.Contains(text, `"lastSeq":4`) || !strings.Contains(text, `"owner":"Ada"`) {
		t.Fatalf("GET run = %d %s", status, text)
	}

	empty := "20260101-000000-000000"
	centralRun(t, e, empty)
	if p := getPage(t, e.ts.URL+"/api/runs/"+empty+"/events?follow=false"); len(p.Events) != 0 || p.LastSeq != -1 || p.Next != nil {
		t.Fatalf("a run without events = %+v", p)
	}
	if _, text := do(t, "GET", e.ts.URL+"/api/runs/"+empty, ""); !strings.Contains(text, `"lastSeq":-1`) {
		t.Fatalf("GET run without events = %s", text)
	}

	for _, bad := range []string{"&limit=0", "&limit=x", "&limit=10001"} {
		if status, _ := do(t, "GET", base+bad, ""); status != 400 {
			t.Errorf("%s = %d, want 400", bad, status)
		}
	}
	if status, _ := do(t, "GET", e.ts.URL+"/api/runs/"+id+"/events?follow=maybe", ""); status != 400 {
		t.Errorf("follow=maybe = %d, want 400", status)
	}
}

// A line that cannot be read keeps its seq: page and stream both say so
// in its place instead of skipping it.
func TestAnUnreadableLineIsNotHidden(t *testing.T) {
	e := newEnv(t)
	id := "20260101-000000-abcdef"
	centralRun(t, e, id,
		eventLine(id, 0, event.RunCreated),
		`{"seq":1,"type":"agent.mess`,
		eventLine(id, 7, event.MessageDelta),
		eventLine(id, 3, event.TurnCompleted))

	p := getPage(t, e.ts.URL+"/api/runs/"+id+"/events?follow=false")
	if !slices.Equal(seqsOf(p.Events), []int64{0, 1, 2, 3}) || p.LastSeq != 3 {
		t.Fatalf("page = %v, lastSeq %d", seqsOf(p.Events), p.LastSeq)
	}
	for _, i := range []int{1, 2} {
		if p.Events[i].Type != event.LogUnreadable || p.Events[i].Run != id {
			t.Errorf("event %d = %+v", i, p.Events[i])
		}
	}
	if p.Events[3].Type != event.TurnCompleted {
		t.Errorf("the line after the gap = %+v", p.Events[3])
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", e.ts.URL+"/api/runs/"+id+"/events", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var ids, types []string
	sc := bufio.NewScanner(res.Body)
	for len(ids) < 4 && sc.Scan() {
		line := sc.Text()
		if v, ok := strings.CutPrefix(line, "id: "); ok {
			ids = append(ids, v)
		}
		if v, ok := strings.CutPrefix(line, "data: "); ok {
			var ev event.Event
			_ = json.Unmarshal([]byte(v), &ev)
			types = append(types, ev.Type)
		}
	}
	if !slices.Equal(ids, []string{"0", "1", "2", "3"}) || types[1] != event.LogUnreadable || types[2] != event.LogUnreadable {
		t.Fatalf("stream ids %v, types %v", ids, types)
	}
}
