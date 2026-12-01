package runner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// A server the agent started often needs what the agent set up in its
// shell first: a PATH to tools it put in its home, a library path. The
// runner keeps, for each port, what the server's command had in its
// environment beyond the sandbox's, in the sandbox's home, which outlives
// sleep, and starts the command with it again.

// serviceEnv keeps those environments in dir, one file per port.
type serviceEnv struct{ dir string }

// homeServiceEnv keeps them in the home of the user the runner runs as.
func homeServiceEnv() serviceEnv {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return serviceEnv{}
	}
	return serviceEnv{dir: filepath.Join(home, ".factory", "services")}
}

type savedService struct {
	Command string   `json:"command"`
	Dir     string   `json:"dir"`
	Env     []string `json:"env,omitempty"`
}

// fleeting are variables a shell sets for itself, which a server started
// again gets anew, and agentVars those the agent's session sets for the
// commands it runs, which a server started after sleep has nothing to do
// with.
var fleeting = map[string]bool{"PWD": true, "OLDPWD": true, "SHLVL": true, "_": true, "AI_AGENT": true, "CLAUDECODE": true,
	"GIT_EDITOR": true, "NoDefaultCurrentDirectoryInExePath": true}

var agentVars = []string{"CLAUDE_", "ANTHROPIC_"}

// envBeyond returns the variables of env that base lacks or has otherwise.
func envBeyond(env, base []string) []string {
	have := make(map[string]bool, len(base))
	for _, kv := range base {
		have[kv] = true
	}
	var out []string
	for _, kv := range env {
		name, _, ok := strings.Cut(kv, "=")
		if !ok || name == "" || fleeting[name] || have[kv] || slices.ContainsFunc(agentVars, func(p string) bool { return strings.HasPrefix(name, p) }) {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// save keeps the environment of the server on port, started by command
// in dir.
func (e serviceEnv) save(port int, command, dir string, env []string) error {
	if e.dir == "" {
		return nil
	}
	if err := os.MkdirAll(e.dir, 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(savedService{Command: command, Dir: dir, Env: env})
	if err != nil {
		return err
	}
	path := filepath.Join(e.dir, strconv.Itoa(port)+".json")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// load returns the environment kept for the server on port, when it was
// started by the same command in the same directory.
func (e serviceEnv) load(port int, command, dir string) []string {
	if e.dir == "" {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(e.dir, strconv.Itoa(port)+".json"))
	if err != nil {
		return nil
	}
	var s savedService
	if json.Unmarshal(b, &s) != nil || s.Command != command || s.Dir != dir {
		return nil
	}
	return s.Env
}

// withEnv is base with the variables of extra set over it.
func withEnv(base, extra []string) []string {
	if len(extra) == 0 {
		return base
	}
	out := slices.Clone(base)
	for _, kv := range extra {
		name, _, _ := strings.Cut(kv, "=")
		out = slices.DeleteFunc(out, func(b string) bool { return strings.HasPrefix(b, name+"=") })
		out = append(out, kv)
	}
	return out
}
