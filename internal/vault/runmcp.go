package vault

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// A run's MCP servers are the ones its caller chose for it, such as the
// caller's own server that the agent reports to. Their headers carry the
// caller's secrets: they are kept in run-mcp.json, sealed with the vault's
// key and bound to their run, and only the egress reads them, at the moment
// it sends a request on. Names and addresses are not secret.

// MCPServer is an MCP server of a run: its name in the run, its address,
// and the headers to send with every request to it. Headers is nil where
// the secrets are left out.
type MCPServer struct {
	Name    string            `json:"name"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
}

type mcpRecord struct {
	Servers []MCPServer `json:"servers"` // without headers
	Set     time.Time   `json:"set"`
	// Sealed holds the headers of all servers, by name.
	Sealed string `json:"sealed"`
}

func mcpAAD(runID string) string { return "mcp:" + runID }

func (v *Vault) loadRunMCP(dir string) error {
	v.mcpPath = filepath.Join(dir, "run-mcp.json")
	v.mcp = map[string]*mcpRecord{}
	b, err := os.ReadFile(v.mcpPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, &v.mcp); err != nil {
		return fmt.Errorf("%s: %w", v.mcpPath, err)
	}
	if v.mcp == nil {
		v.mcp = map[string]*mcpRecord{}
	}
	return nil
}

func (v *Vault) saveRunMCPLocked() error {
	b, _ := json.MarshalIndent(v.mcp, "", "  ")
	tmp := v.mcpPath + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, v.mcpPath)
}

// SetRunMCP replaces the MCP servers of a run; none removes them. The
// caller has checked them. The egress uses the new headers from the next
// request on.
func (v *Vault) SetRunMCP(runID string, servers []MCPServer) error {
	if runID == "" {
		return errors.New("MCP servers need a run")
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	old, had := v.mcp[runID]
	if len(servers) == 0 {
		if !had {
			return nil
		}
		delete(v.mcp, runID)
	} else {
		headers := map[string]map[string]string{}
		plain := make([]MCPServer, len(servers))
		for i, s := range servers {
			plain[i] = MCPServer{Name: s.Name, URL: s.URL}
			if len(s.Headers) > 0 {
				headers[s.Name] = s.Headers
			}
		}
		b, _ := json.Marshal(headers)
		v.mcp[runID] = &mcpRecord{Servers: plain, Set: time.Now().UTC(), Sealed: v.seal(mcpAAD(runID), string(b))}
	}
	if err := v.saveRunMCPLocked(); err != nil {
		if had {
			v.mcp[runID] = old
		} else {
			delete(v.mcp, runID)
		}
		return err
	}
	return nil
}

// RunMCP returns the run's MCP servers without their headers, in the order
// the caller gave them.
func (v *Vault) RunMCP(runID string) []MCPServer {
	v.mu.Lock()
	defer v.mu.Unlock()
	r := v.mcp[runID]
	if r == nil {
		return nil
	}
	return append([]MCPServer(nil), r.Servers...)
}

// ErrNoMCPServer means the run has no MCP server of that name.
var ErrNoMCPServer = errors.New("the run has no MCP server of that name")

// MCPServerFor returns one MCP server of a run with its headers. The
// caller must not keep or log them.
func (v *Vault) MCPServerFor(runID, name string) (MCPServer, error) {
	v.mu.Lock()
	r := v.mcp[runID]
	if r == nil {
		v.mu.Unlock()
		return MCPServer{}, ErrNoMCPServer
	}
	var s MCPServer
	found := false
	for _, x := range r.Servers {
		if x.Name == name {
			s, found = x, true
		}
	}
	sealed := r.Sealed
	v.mu.Unlock()
	if !found {
		return MCPServer{}, ErrNoMCPServer
	}
	plain, err := v.openSealed(mcpAAD(runID), sealed)
	if err != nil {
		return MCPServer{}, err
	}
	var headers map[string]map[string]string
	if err := json.Unmarshal([]byte(plain), &headers); err != nil {
		return MCPServer{}, errors.New("damaged record")
	}
	s.Headers = headers[name]
	return s, nil
}

// RemoveRunMCP forgets the run's MCP servers, if it has any.
func (v *Vault) RemoveRunMCP(runID string) error { return v.SetRunMCP(runID, nil) }

// RunMCPs returns the runs that have MCP servers, and when they were set.
func (v *Vault) RunMCPs() map[string]time.Time {
	v.mu.Lock()
	defer v.mu.Unlock()
	out := make(map[string]time.Time, len(v.mcp))
	for id, r := range v.mcp {
		out[id] = r.Set
	}
	return out
}
