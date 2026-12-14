package host_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"factory/internal/egress"
	"factory/internal/host"
)

func TestAnAgentUsesItsRunsMCPServersWithoutSeeingTheirSecrets(t *testing.T) {
	f := newFactory(t)
	noted := filepath.Join(t.TempDir(), "sessions")
	t.Setenv("FAKE_RUNNER_MCP", noted)

	b := f.call(t, "POST", "/api/runs", `{"prompt":"use the MCP servers","owner":"ada","mcp":[
		{"name":"workbench","url":"https://wb.example.com/mcp","headers":{"Authorization":"Bearer `+secret+`"}},
		{"name":"refuser","url":"https://refuse.example.com/mcp","headers":{"Authorization":"Bearer `+secret+`"}},
		{"name":"down","url":"https://down.example.com/mcp"}]}`, http.StatusAccepted)
	var run host.Run
	json.Unmarshal(b, &run)

	said := f.said(t, run.ID, 1)
	for _, want := range []string{
		`workbench 200 data: {"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"found 3"}]}}`,
		"refuser 403 Factory: the MCP server refuser refused this run's credentials (HTTP 401).",
		"down 502 Factory: the MCP server down cannot be reached",
	} {
		if !strings.Contains(said, want) {
			t.Errorf("the agent did not get %q:\n%s", want, said)
		}
	}
	first := <-f.upstream
	if first.Host != "wb.example.com" || first.URL.Path != "/mcp" || first.Header.Get("Authorization") != "Bearer "+secret {
		t.Fatalf("the upstream got %s %s with %q", first.Host, first.URL.Path, first.Header.Get("Authorization"))
	}

	// The tools run without asking: the kit the sandbox mounts allows them.
	kit, err := os.ReadFile(filepath.Join(f.host.Dir, "runs", run.ID, "kit", "managed-settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range []string{"mcp__workbench", "mcp__refuser", "mcp__down"} {
		if !strings.Contains(string(kit), `"`+rule+`"`) {
			t.Errorf("the kit does not allow %s: %s", rule, kit)
		}
	}
	// The run shows its servers, and the egress what went to them.
	got := string(f.call(t, "GET", "/api/runs/"+run.ID, "", http.StatusOK))
	if !strings.Contains(got, `"mcp":[{"name":"workbench","url":"https://wb.example.com/mcp"}`) {
		t.Errorf("the run shows %s", got)
	}
	var log struct{ Entries []egress.Entry }
	json.Unmarshal(f.call(t, "GET", "/api/egress?run="+run.ID, "", http.StatusOK), &log)
	kinds := map[string]egress.Entry{}
	for _, e := range log.Entries {
		if e.Kind == "mcp" {
			kinds[e.Target] = e
		}
	}
	if e := kinds["workbench wb.example.com"]; e.Decision != egress.Allowed || e.Status != 200 || e.Down == 0 {
		t.Errorf("workbench in the log: %+v", e)
	}
	if e := kinds["refuser refuse.example.com"]; e.Decision != egress.Denied || e.Status != 401 {
		t.Errorf("refuser in the log: %+v", e)
	}
	if e := kinds["down down.example.com"]; e.Decision != egress.Failed {
		t.Errorf("down in the log: %+v", e)
	}
	f.noSecretLeft(t, secret)

	// A new secret counts from the next request, in the same session.
	f.accept("wb.example.com", "Bearer "+rotated)
	f.call(t, "PUT", "/api/runs/"+run.ID+"/mcp", `[{"name":"workbench","url":"https://wb.example.com/mcp","headers":{"Authorization":"Bearer `+rotated+`"}}]`, http.StatusOK)
	f.call(t, "POST", "/api/runs/"+run.ID+"/turns", `{"prompt":"use the MCP servers"}`, http.StatusAccepted)
	said = f.said(t, run.ID, 2)
	if !strings.Contains(said, "workbench 200") {
		t.Fatalf("the rotated secret did not reach the upstream:\n%s", said)
	}
	var last *http.Request
	for len(f.upstream) > 0 {
		last = <-f.upstream
	}
	if last == nil || last.Header.Get("Authorization") != "Bearer "+rotated {
		t.Fatalf("the upstream last got %v", last)
	}
	sessions, _ := os.ReadFile(noted)
	if n := strings.Count(string(sessions), "\n"); n != 1 {
		t.Fatalf("the agent started %d sessions:\n%s", n, sessions)
	}
	f.noSecretLeft(t, secret, rotated)
}
