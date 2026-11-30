package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"factory/internal/auth"
	"factory/internal/host"
)

type started struct {
	code   int
	replay bool
	run    host.Run
	body   string
}

// startWithKey starts a run at base with an Idempotency-Key, as a ticket
// system does; bearer is an API key, or "" on a server without sign-in.
func startWithKey(t *testing.T, base, bearer, key, body string) started {
	t.Helper()
	req, _ := http.NewRequest("POST", base+"/api/runs", strings.NewReader(body))
	req.Header.Set("Idempotency-Key", key)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	out := started{code: res.StatusCode, replay: res.Header.Get("Idempotent-Replay") == "true", body: string(b)}
	_ = json.Unmarshal(b, &out.run)
	return out
}

func TestAnIdempotencyKeyStartsOneRun(t *testing.T) {
	e := newEnv(t)
	const body = `{"prompt":"Implement OP-37","owner":"ada","source":{"name":"Projects","ref":"OP-37"}}`

	first := startWithKey(t, e.ts.URL, "", "OP-37", body)
	if first.code != http.StatusAccepted || first.replay || first.run.ID == "" {
		t.Fatalf("first start = %d replay=%v %s", first.code, first.replay, first.body)
	}
	again := startWithKey(t, e.ts.URL, "", "OP-37", body)
	if again.code != http.StatusOK || !again.replay || again.run.ID != first.run.ID {
		t.Fatalf("repeat = %d replay=%v %s, want 200, the replay of %s", again.code, again.replay, again.body, first.run.ID)
	}
	if other := startWithKey(t, e.ts.URL, "", "OP-37", `{"prompt":"Something else","owner":"ada"}`); other.code != http.StatusUnprocessableEntity {
		t.Fatalf("same key, other request = %d %s, want 422", other.code, other.body)
	}

	// Calls that arrive together start one run.
	var wg sync.WaitGroup
	results := make([]started, 5)
	for i := range results {
		wg.Go(func() { results[i] = startWithKey(t, e.ts.URL, "", "OP-38", body) })
	}
	wg.Wait()
	fresh := 0
	for _, r := range results {
		if r.code == http.StatusAccepted {
			fresh++
		}
		if r.run.ID != results[0].run.ID || (r.code != http.StatusAccepted && !r.replay) {
			t.Fatalf("concurrent starts: %+v", results)
		}
	}
	if fresh != 1 {
		t.Fatalf("%d of the concurrent calls started a run, want 1", fresh)
	}

	// Another server on the same data directory, as after a restart, knows
	// the key.
	srv := &Server{Fleet: e.fleet, Store: e.central, Ctx: e.srv.Ctx, Config: e.srv.Config}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	if after := startWithKey(t, ts.URL, "", "OP-37", body); after.code != http.StatusOK || after.run.ID != first.run.ID {
		t.Fatalf("after a restart = %d %s, want the run %s", after.code, after.body, first.run.ID)
	}

	// The server stopped after it reserved the run, before the host had
	// it: the repeat starts it, with the same id.
	var rec keyRecord
	if b, err := readKey(e.srv.keyFile("ada", "OP-38")); err != nil || b == nil {
		t.Fatalf("no record for OP-38: %v", err)
	} else {
		rec = *b
	}
	rec.Run, rec.Created = host.NewRunID(), time.Now().UTC()
	if err := writeKey(e.srv.keyFile("ada", "OP-39"), rec); err != nil {
		t.Fatal(err)
	}
	if r := startWithKey(t, e.ts.URL, "", "OP-39", body); r.code != http.StatusAccepted || r.run.ID != rec.Run {
		t.Fatalf("after a crash = %d %s, want the reserved run %s started", r.code, r.body, rec.Run)
	}
	if r := startWithKey(t, e.ts.URL, "", "OP-39", body); r.code != http.StatusOK || r.run.ID != rec.Run {
		t.Fatalf("repeat after a crash = %d %s", r.code, r.body)
	}
	// Its host is away: the caller learns the run's id and tries later.
	rec.Run, rec.Host = host.NewRunID(), "h-away"
	if err := writeKey(e.srv.keyFile("ada", "OP-40"), rec); err != nil {
		t.Fatal(err)
	}
	if r := startWithKey(t, e.ts.URL, "", "OP-40", body); r.code != http.StatusServiceUnavailable || !strings.Contains(r.body, `"run":"`+rec.Run+`"`) {
		t.Fatalf("with the host away = %d %s, want 503 with the run's id", r.code, r.body)
	}

	// Deleting the run frees its key.
	e.waitFor(t, "the first run's turn ends", func() bool {
		run, err := e.central.Load(first.run.ID)
		return err == nil && run.State != host.StateRunning
	})
	if code, body := do(t, "DELETE", e.ts.URL+"/api/runs/"+first.run.ID, ""); code != http.StatusOK {
		t.Fatalf("delete = %d %s", code, body)
	}
	if r := startWithKey(t, e.ts.URL, "", "OP-37", body); r.code != http.StatusAccepted || r.run.ID == first.run.ID {
		t.Fatalf("the key after its run was deleted = %d %s, want a new run", r.code, r.body)
	}

	for key, path := range map[string]string{strings.Repeat("k", 201): "/api/runs", "OP-37": "/api/runs/" + first.run.ID + "/turns"} {
		req, _ := http.NewRequest("POST", e.ts.URL+path, strings.NewReader(body))
		req.Header.Set("Idempotency-Key", key)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusBadRequest {
			t.Errorf("POST %s with a key of %d characters = %d, want 400", path, len(key), res.StatusCode)
		}
	}
}

func TestIdempotencyKeysBelongToTheCaller(t *testing.T) {
	e := newEnv(t)
	st, err := auth.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ada, _ := st.AddUser(auth.NewHandle(), "Ada", auth.Admin, auth.Passkey{ID: "a"})
	bob, _ := st.AddUser(auth.NewHandle(), "Bob", auth.Member, auth.Passkey{ID: "b"})
	_, adaKey, _ := st.NewKey(ada.ID, "tickets")
	_, bobKey, _ := st.NewKey(bob.ID, "tickets")
	e.srv.Auth = &auth.Passkeys{Store: st}

	a := startWithKey(t, e.ts.URL, adaKey, "OP-37", `{"prompt":"hello"}`)
	b := startWithKey(t, e.ts.URL, bobKey, "OP-37", `{"prompt":"hello"}`)
	if a.code != http.StatusAccepted || b.code != http.StatusAccepted || a.run.ID == b.run.ID {
		t.Fatalf("Ada = %d %s, Bob = %d %s; want two runs", a.code, a.body, b.code, b.body)
	}
}

func TestMCPPassesTheIdempotencyKeyOn(t *testing.T) {
	e := newEnv(t)
	call := func() string {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{
			"name": "start_run", "arguments": map[string]any{"prompt": "hello", "idempotencyKey": "OP-37"}}})
		_, text := do(t, "POST", e.ts.URL+"/mcp", string(b))
		var out struct {
			Result struct {
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"result"`
		}
		if json.Unmarshal([]byte(text), &out) != nil || len(out.Result.Content) == 0 {
			t.Fatalf("start_run = %s", text)
		}
		return out.Result.Content[0].Text
	}
	first, second := call(), call()
	id := strings.TrimSuffix(strings.Fields(strings.TrimPrefix(first, "Started run "))[0], ".")
	if !strings.HasPrefix(first, "Started run ") || !strings.HasPrefix(second, "Run "+id+" was started before") {
		t.Fatalf("start_run twice: %q, then %q", first, second)
	}
}
