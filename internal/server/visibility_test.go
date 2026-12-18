package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"factory/internal/auth"
	"factory/internal/host"
)

// visibilityEnv is a server with an admin (Ada) and two members (Bob, Cy),
// each with a run of their own that worked on the same pull request.
func visibilityEnv(t *testing.T) (e *env, keys map[string]string, runs map[string]string) {
	t.Helper()
	st, err := auth.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e = newEnv(t, func(s *Server) { s.Auth = &auth.Passkeys{Store: st} })
	keys = map[string]string{}
	runs = map[string]string{}
	for _, p := range []struct {
		name  string
		role  auth.Role
		run   string
		owner string // as it was typed: it matches without case
	}{
		{"Ada", auth.Admin, "20260101-000000-aaaaaa", "Ada"},
		{"Bob", auth.Member, "20260101-000000-bbbbbb", "bob"},
		{"Cy", auth.Member, "20260101-000000-cccccc", "Cy"},
	} {
		u, err := st.AddUser(auth.NewHandle(), p.name, p.role, auth.Passkey{ID: p.name})
		if err != nil {
			t.Fatal(err)
		}
		_, keys[p.name], _ = st.NewKey(u.ID, "script")
		runs[p.name] = p.run
		run := &host.Run{ID: p.run, Owner: p.owner, State: host.StateIdle,
			Repo: &host.Repo{Name: "octo/shop", Branch: "factory/x", PullRequest: &host.PullRequest{Number: 7}}}
		if err := e.central.Put(run); err != nil {
			t.Fatal(err)
		}
	}
	return e, keys, runs
}

func callAs(t *testing.T, e *env, key, method, path, body string) (int, string) {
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

func runIDs(t *testing.T, body string) []string {
	t.Helper()
	var list []host.Run
	if err := json.Unmarshal([]byte(body), &list); err != nil {
		t.Fatalf("not a list of runs: %s", body)
	}
	ids := []string{}
	for _, r := range list {
		ids = append(ids, r.ID)
	}
	slices.Sort(ids)
	return ids
}

func TestEveryoneIsShownTheirOwnRunsAndAdminsMayListAll(t *testing.T) {
	e, keys, runs := visibilityEnv(t)
	for _, c := range []struct {
		who, query string
		status     int
		want       []string
	}{
		{"Bob", "", 200, []string{runs["Bob"]}},
		{"Bob", "?scope=mine", 200, []string{runs["Bob"]}},
		{"Bob", "?scope=all", 403, nil},
		{"Ada", "", 200, []string{runs["Ada"]}},
		{"Ada", "?scope=all", 200, []string{runs["Ada"], runs["Bob"], runs["Cy"]}},
		{"Ada", "?scope=everyone", 400, nil},
	} {
		code, body := callAs(t, e, keys[c.who], "GET", "/api/runs"+c.query, "")
		if code != c.status {
			t.Errorf("%s: GET /api/runs%s = %d %s, want %d", c.who, c.query, code, body, c.status)
			continue
		}
		if c.want != nil && !slices.Equal(runIDs(t, body), c.want) {
			t.Errorf("%s: GET /api/runs%s = %v, want %v", c.who, c.query, runIDs(t, body), c.want)
		}
	}
}

func TestARunOneMayNotSeeAnswersAsIfItDidNotExist(t *testing.T) {
	e, keys, runs := visibilityEnv(t)
	cy := "/api/runs/" + runs["Cy"]
	for _, c := range []struct{ method, path, body string }{
		{"GET", cy, ""},
		{"GET", cy + "/events", ""},
		{"GET", cy + "/diff", ""},
		{"GET", cy + "/files", ""},
		{"GET", cy + "/links", ""},
		{"POST", cy + "/turns", `{"prompt":"hello"}`},
		{"POST", cy + "/cancel", ""},
		{"PATCH", cy, `{"keep":"default"}`},
		{"DELETE", cy, ""},
		{"GET", "/api/egress?run=" + runs["Cy"], ""},
	} {
		if code, body := callAs(t, e, keys["Bob"], c.method, c.path, c.body); code != 404 || !strings.Contains(body, "no such run") {
			t.Errorf("Bob: %s %s = %d %s, want 404", c.method, c.path, code, body)
		}
	}
	if code, body := callAs(t, e, keys["Bob"], "GET", "/api/runs/"+runs["Bob"], ""); code != 200 {
		t.Errorf("Bob's own run = %d %s", code, body)
	}
	if code, body := callAs(t, e, keys["Ada"], "GET", cy, ""); code != 200 {
		t.Errorf("an admin opening Cy's run = %d %s", code, body)
	}
	if _, err := e.central.Load(runs["Cy"]); err != nil {
		t.Fatalf("Cy's run is gone: %v", err)
	}
}

func TestLinksLeaveOutRunsOneMayNotSee(t *testing.T) {
	e, keys, runs := visibilityEnv(t)
	ref := "/api/links?ref=" + url.QueryEscape("issue:octo/shop#7")
	linked := func(who string) []string {
		t.Helper()
		code, body := callAs(t, e, keys[who], "GET", ref, "")
		if code != 200 {
			t.Fatalf("%s: %d %s", who, code, body)
		}
		var got RefRuns
		_ = json.Unmarshal([]byte(body), &got)
		ids := []string{}
		for _, l := range got.Runs {
			ids = append(ids, l.Ref.Run)
		}
		slices.Sort(ids)
		return ids
	}
	if got := linked("Bob"); !slices.Equal(got, []string{runs["Bob"]}) {
		t.Errorf("Bob sees %v linked", got)
	}
	if got := linked("Ada"); len(got) != 3 {
		t.Errorf("Ada sees %v linked", got)
	}
	code, body := callAs(t, e, keys["Bob"], "GET", "/api/runs/"+runs["Bob"]+"/links", "")
	if code != 200 || strings.Contains(body, runs["Cy"]) || strings.Contains(body, runs["Ada"]) {
		t.Errorf("Bob's run's links = %d %s", code, body)
	}
}

// mcpAs calls an MCP tool as the person with the key; it answers the
// tool's text and whether it failed.
func mcpAs(t *testing.T, e *env, key, name string, args map[string]any) (string, bool) {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": name, "arguments": args}})
	req, _ := http.NewRequest("POST", e.ts.URL+"/mcp", bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+key)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	_ = json.NewDecoder(res.Body).Decode(&out)
	if len(out.Result.Content) == 0 {
		t.Fatalf("%s: no content", name)
	}
	return out.Result.Content[0].Text, out.Result.IsError
}

func TestMCPShowsOnlyRunsOneMaySee(t *testing.T) {
	e, keys, runs := visibilityEnv(t)
	for _, name := range []string{"get_run", "wait_for_run"} {
		if text, failed := mcpAs(t, e, keys["Bob"], name, map[string]any{"run": runs["Cy"], "timeout": 1}); !failed || !strings.Contains(text, "no such run") {
			t.Errorf("Bob: %s of Cy's run = %q", name, text)
		}
	}
	if text, failed := mcpAs(t, e, keys["Bob"], "get_run", map[string]any{"run": runs["Bob"]}); failed || !strings.Contains(text, runs["Bob"]) {
		t.Errorf("Bob: get_run of his own run = %q", text)
	}
	if text, failed := mcpAs(t, e, keys["Bob"], "list_runs", nil); failed || !strings.Contains(text, runs["Bob"]) || strings.Contains(text, runs["Cy"]) {
		t.Errorf("Bob: list_runs = %q", text)
	}
	if _, failed := mcpAs(t, e, keys["Bob"], "list_runs", map[string]any{"all": true}); !failed {
		t.Error("Bob listed every run")
	}
	if text, failed := mcpAs(t, e, keys["Ada"], "list_runs", map[string]any{"all": true}); failed || !strings.Contains(text, runs["Cy"]) {
		t.Errorf("Ada: list_runs all = %q", text)
	}
}
