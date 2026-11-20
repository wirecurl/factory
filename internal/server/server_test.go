package server

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"factory/internal/host"
)

func newTestServer(t *testing.T) (*httptest.Server, host.Store) {
	t.Helper()
	store := host.Store{Dir: t.TempDir()}
	ctx, cancel := context.WithCancel(context.Background())
	srv := &Server{Manager: &host.Manager{Store: store, Settings: store.LoadSettings}, Store: store, Ctx: ctx}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() { cancel(); ts.Close() })
	return ts, store
}

func do(t *testing.T, method, url, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var sb strings.Builder
	sc := bufio.NewScanner(res.Body)
	for sc.Scan() {
		sb.WriteString(sc.Text())
	}
	return res.StatusCode, sb.String()
}

func TestSettingsEndpoint(t *testing.T) {
	ts, store := newTestServer(t)

	code, body := do(t, "GET", ts.URL+"/api/settings", "")
	if code != 200 || !strings.Contains(body, `"idleTimeout":"15m"`) {
		t.Fatalf("GET settings = %d %s", code, body)
	}

	// A partial update changes only what it names.
	code, body = do(t, "PUT", ts.URL+"/api/settings", `{"idleTimeout":"0s"}`)
	if code != 200 || !strings.Contains(body, `"idleTimeout":"0s"`) || !strings.Contains(body, `"keep":"7d"`) {
		t.Fatalf("PUT settings = %d %s", code, body)
	}
	if store.LoadSettings().IdleTimeout != 0 {
		t.Fatal("the change was not stored")
	}

	for _, bad := range []string{`{"idleTimeout":"soon"}`, `{"keep":"0s"}`, `{"maxLifetime":"never"}`, `not json`} {
		if code, body := do(t, "PUT", ts.URL+"/api/settings", bad); code != 400 || !strings.Contains(body, "error") {
			t.Errorf("PUT %s = %d %s, want 400", bad, code, body)
		}
	}
	if store.LoadSettings().IdleTimeout != 0 {
		t.Fatal("a rejected update changed the settings")
	}
}

func TestStartingARunIsValidated(t *testing.T) {
	ts, _ := newTestServer(t)
	cases := map[string]string{
		`{"prompt":"x"}`:  "owner",
		`{"owner":"ada"}`: "prompt",
		`{"prompt":"x","owner":"ada","idleTimeout":"?"}`: "idleTimeout",
		`{"prompt":"x","owner":"ada","keep":"?"}`:        "keep",
	}
	for body, mention := range cases {
		code, res := do(t, "POST", ts.URL+"/api/runs", body)
		if code != 400 || !strings.Contains(res, mention) {
			t.Errorf("POST %s = %d %s, want 400 mentioning %q", body, code, res, mention)
		}
	}
}

func TestRunIDsAreChecked(t *testing.T) {
	ts, _ := newTestServer(t)
	for _, req := range [][2]string{
		{"GET", "/api/runs/..%2F..%2Fetc/events"},
		{"POST", "/api/runs/UPPER/turns"},
		{"DELETE", "/api/runs/a.b"},
		{"PATCH", "/api/runs/a.b"},
	} {
		if code, _ := do(t, req[0], ts.URL+req[1], `{"prompt":"x"}`); code != 400 {
			t.Errorf("%s %s = %d, want 400", req[0], req[1], code)
		}
	}
	if code, _ := do(t, "GET", ts.URL+"/api/runs/20260101-000000-abcdef/events", ""); code != 404 {
		t.Errorf("events of an unknown run = %d, want 404", code)
	}
}

func TestListRunsIsAnEmptyArrayNotNull(t *testing.T) {
	ts, _ := newTestServer(t)
	if code, body := do(t, "GET", ts.URL+"/api/runs", ""); code != 200 || body != "[]" {
		t.Fatalf("GET runs = %d %q", code, body)
	}
}

func TestWebInterfaceIsServed(t *testing.T) {
	old := uiFS
	t.Cleanup(func() { uiFS = old })
	uiFS = fstest.MapFS{
		"index.html":    {Data: []byte("<title>Factory</title>")},
		"assets/app.js": {Data: []byte("console.log(1)")},
	}
	ts, _ := newTestServer(t)
	for _, p := range []string{"/", "/runs/20261120-000000-abcdef"} {
		if code, body := do(t, "GET", ts.URL+p, ""); code != 200 || !strings.Contains(body, "<title>Factory</title>") {
			t.Errorf("GET %s = %d %q, want the app", p, code, body)
		}
	}
	res, err := http.Get(ts.URL + "/assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(res.Header.Get("Cache-Control"), "immutable") {
		t.Errorf("asset = %d, cache %q", res.StatusCode, res.Header.Get("Cache-Control"))
	}
	if code, body := do(t, "GET", ts.URL+"/api/nope", ""); code != 404 || !strings.Contains(body, "error") {
		t.Errorf("unknown API path = %d %q, want a JSON 404", code, body)
	}

	uiFS = fstest.MapFS{}
	if code, body := do(t, "GET", ts.URL+"/", ""); code != 404 || !strings.Contains(body, "make ui") {
		t.Errorf("without a build = %d %q", code, body)
	}
}

// TestEventStreamResumesAndFollows checks the property callers rely on: a
// client that reconnects with the last sequence it saw receives exactly the
// events after it, including ones written later.
func TestEventStreamResumesAndFollows(t *testing.T) {
	ts, store := newTestServer(t)
	const id = "20260101-000000-abcdef"
	if err := store.Save(&host.Run{ID: id, State: host.StateIdle}); err != nil {
		t.Fatal(err)
	}
	path := store.EventsPath(id)
	line := func(seq int) string {
		b, _ := json.Marshal(map[string]any{"seq": seq, "type": "agent.message.delta"})
		return string(b) + "\n"
	}
	if err := os.WriteFile(path, []byte(line(0)+line(1)+line(2)), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", ts.URL+"/api/runs/"+id+"/events", nil)
	req.Header.Set("Last-Event-ID", "0")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if ct := res.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type = %q", ct)
	}

	ids := make(chan string, 8)
	go func() {
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			if v, ok := strings.CutPrefix(sc.Text(), "id: "); ok {
				ids <- v
			}
		}
		close(ids)
	}()
	next := func() string {
		select {
		case v := <-ids:
			return v
		case <-ctx.Done():
			t.Fatal("no event arrived")
			return ""
		}
	}
	if a, b := next(), next(); a != "1" || b != "2" {
		t.Fatalf("resumed stream began with %s, %s; want 1, 2", a, b)
	}

	// An event appended later reaches the open stream, even when it is
	// written in two pieces.
	f, err := os.OpenFile(filepath.Clean(path), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	late := line(3)
	_, _ = f.WriteString(late[:10])
	time.Sleep(250 * time.Millisecond)
	_, _ = f.WriteString(late[10:])
	if got := next(); got != "3" {
		t.Fatalf("followed stream delivered %s, want 3", got)
	}
}

func TestRunControlsAnswerClearly(t *testing.T) {
	ts, store := newTestServer(t)
	id := "20261120-000000-abcdef"
	if err := store.Save(&host.Run{ID: id, Owner: "ada", State: host.StateIdle}); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		method, path, body string
		code               int
		mention            string
	}{
		{"POST", "/api/runs/" + id + "/cancel", "", 409, "no turn in progress"},
		{"POST", "/api/runs/" + id + "/requests/r1", `{"optionId":"yes"}`, 404, "no open request"},
		{"POST", "/api/runs/" + id + "/requests/r1", `nope`, 400, "JSON"},
		{"PUT", "/api/runs/" + id + "/config", `{}`, 400, "option ids"},
		{"PUT", "/api/runs/" + id + "/config", `{"model":"opus"}`, 200, `"model":"opus"`},
		{"GET", "/api/runs/" + id, "", 200, `"config":{"model":"opus"}`},
		{"GET", "/api/runs/20261120-000000-ffffff", "", 404, "no such run"},
		{"GET", "/api/runs/20261120-000000-ffffff/files", "", 404, "no such run"},
		{"GET", "/api/runs/" + id + "/files/-rf", "", 400, "invalid path"},
		{"GET", "/api/agent", "", 200, `"options":[]`},
	}
	for _, c := range cases {
		code, body := do(t, c.method, ts.URL+c.path, c.body)
		if code != c.code || !strings.Contains(body, c.mention) {
			t.Errorf("%s %s = %d %s, want %d mentioning %q", c.method, c.path, code, body, c.code, c.mention)
		}
	}
}
