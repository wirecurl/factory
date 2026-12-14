package server

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"factory/internal/event"
	"factory/internal/host"
)

// logLines writes events of the given types, numbered from first and
// stamped at, to path.
func logLines(t *testing.T, path string, first int64, at time.Time, types ...string) {
	t.Helper()
	var b strings.Builder
	for i, typ := range types {
		line, _ := json.Marshal(event.Event{Seq: first + int64(i), Time: at, Run: filepath.Base(filepath.Dir(path)), Type: typ})
		b.Write(append(line, '\n'))
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}

func seqs(path string) []int64 {
	b, _ := os.ReadFile(path)
	var out []int64
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var e event.Event
		if json.Unmarshal([]byte(line), &e) == nil {
			out = append(out, e.Seq)
		}
	}
	return out
}

func TestAStandingRunsLogIsPrunedOnHostAndServerAndTheMirrorGoesOn(t *testing.T) {
	e := newEnv(t)
	const id = "20260101-000000-abcdef"
	old := time.Now().Add(-40 * 24 * time.Hour)
	if err := e.hostStore.Save(&host.Run{ID: id, Owner: "ada", State: host.StateIdle, Standing: true}); err != nil {
		t.Fatal(err)
	}
	logLines(t, e.hostStore.EventsPath(id), 0, old, event.RunCreated, event.TurnStarted, event.TurnCompleted, event.TurnStarted, event.TurnCompleted)
	e.hostStore.Save(&host.Run{ID: id, Owner: "ada", State: host.StateIdle, Standing: true}) // tells the sync
	e.waitFor(t, "the log on the server", func() bool { return len(seqs(e.central.EventsPath(id))) == 5 })

	actions, err := e.fleet.GC(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	pruned := 0
	for _, a := range actions {
		if a.Kind == "events" && a.Run == id && a.Error == "" {
			pruned++
		}
	}
	if pruned != 2 {
		t.Fatalf("actions = %+v", actions)
	}
	for _, path := range []string{e.hostStore.EventsPath(id), e.central.EventsPath(id)} {
		if got := seqs(path); len(got) != 2 || got[0] != 3 {
			t.Fatalf("%s kept %v", path, got)
		}
	}

	// The host's next event reaches the server through the new file.
	if err := e.fleet.Note(context.Background(), id, event.New(event.GitHubTokenRenewed, map[string]string{"kind": "installation"})); err != nil {
		t.Fatal(err)
	}
	e.waitFor(t, "the next event on the server", func() bool {
		got := seqs(e.central.EventsPath(id))
		return len(got) == 3 && got[2] == 5
	})
}

func TestAServerThatMissedDroppedEventsTakesTheRestMarked(t *testing.T) {
	e := newEnv(t)
	const id = "20260101-000000-bbbbbb"
	// The host dropped events 0 to 6 before the server saw them.
	logLines(t, e.hostStore.EventsPath(id), 7, time.Now(), event.TurnStarted, event.TurnCompleted)
	if err := e.hostStore.Save(&host.Run{ID: id, Owner: "ada", State: host.StateIdle, Standing: true}); err != nil {
		t.Fatal(err)
	}
	e.waitFor(t, "the log on the server", func() bool { return len(seqs(e.central.EventsPath(id))) == 2 })
	b, _ := os.ReadFile(e.central.EventsPath(id))
	first, _, _ := strings.Cut(string(b), "\n")
	if !strings.Contains(first, `"seq":7`) || !strings.Contains(first, `"truncated":true`) || strings.Count(string(b), "truncated") != 1 {
		t.Fatalf("server log =\n%s", b)
	}
}

// stream reads a run's events from the server, as id and data lines.
func stream(t *testing.T, ctx context.Context, url, last string) <-chan [2]string {
	t.Helper()
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	if last != "" {
		req.Header.Set("Last-Event-ID", last)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	out := make(chan [2]string, 16)
	go func() {
		defer res.Body.Close()
		sc := bufio.NewScanner(res.Body)
		var id string
		for sc.Scan() {
			if v, ok := strings.CutPrefix(sc.Text(), "id: "); ok {
				id = v
			}
			if v, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				out <- [2]string{id, v}
			}
		}
		close(out)
	}()
	return out
}

func TestAReaderOfDroppedEventsIsToldAndFollowsTheNewLog(t *testing.T) {
	ts, store := newTestServer(t)
	const id = "20260101-000000-cccccc"
	if err := store.Save(&host.Run{ID: id, State: host.StateIdle, Standing: true}); err != nil {
		t.Fatal(err)
	}
	path := store.EventsPath(id)
	logLines(t, path, 0, time.Now().Add(-40*24*time.Hour), event.TurnStarted, event.TurnCompleted)
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	for i, typ := range []string{event.TurnStarted, event.TurnCompleted} {
		line, _ := json.Marshal(event.Event{Seq: int64(2 + i), Time: time.Now(), Run: id, Type: typ})
		f.Write(append(line, '\n'))
	}
	f.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	next := func(ch <-chan [2]string) [2]string {
		t.Helper()
		select {
		case v := <-ch:
			return v
		case <-ctx.Done():
			t.Fatal("no event arrived")
			return [2]string{}
		}
	}
	// A follower from the start, before anything is dropped.
	live := stream(t, ctx, ts.URL+"/api/runs/"+id+"/events", "")
	for range 4 {
		if v := next(live); strings.Contains(v[1], "truncated") {
			t.Fatalf("nothing was dropped yet: %v", v)
		}
	}
	if n, err := host.PruneEvents(path, time.Now().Add(-30*24*time.Hour), false); err != nil || n != 2 {
		t.Fatalf("prune = %d, %v", n, err)
	}
	f, _ = os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	line, _ := json.Marshal(event.Event{Seq: 4, Time: time.Now(), Run: id, Type: event.MessageDelta})
	f.Write(append(line, '\n'))
	f.Close()
	if v := next(live); v[0] != "4" || strings.Contains(v[1], "truncated") {
		t.Fatalf("the follower got %v after the log was pruned", v)
	}

	// Reading from a dropped position starts at the oldest kept, and says so
	// once.
	for _, last := range []string{"", "0"} {
		from := stream(t, ctx, ts.URL+"/api/runs/"+id+"/events", last)
		first, second := next(from), next(from)
		if first[0] != "2" || !strings.HasPrefix(first[1], `{"truncated":true,"seq":2,`) || strings.Contains(second[1], "truncated") {
			t.Fatalf("after %q: %v then %v", last, first, second)
		}
	}
	// From a kept position nothing is said.
	if v := next(stream(t, ctx, ts.URL+"/api/runs/"+id+"/events", "2")); v[0] != "3" || strings.Contains(v[1], "truncated") {
		t.Fatalf("from a kept position: %v", v)
	}
}
