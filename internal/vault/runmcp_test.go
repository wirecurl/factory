package vault

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const mcpSecret = "Bearer fakeMCPSecret0001"

func TestRunMCPServersAreSealedBoundToTheirRunAndKept(t *testing.T) {
	dir, key := t.TempDir(), filepath.Join(t.TempDir(), "vault.key")
	v, err := Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	servers := []MCPServer{
		{Name: "workbench", URL: "https://workbench.example.com/mcp", Headers: map[string]string{"Authorization": mcpSecret}},
		{Name: "docs", URL: "https://docs.example.com/mcp"},
	}
	if err := v.SetRunMCP("run-a", servers); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "run-mcp.json"))
	if strings.Contains(string(raw), "fakeMCPSecret") {
		t.Fatal("the headers are stored in the clear")
	}
	list := v.RunMCP("run-a")
	if len(list) != 2 || list[0].Name != "workbench" || list[0].URL != servers[0].URL || list[0].Headers != nil || list[1].Name != "docs" {
		t.Fatalf("listed = %+v", list)
	}
	if got, err := v.MCPServerFor("run-a", "workbench"); err != nil || got.Headers["Authorization"] != mcpSecret || got.URL != servers[0].URL {
		t.Fatalf("workbench = %+v %v", got, err)
	}
	if got, err := v.MCPServerFor("run-a", "docs"); err != nil || len(got.Headers) != 0 {
		t.Fatalf("docs = %+v %v", got, err)
	}
	for _, c := range [][2]string{{"run-a", "other"}, {"run-b", "workbench"}} {
		if _, err := v.MCPServerFor(c[0], c[1]); !errors.Is(err, ErrNoMCPServer) {
			t.Fatalf("%s %s: %v", c[0], c[1], err)
		}
	}

	// A run's record copied to another run does not open there.
	var records map[string]json.RawMessage
	if err := json.Unmarshal(raw, &records); err != nil {
		t.Fatal(err)
	}
	records["run-b"] = records["run-a"]
	moved, _ := json.Marshal(records)
	other := t.TempDir()
	os.WriteFile(filepath.Join(other, "run-mcp.json"), moved, 0o600)
	if _, err := Open(other, key); err == nil || !strings.Contains(err.Error(), "run-b") {
		t.Fatalf("a record moved to another run opened: %v", err)
	}
	// With the key it comes back after a restart; without, nothing starts over.
	again, err := Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := again.MCPServerFor("run-a", "workbench"); err != nil || got.Headers["Authorization"] != mcpSecret {
		t.Fatalf("after restart = %+v %v", got, err)
	}
	if _, err := Open(dir, filepath.Join(t.TempDir(), "other.key")); err == nil {
		t.Fatal("a missing key started over while MCP headers are stored")
	}

	// Replacing the list rotates the headers and drops what is not named.
	if err := again.SetRunMCP("run-a", []MCPServer{{Name: "workbench", URL: servers[0].URL, Headers: map[string]string{"Authorization": "Bearer fakeMCPSecret0002"}}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := again.MCPServerFor("run-a", "workbench"); got.Headers["Authorization"] != "Bearer fakeMCPSecret0002" {
		t.Fatalf("rotated = %+v", got)
	}
	if _, err := again.MCPServerFor("run-a", "docs"); !errors.Is(err, ErrNoMCPServer) {
		t.Fatalf("a dropped server is still there: %v", err)
	}
	if len(again.RunMCPs()) != 1 {
		t.Fatalf("runs = %v", again.RunMCPs())
	}
	if err := again.RemoveRunMCP("run-a"); err != nil {
		t.Fatal(err)
	}
	if again.RunMCP("run-a") != nil || len(again.RunMCPs()) != 0 {
		t.Fatal("the servers are still there")
	}
	if err := again.RemoveRunMCP("run-a"); err != nil {
		t.Fatalf("removing twice: %v", err)
	}
	if err := again.SetRunMCP("", servers); err == nil {
		t.Fatal("servers without a run were kept")
	}
}
