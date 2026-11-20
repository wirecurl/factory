package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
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
	if r := rpc(7, "nope", nil); r["error"] == nil {
		t.Fatalf("unknown method: %v", r)
	}
}
