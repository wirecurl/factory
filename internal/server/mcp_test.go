package server

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"factory/internal/host"
)

func TestMCPStartsAndFollowsARun(t *testing.T) {
	e := newEnv(t)
	rpc := func(id int, method string, params any) map[string]any {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
		status, text := do(t, "POST", e.ts.URL+"/mcp", string(b))
		var out map[string]any
		if err := json.Unmarshal([]byte(text), &out); err != nil || status != 200 {
			t.Fatalf("%s: %d %s", method, status, text)
		}
		return out
	}
	text := func(res map[string]any) string {
		t.Helper()
		r, _ := res["result"].(map[string]any)
		c, _ := r["content"].([]any)
		if len(c) == 0 {
			t.Fatalf("no content: %v", res)
		}
		return c[0].(map[string]any)["text"].(string)
	}

	init := rpc(1, "initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "test"}})
	if r := init["result"].(map[string]any); r["protocolVersion"] != "2025-06-18" || r["serverInfo"].(map[string]any)["name"] != "factory" {
		t.Fatalf("initialize = %v", init)
	}
	if status, _ := do(t, "POST", e.ts.URL+"/mcp", `{"jsonrpc":"2.0","method":"notifications/initialized"}`); status != 202 {
		t.Fatalf("notification: %d", status)
	}
	tools := rpc(2, "tools/list", nil)["result"].(map[string]any)["tools"].([]any)
	if len(tools) != len(mcpTools) {
		t.Fatalf("tools = %d", len(tools))
	}

	started := text(rpc(3, "tools/call", map[string]any{"name": "start_run", "arguments": map[string]any{
		"prompt": "hello", "source": map[string]string{"name": "Tickets", "ref": "OP-1"}}}))
	id := strings.Fields(strings.TrimPrefix(started, "Started run "))[0]
	id = strings.TrimSuffix(id, ".")
	got := text(rpc(4, "tools/call", map[string]any{"name": "wait_for_run", "arguments": map[string]any{"run": id, "timeout": 10}}))
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(got, "echo") && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		got = text(rpc(5, "tools/call", map[string]any{"name": "get_run", "arguments": map[string]any{"run": id}}))
	}
	if !strings.Contains(got, `"lastMessage"`) || !strings.Contains(got, "OP-1") {
		t.Fatalf("get_run = %s", got)
	}
	if r := rpc(6, "tools/call", map[string]any{"name": "get_run", "arguments": map[string]any{"run": "../etc"}}); r["result"].(map[string]any)["isError"] != true {
		t.Fatalf("bad id: %v", r)
	}
	if got := text(rpc(61, "tools/call", map[string]any{"name": "get_links", "arguments": map[string]any{"run": id}})); !strings.Contains(got, `"links":[]`) || !strings.Contains(got, "OP-1") {
		t.Fatalf("get_links of a run = %s", got)
	}
	if got := text(rpc(62, "tools/call", map[string]any{"name": "get_links", "arguments": map[string]any{"issue": "https://github.com/octo/shop/issues/12"}})); !strings.Contains(got, `"ref":{"kind":"issue","repo":"octo/shop","number":12}`) {
		t.Fatalf("get_links of an issue = %s", got)
	}
	if r := rpc(63, "tools/call", map[string]any{"name": "get_links", "arguments": map[string]any{"issue": "twelve"}}); r["result"].(map[string]any)["isError"] != true {
		t.Fatalf("get_links of nothing: %v", r)
	}
	if r := rpc(7, "nope", nil); r["error"] == nil {
		t.Fatalf("unknown method: %v", r)
	}
}

func TestListRunsGivesTheNewestFirst(t *testing.T) {
	e := newEnv(t)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i, id := range []string{"20260101-000000-aaaaaa", "20260102-000000-bbbbbb", "20260103-000000-cccccc"} {
		if err := e.central.Put(&host.Run{ID: id, Owner: "ada", State: host.StateIdle, Created: base.Add(time.Duration(i) * 24 * time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	_, body := do(t, "GET", e.ts.URL+"/api/runs", "")
	var list []host.Run
	_ = json.Unmarshal([]byte(body), &list)
	var got []string
	for _, r := range list {
		got = append(got, r.ID)
	}
	if !slices.Equal(got, []string{"20260103-000000-cccccc", "20260102-000000-bbbbbb", "20260101-000000-aaaaaa"}) {
		t.Fatalf("GET /api/runs = %v, want the newest first", got)
	}
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "list_runs", "arguments": map[string]any{"limit": 1}}})
	if _, text := do(t, "POST", e.ts.URL+"/mcp", string(b)); !strings.Contains(text, "cccccc") || strings.Contains(text, "aaaaaa") {
		t.Fatalf("list_runs with limit 1 = %s", text)
	}
}
