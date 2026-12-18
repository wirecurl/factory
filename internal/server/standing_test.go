package server

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"factory/internal/auth"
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

	actions, err := e.fleet.GC(context.Background(), false, nil)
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

func TestOnlyTheOwnerAndAdminsLetARunStand(t *testing.T) {
	e := newEnv(t)
	st, err := auth.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ada, _ := st.AddUser(auth.NewHandle(), "Ada", auth.Admin, auth.Passkey{ID: "a"})
	bob, _ := st.AddUser(auth.NewHandle(), "Bob", auth.Member, auth.Passkey{ID: "b"})
	cy, _ := st.AddUser(auth.NewHandle(), "Cy", auth.Member, auth.Passkey{ID: "c"})
	_, adaKey, _ := st.NewKey(ada.ID, "script")
	_, bobKey, _ := st.NewKey(bob.ID, "scheduler")
	_, cyKey, _ := st.NewKey(cy.ID, "script")
	e.srv.Auth = &auth.Passkeys{Store: st}
	const id = "20260101-000000-dddddd"
	if err := e.hostStore.Save(&host.Run{ID: id, Owner: "Bob", State: host.StateIdle, Keep: host.Duration(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	e.waitFor(t, "the run is mirrored", func() bool { _, err := e.central.Load(id); return err == nil })

	call := func(key, method, path, body string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest(method, e.ts.URL+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+key)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	for _, c := range []struct {
		key, method, path, body string
		want                    int
	}{
		{bobKey, "POST", "/api/runs", `{"prompt":"x","keep":"never"}`, http.StatusBadRequest},
		{bobKey, "POST", "/api/runs/" + id + "/turns", `{"prompt":"x","standing":true}`, http.StatusBadRequest},
		{bobKey, "PATCH", "/api/runs/" + id, `{"keep":"never"}`, http.StatusBadRequest},
		{cyKey, "PATCH", "/api/runs/" + id, `{"standing":true}`, http.StatusNotFound},
		{bobKey, "PATCH", "/api/runs/20260101-000000-000000", `{"standing":true}`, http.StatusNotFound},
	} {
		if code, res := call(c.key, c.method, c.path, c.body); code != c.want {
			t.Errorf("%s %s %s = %d %s, want %d", c.method, c.path, c.body, code, res, c.want)
		}
	}

	code, res := call(bobKey, "PATCH", "/api/runs/"+id, `{"standing":true,"keep":"never"}`)
	if code != http.StatusOK || !strings.Contains(res, `"standing":true`) || !strings.Contains(res, `"keep":"never"`) || strings.Contains(res, "expiresAt") {
		t.Fatalf("the owner: %d %s", code, res)
	}
	e.waitFor(t, "the switch in the log", func() bool {
		b, _ := os.ReadFile(e.central.EventsPath(id))
		return strings.Contains(string(b), `"type":"standing.changed","data":{"by":"Bob","standing":true}`)
	})
	// Standing, "never" alone is fine; an admin may end it, and the run
	// keeps its work as the host's default says from then on.
	if code, res := call(bobKey, "PATCH", "/api/runs/"+id, `{"keep":"never"}`); code != http.StatusOK {
		t.Fatalf("keep never on a standing run: %d %s", code, res)
	}
	e.waitFor(t, "the run stands on the server", func() bool { r, err := e.central.Load(id); return err == nil && r.Standing })
	// With a message, "never" is checked against the run as it stands.
	if code, res := call(bobKey, "POST", "/api/runs/"+id+"/turns", `{"prompt":"x","keep":"never"}`); code == http.StatusBadRequest {
		t.Fatalf("keep never with a message to a standing run: %d %s", code, res)
	}
	// Here no sandbox can start; the turn fails.
	e.waitFor(t, "the turn ends", func() bool { r, err := e.hostStore.Load(id); return err == nil && r.State == host.StateFailed })
	code, res = call(adaKey, "PATCH", "/api/runs/"+id, `{"standing":false}`)
	if code != http.StatusOK || strings.Contains(res, `"standing"`) || !strings.Contains(res, `"keep":"7d"`) || !strings.Contains(res, "expiresAt") {
		t.Fatalf("an admin: %d %s", code, res)
	}
	e.waitFor(t, "the second switch in the log", func() bool {
		b, _ := os.ReadFile(e.central.EventsPath(id))
		return strings.Contains(string(b), `"data":{"by":"Ada","standing":false}`)
	})
}
