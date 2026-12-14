package host

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"maps"
	"slices"

	"factory/internal/egress"
	"factory/internal/event"
)

// mcpServers are the run's MCP servers as the worker's sessions get them:
// at the gateway, which passes their requests on to the central server,
// where their headers are added. Without a gateway they cannot be reached
// without their secrets in the sandbox, so the agent goes without them, and
// log says so.
func (m *Manager) mcpServers(run *Run, log io.Writer) []event.MCPServer {
	if len(run.MCP) == 0 {
		return nil
	}
	if m.Egress == nil || m.Egress.Gateway == "" {
		fmt.Fprintf(log, "factory: this host has no egress gateway, so the agent starts without the run's %d MCP servers\n", len(run.MCP))
		return nil
	}
	out := make([]event.MCPServer, len(run.MCP))
	for i, s := range run.MCP {
		out[i] = event.MCPServer{Name: s.Name, URL: m.Egress.Proxy() + egress.MCPPath(s.Name)}
	}
	return out
}

// SetMCP replaces the run's MCP servers, as their caller changed them on
// the central server, and records who did. The worker's next session gets
// them; the current one keeps those it has.
func (m *Manager) SetMCP(runID string, c event.MCPChange) (Run, error) {
	return m.withRun(runID, func(r *Run) (*event.Event, error) {
		r.MCP = slices.Clone(c.Servers)
		if len(r.MCP) == 0 {
			r.MCP = nil
		}
		if c.Servers == nil {
			c.Servers = []event.MCPServer{}
		}
		e := event.New(event.MCPChanged, c)
		return &e, nil
	})
}

// freshSessionLocked has the runner open a new session of the worker in
// place of the current one. The kit is written again first, so the session
// finds the permission rules for the MCP servers it gets.
func (sb *sandbox) freshSessionLocked() {
	if _, err := sb.m.writeKit(sb.run); err != nil {
		log.Printf("run %s: writing the agent's instructions and settings for a fresh session: %v", sb.run.ID, err)
	}
	sb.send(event.Command{Type: "session", Config: sb.run.Config, MCP: sb.m.mcpServers(sb.run, io.Discard)})
}

// withMCPRules adds to a kit the permission rules that let the worker use
// the tools of the run's MCP servers without asking: the run's caller chose
// them, and a question nobody answers would stall a turn nobody watches.
func withMCPRules(kit map[string]string, servers []MCPServer) (map[string]string, error) {
	if len(servers) == 0 {
		return kit, nil
	}
	settings := map[string]any{}
	if b := kit[managedSettings]; b != "" {
		if err := json.Unmarshal([]byte(b), &settings); err != nil {
			return nil, fmt.Errorf("%s: %w", managedSettings, err)
		}
	}
	perms, _ := settings["permissions"].(map[string]any)
	if perms == nil {
		perms = map[string]any{}
	}
	allow, _ := perms["allow"].([]any)
	for _, s := range servers {
		if rule := "mcp__" + s.Name; !slices.Contains(allow, any(rule)) {
			allow = append(allow, rule)
		}
	}
	perms["allow"] = allow
	settings["permissions"] = perms
	b, _ := json.MarshalIndent(settings, "", "  ")
	out := maps.Clone(kit)
	if out == nil {
		out = map[string]string{}
	}
	out[managedSettings] = string(b) + "\n"
	return out, nil
}

// managedSettings is the kit's file of settings Claude Code takes from the
// people who run the workspace, ahead of the agent's and the repository's.
const managedSettings = "managed-settings.json"
