package host

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"factory/internal/event"
)

// mcpLog makes the fake runner note the MCP servers of every session it
// opens, and returns what it noted so far.
func mcpLog(t *testing.T) func() []string {
	p := filepath.Join(t.TempDir(), "mcp")
	t.Setenv("FAKE_RUNNER_MCP", p)
	return func() []string {
		b, _ := os.ReadFile(p)
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
}

func readKitRules(t *testing.T, m *Manager, id string) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(m.Store.runDir(id), "kit", managedSettings))
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Permissions struct {
			Allow []string `json:"allow"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return s.Permissions.Allow
}

func TestTheWorkerReachesTheRunsMCPServersAtTheGatewayWithoutAsking(t *testing.T) {
	noted := mcpLog(t)
	m, _ := newTestManager(t, awake(DefaultSettings()))
	m.Egress = &Egress{Network: "factory-sandboxes-test", Gateway: "10.9.0.1"}
	o := newRun("ada")
	o.MCP = []MCPServer{{Name: "workbench", URL: "https://wb.example.com/mcp"}}
	o.Kit = map[string]string{"CLAUDE.md": "be brief", managedSettings: `{"permissions":{"allow":["Read"]},"allowManagedPermissionRulesOnly":true}`}
	run, err := prompt(t, m, o, "hello")
	if err != nil {
		t.Fatal(err)
	}
	if got := noted(); !slices.Equal(got, []string{`start [{"name":"workbench","url":"http://10.9.0.1:47200/mcp/workbench"}]`}) {
		t.Fatalf("sessions got %v", got)
	}
	if rules := readKitRules(t, m, run.ID); !slices.Equal(rules, []string{"Read", "mcp__workbench"}) {
		t.Fatalf("rules = %v", rules)
	}
	if stored, _ := m.Store.Load(run.ID); len(stored.MCP) != 1 || stored.MCP[0].URL != "https://wb.example.com/mcp" {
		t.Fatalf("record = %+v", stored.MCP)
	}
	kitDir := filepath.Join(m.Store.runDir(run.ID), "kit")
	before, err := os.Stat(kitDir)
	if err != nil {
		t.Fatal(err)
	}

	// Changed servers reach the run with its next message and apply from
	// its next session, which finds their rules in the mounted kit.
	next := TurnOptions{RunID: run.ID, MCP: []MCPServer{{Name: "lagebrief", URL: "https://lb.example.com/mcp"}}, Kit: o.Kit}
	if _, err := prompt(t, m, next, "go on"); err != nil {
		t.Fatal(err)
	}
	if len(noted()) != 1 {
		t.Fatalf("the session changed before a new one began: %v", noted())
	}
	if _, err := m.HandOver(run.ID, "ada"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the fresh session", func() bool { return len(noted()) == 2 })
	if got := noted()[1]; got != `session [{"name":"lagebrief","url":"http://10.9.0.1:47200/mcp/lagebrief"}]` {
		t.Fatalf("fresh session got %s", got)
	}
	if rules := readKitRules(t, m, run.ID); !slices.Equal(rules, []string{"Read", "mcp__lagebrief"}) {
		t.Fatalf("rules after the change = %v", rules)
	}
	after, err := os.Stat(kitDir)
	if err != nil || !os.SameFile(before, after) {
		t.Fatal("the kit's directory was replaced, so the sandbox's mount no longer shows it")
	}
	if b, _ := os.ReadFile(filepath.Join(kitDir, "CLAUDE.md")); string(b) != "be brief" {
		t.Fatalf("CLAUDE.md = %q", b)
	}

	// None at all removes them.
	if _, err := prompt(t, m, TurnOptions{RunID: run.ID, MCP: []MCPServer{}, Kit: o.Kit}, "and on"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.HandOver(run.ID, "ada"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the next fresh session", func() bool { return len(noted()) == 3 })
	if got := noted()[2]; got != "session null" {
		t.Fatalf("fresh session got %s", got)
	}
	if rules := readKitRules(t, m, run.ID); !slices.Equal(rules, []string{"Read"}) {
		t.Fatalf("rules after removal = %v", rules)
	}
}

func TestMCPServersGetAKitOfTheirOwn(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	m.Egress = &Egress{Network: "factory-sandboxes-test", Gateway: "10.9.0.1"}
	o := newRun("ada")
	o.MCP = []MCPServer{{Name: "workbench", URL: "https://wb.example.com/mcp"}, {Name: "docs", URL: "https://docs.example.com/mcp"}}
	run, err := prompt(t, m, o, "hello")
	if err != nil {
		t.Fatal(err)
	}
	if rules := readKitRules(t, m, run.ID); !slices.Equal(rules, []string{"mcp__workbench", "mcp__docs"}) {
		t.Fatalf("rules = %v", rules)
	}
}

func TestWithoutAGatewayTheAgentGoesWithoutMCPServers(t *testing.T) {
	noted := mcpLog(t)
	m, _ := newTestManager(t, awake(DefaultSettings()))
	o := newRun("ada")
	o.MCP = []MCPServer{{Name: "workbench", URL: "https://wb.example.com/mcp"}}
	run, err := prompt(t, m, o, "hello")
	if err != nil {
		t.Fatal(err)
	}
	if got := noted(); !slices.Equal(got, []string{"start null"}) {
		t.Fatalf("sessions got %v", got)
	}
	m.Stop(run.ID, "test")
	if b, _ := os.ReadFile(m.Store.LogPath(run.ID)); !strings.Contains(string(b), "no egress gateway, so the agent starts without the run's 1 MCP servers") {
		t.Fatalf("runner log = %q", b)
	}
}

func TestABrokenKitIsNotWritten(t *testing.T) {
	if _, err := withMCPRules(map[string]string{managedSettings: "{"}, []MCPServer{{Name: "a"}}); err == nil {
		t.Fatal("broken managed settings were taken")
	}
	kit := map[string]string{"CLAUDE.md": "x"}
	out, err := withMCPRules(kit, nil)
	if err != nil || len(out) != 1 {
		t.Fatalf("without servers = %v %v", out, err)
	}
	out, _ = withMCPRules(kit, []MCPServer{{Name: "a"}})
	if len(kit) != 1 || out[managedSettings] == "" {
		t.Fatalf("the kit was changed in place: %v", kit)
	}
}

func TestAChangeOfMCPServersReachesTheNextSessionWithoutAMessage(t *testing.T) {
	noted := mcpLog(t)
	m, _ := newTestManager(t, awake(DefaultSettings()))
	m.Egress = &Egress{Network: "factory-sandboxes-test", Gateway: "10.9.0.1"}
	o := newRun("ada")
	o.MCP = []MCPServer{{Name: "workbench", URL: "https://wb.example.com/mcp"}}
	run, err := prompt(t, m, o, "hello")
	if err != nil {
		t.Fatal(err)
	}
	change := event.MCPChange{Servers: []MCPServer{{Name: "lagebrief", URL: "https://lb.example.com/mcp"}}, By: "Ada"}
	if got, err := m.SetMCP(run.ID, change); err != nil || len(got.MCP) != 1 || got.MCP[0].Name != "lagebrief" {
		t.Fatalf("SetMCP = %+v, %v", got.MCP, err)
	}
	if _, err := m.HandOver(run.ID, "ada"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the fresh session", func() bool { return len(noted()) == 2 })
	if got := noted()[1]; got != `session [{"name":"lagebrief","url":"http://10.9.0.1:47200/mcp/lagebrief"}]` {
		t.Fatalf("fresh session got %s", got)
	}
	if rules := readKitRules(t, m, run.ID); !slices.Equal(rules, []string{"mcp__lagebrief"}) {
		t.Fatalf("rules = %v", rules)
	}
	evs := waitForEvents(t, m, run.ID, event.MCPChanged, 1)
	for _, e := range evs {
		if e.Type == event.MCPChanged && string(e.Data) != `{"servers":[{"name":"lagebrief","url":"https://lb.example.com/mcp"}],"by":"Ada"}` {
			t.Fatalf("mcp.changed = %s", e.Data)
		}
	}

	// Asleep, the record changes all the same; all removed reads as none.
	m.Stop(run.ID, "test")
	if got, err := m.SetMCP(run.ID, event.MCPChange{By: "Ada"}); err != nil || got.MCP != nil {
		t.Fatalf("SetMCP asleep = %+v, %v", got.MCP, err)
	}
	if stored, _ := m.Store.Load(run.ID); stored.MCP != nil {
		t.Fatalf("record = %+v", stored.MCP)
	}
	evs = readEvents(t, m.Store, run.ID)
	if last := evs[len(evs)-1]; last.Type != event.MCPChanged || string(last.Data) != `{"servers":[],"by":"Ada"}` {
		t.Fatalf("last event = %s %s", last.Type, last.Data)
	}

	gone := &Run{ID: "20260101-000000-abcdef", Owner: "ada", State: StateExpired}
	if err := m.Store.Save(gone); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetMCP(gone.ID, change); err == nil {
		t.Fatal("an expired run took MCP servers")
	}
}
