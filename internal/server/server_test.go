package server

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"factory/internal/fleet"
	"factory/internal/host"
	"factory/internal/hostapi"
	"factory/internal/link"
)

// env is a server with one host behind a real link connection.
type env struct {
	ts        *httptest.Server
	central   host.Store
	hostStore host.Store
	fleet     *fleet.Fleet
	srv       *Server
}

// newEnv starts the env; with sets up the server before it serves.
func newEnv(t *testing.T, with ...func(*Server)) *env {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	central := host.Store{Dir: t.TempDir()}
	fl, err := fleet.Open(ctx, central, filepath.Join(t.TempDir(), "fleet"))
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go fl.Hub.Serve(ln)

	h := &hostapi.Host{Ctx: ctx, Name: "test"}
	hostStore := host.Store{Dir: t.TempDir(), Changed: h.Changed}
	h.Store = hostStore
	h.Manager = &host.Manager{Store: hostStore, Settings: hostStore.LoadSettings}
	id, err := fl.AddLocal("test", ln.Addr().String(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	go (&link.Dialer{ID: id, Handler: h.Handler()}).Run(ctx)

	srv := &Server{Fleet: fl, Store: central, Ctx: ctx,
		Config: LoadConfig(filepath.Join(t.TempDir(), "server.json"), Config{LinkPublic: ln.Addr().String(), PreviewScheme: "http"})}
	for _, f := range with {
		f(srv)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		ts.Close()
		ln.Close()
		cancel()
		// Closing connections writes the host list; let that finish before
		// the directories go.
		fl.Hub.Disconnect("local")
		for i := 0; i < 200 && len(fl.Hub.Status()) > 0; i++ {
			time.Sleep(10 * time.Millisecond)
		}
		time.Sleep(50 * time.Millisecond)
	})
	e := &env{ts: ts, central: central, hostStore: hostStore, fleet: fl, srv: srv}
	e.waitFor(t, "the host is mirrored", func() bool {
		hs := fl.Hosts()
		return len(hs) == 1 && hs[0].Sync.State == "live"
	})
	return e
}

func (e *env) waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting until %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// stored puts an idle run of Ada's into the server's records only, for
// requests that are answered before they reach a host.
func (e *env) stored(t *testing.T, id string) {
	t.Helper()
	if err := e.central.Put(&host.Run{ID: id, Owner: "ada", State: host.StateIdle}); err != nil {
		t.Fatal(err)
	}
}

func newTestServer(t *testing.T) (*httptest.Server, host.Store) {
	e := newEnv(t)
	return e.ts, e.central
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
	e := newEnv(t)
	ts := e.ts
	id := "20261120-000000-abcdef"
	// The run lives on the host; the server learns of it through the link.
	if err := e.hostStore.Save(&host.Run{ID: id, Owner: "ada", State: host.StateIdle}); err != nil {
		t.Fatal(err)
	}
	e.waitFor(t, "the run is mirrored", func() bool {
		r, err := e.central.Load(id)
		return err == nil && r.Host == "local"
	})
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
	// The change reaches the server's copy of the run.
	e.waitFor(t, "the option is mirrored", func() bool {
		_, body := do(t, "GET", ts.URL+"/api/runs/"+id, "")
		return strings.Contains(body, `"config":{"model":"opus"}`)
	})

	// Without its host, the run says where its work state is.
	e.fleet.Hub.Disconnect("local")
	if code, body := do(t, "POST", ts.URL+"/api/runs/"+id+"/cancel", ""); code != 503 && !strings.Contains(body, "not connected") {
		t.Errorf("cancel while the host is away = %d %s", code, body)
	}
}

func TestHostsAreVisibleAndJoinable(t *testing.T) {
	e := newEnv(t)
	e.waitFor(t, "a ping was measured", func() bool {
		_, body := do(t, "GET", e.ts.URL+"/api/hosts", "")
		return strings.Contains(body, `"connected":true`) && strings.Contains(body, `"kind":"data"`) && !strings.Contains(body, `"lastPing":"0001`)
	})
	code, body := do(t, "POST", e.ts.URL+"/api/hosts/tokens", `{"name":"box 2"}`)
	if code != 201 || !strings.Contains(body, "factory host install --server") || !strings.Contains(body, "sha256sum -c") {
		t.Fatalf("new token = %d %s", code, body)
	}
	var tok struct {
		Command string `json:"command"`
	}
	_ = json.Unmarshal([]byte(body), &tok)
	fields := strings.Fields(tok.Command)
	flag := func(name string) string {
		for i, f := range fields {
			if f == name && i+1 < len(fields) {
				return fields[i+1]
			}
		}
		return ""
	}
	dir := t.TempDir()
	id, err := link.Join(context.Background(), flag("--server"), flag("--fingerprint"), flag("--token"), "box 2", dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := link.Join(context.Background(), flag("--server"), flag("--fingerprint"), flag("--token"), "again", t.TempDir()); err == nil {
		t.Fatal("a join token worked twice")
	}
	if code, body := do(t, "DELETE", e.ts.URL+"/api/hosts/"+id.HostID, ""); code != 204 {
		t.Fatalf("remove = %d %s", code, body)
	}
	if code, _ := do(t, "DELETE", e.ts.URL+"/api/hosts/local", ""); code != 409 {
		t.Fatal("the server's own host could be removed")
	}
	_, body = do(t, "GET", e.ts.URL+"/api/hosts/log", "")
	for _, want := range []string{"joined", "removed", "connected"} {
		if !strings.Contains(body, want) {
			t.Errorf("log lacks %q: %s", want, body)
		}
	}
}

func TestRunServicesAndWakeOnVisitAreValidated(t *testing.T) {
	e := newEnv(t)
	e.stored(t, "20260101-000000-abcdef")
	run := e.ts.URL + "/api/runs/20260101-000000-abcdef"
	for body, mention := range map[string]string{
		`{"services":[{"port":0,"command":"x"}]}`:                                "services",
		`{"services":[{"port":3000,"command":""}]}`:                              "services",
		`{"services":[{"port":3000,"command":"a"},{"port":3000,"command":"b"}]}`: "services",
		`{"services":[{"port":3000,"command":"a","dir":"relative"}]}`:            "services",
		`{"wakeOnVisit":"sometimes"}`:                                            "wakeOnVisit",
		`{"wakeOnVisit":1}`:                                                      "wakeOnVisit",
	} {
		if code, res := do(t, "PATCH", run, body); code != 400 || !strings.Contains(res, mention) {
			t.Errorf("PATCH %s = %d %s, want 400 mentioning %s", body, code, res, mention)
		}
	}
}

func TestWakingThroughAPreviewAddress(t *testing.T) {
	e := newEnv(t)
	ts := e.ts
	e.stored(t, "20260101-000000-abcdef")
	if code, _ := do(t, "POST", ts.URL+"/api/previews/"+testKey+"/0/wake", ""); code != 400 {
		t.Errorf("port 0 = %d, want 400", code)
	}
	if code, _ := do(t, "POST", ts.URL+"/api/previews/"+testKey+"/3000/wake", ""); code != 404 {
		t.Errorf("unknown key = %d, want 404", code)
	}
	if code, _ := do(t, "POST", ts.URL+"/api/runs/20260101-000000-abcdef/sandbox", "not json"); code != 400 {
		t.Errorf("wake with a broken body = %d, want 400", code)
	}
}

func TestDecideAppChecksTheAnswer(t *testing.T) {
	e := newEnv(t)
	ts := e.ts
	if code, _ := do(t, "POST", ts.URL+"/api/runs/20260101-000000-abcdef/app", `{"decision":"setup"}`); code != 404 {
		t.Errorf("answer for an unknown run = %d, want 404", code)
	}
	e.stored(t, "20260101-000000-abcdef")
	if code, _ := do(t, "POST", ts.URL+"/api/runs/20260101-000000-abcdef/app", "not json"); code != 400 {
		t.Errorf("broken body = %d, want 400", code)
	}
}

func TestAppQuietIsKeptPerRepository(t *testing.T) {
	e := newEnv(t)
	if err := e.srv.setAppQuiet("Acme/Shop", true); err != nil {
		t.Fatal(err)
	}
	if !e.srv.Config.Get().AppQuiet["acme/shop"] {
		t.Fatal("the repository still asks")
	}
	if err := e.srv.setAppQuiet("acme/shop", false); err != nil {
		t.Fatal(err)
	}
	if len(e.srv.Config.Get().AppQuiet) != 0 {
		t.Fatalf("after asking again: %v", e.srv.Config.Get().AppQuiet)
	}
}
