package host

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// EgressPort is where the egress gateway listens on the sandboxes' network.
const EgressPort = 47200

// Egress is how sandboxes reach the outside: a Docker network with no
// route out, on which the host's gateway is the only peer.
type Egress struct {
	Network string // Docker network the sandboxes join
	Bridge  string // its interface on the host
	Gateway string // the host's address on it
	// Problem says why there is no gateway yet, while Gateway is empty.
	Problem string
	// Firewall says whether the host's firewall keeps sandboxes away from
	// every port of the host but the gateway's, or why not.
	Firewall string
}

// Proxy is the gateway's address as sandboxes see it.
func (e *Egress) Proxy() string {
	return "http://" + net.JoinHostPort(e.Gateway, strconv.Itoa(EgressPort))
}

// dockerArgs puts a sandbox on the network and tells its programs where
// the way out is. Model APIs go to the gateway directly, by path; anything
// else goes through it as an HTTP proxy.
func (e *Egress) dockerArgs(runEnv map[string]string) []string {
	proxy := e.Proxy()
	env := map[string]string{
		"HTTP_PROXY": proxy, "HTTPS_PROXY": proxy, "http_proxy": proxy, "https_proxy": proxy,
		"NO_PROXY": "localhost,127.0.0.1,::1," + e.Gateway, "no_proxy": "localhost,127.0.0.1,::1," + e.Gateway,
		"ANTHROPIC_BASE_URL": proxy + "/anthropic",
		// Telemetry and update checks would only be refused at the exit.
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1",
	}
	// Git reaches GitHub through the gateway, by plain HTTP to it; the
	// server adds the token for the run's repository on the way out.
	git := proxy + "/git/github.com/"
	env["GIT_TERMINAL_PROMPT"] = "0"
	env["GIT_CONFIG_COUNT"] = "3"
	for i, from := range []string{"https://github.com/", "git@github.com:", "ssh://git@github.com/"} {
		env[fmt.Sprintf("GIT_CONFIG_KEY_%d", i)] = "url." + git + ".insteadOf"
		env[fmt.Sprintf("GIT_CONFIG_VALUE_%d", i)] = from
	}
	maps.Copy(env, runEnv)
	args := []string{"--network", e.Network}
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		args = append(args, "-e", k+"="+env[k])
	}
	return args
}

// applyCredential takes the credential and environment a turn brings.
func applyCredential(run *Run, o TurnOptions) {
	if o.Credential != "" {
		run.Credential = o.Credential
	}
	if o.Env != nil {
		run.Env = maps.Clone(o.Env)
	}
	if o.Profile != "" {
		run.Profile = o.Profile
	}
	if o.Roles != nil {
		run.Roles = maps.Clone(o.Roles)
	}
	if o.Kit != nil {
		run.Kit = maps.Clone(o.Kit)
	}
	if o.MCP != nil {
		run.MCP = slices.Clone(o.MCP)
	}
	if o.Folder != nil {
		run.Folder = *o.Folder
	}
}

// SetupEgress makes sure the sandboxes' network of this host exists and
// closes the host to it except for the gateway's port. Each host on a
// Docker engine gets its own network, named after its id.
func SetupEgress(ctx context.Context, hostID string) (*Egress, error) {
	sum := sha256.Sum256([]byte(hostID))
	e := &Egress{Network: "factory-sandboxes-" + hostID, Bridge: "fx-" + hex.EncodeToString(sum[:])[:12]}
	gw, err := docker(ctx, "network", "inspect", "-f", "{{range .IPAM.Config}}{{.Gateway}} {{end}}", e.Network)
	if err != nil {
		// --internal: no route out. Without inter-container traffic,
		// sandboxes cannot reach each other either.
		if _, err := docker(ctx, "network", "create", "--internal",
			"--opt", "com.docker.network.bridge.name="+e.Bridge,
			"--opt", "com.docker.network.bridge.enable_icc=false",
			"--label", LabelManaged+"=true", "--label", LabelHost+"="+hostID,
			e.Network); err != nil {
			return nil, fmt.Errorf("create the sandboxes' network: %w", err)
		}
		if gw, err = docker(ctx, "network", "inspect", "-f", "{{range .IPAM.Config}}{{.Gateway}} {{end}}", e.Network); err != nil {
			return nil, err
		}
	}
	for _, f := range strings.Fields(gw) {
		if ip := net.ParseIP(f); ip != nil && ip.To4() != nil {
			e.Gateway = f
		}
	}
	if e.Gateway == "" {
		return nil, fmt.Errorf("the network %s has no IPv4 gateway", e.Network)
	}
	if err := e.firewall(ctx); err != nil {
		e.Firewall = "not active: " + err.Error()
	} else {
		e.Firewall = "active"
	}
	return e, nil
}

// firewall lets sandboxes reach the gateway and answers to connections the
// host opened (previews), and nothing else on the host: not its SSH, not
// the link port, not the preview port.
func (e *Egress) firewall(ctx context.Context) error {
	if _, err := exec.LookPath("iptables"); err != nil {
		return errors.New("iptables is not installed")
	}
	rules := [][]string{
		{"-i", e.Bridge, "-m", "conntrack", "--ctstate", "ESTABLISHED,RELATED", "-j", "ACCEPT"},
		{"-i", e.Bridge, "-p", "tcp", "--dport", strconv.Itoa(EgressPort), "-j", "ACCEPT"},
		{"-i", e.Bridge, "-j", "DROP"},
	}
	// Insert in reverse at the top, so they end up in this order before
	// anything else, and only once.
	for i := len(rules) - 1; i >= 0; i-- {
		r := rules[i]
		if exec.CommandContext(ctx, "iptables", append([]string{"-w", "-C", "INPUT"}, r...)...).Run() == nil {
			continue
		}
		if out, err := exec.CommandContext(ctx, "iptables", append([]string{"-w", "-I", "INPUT", "1"}, r...)...).CombinedOutput(); err != nil {
			return fmt.Errorf("iptables: %v: %s", err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}

// address returns the sandbox's address on its network.
// ErrNoAddress means the sandbox has no network address yet, as just after
// it started.
var ErrNoAddress = errors.New("the sandbox is starting and has no network address yet")

func (sb *sandbox) address(ctx context.Context) (string, error) {
	sb.mu.Lock()
	name, ip := sb.run.Container, sb.ip
	sb.mu.Unlock()
	if ip != "" {
		return ip, nil
	}
	out, err := docker(ctx, "inspect", "-f", "{{range .NetworkSettings.Networks}}{{.IPAddress}} {{end}}", name)
	if err != nil {
		return "", err
	}
	// Right after the container starts, Docker may not have attached it to
	// its network yet and prints an empty or invalid address ("invalid IP"
	// since Docker 29). That must not be remembered.
	for _, f := range strings.Fields(out) {
		if net.ParseIP(f) != nil {
			ip = f
			break
		}
	}
	if ip == "" {
		return "", ErrNoAddress
	}
	sb.mu.Lock()
	sb.ip = ip
	sb.mu.Unlock()
	return ip, nil
}

// RunForIP finds the run whose live sandbox has this address.
func (m *Manager) RunForIP(ctx context.Context, ip string) (string, bool) {
	m.mu.Lock()
	live := make([]*sandbox, 0, len(m.live))
	for _, sb := range m.live {
		live = append(live, sb)
	}
	m.mu.Unlock()
	var unknown []*sandbox
	for _, sb := range live {
		sb.mu.Lock()
		own, id, stopping := sb.ip, sb.run.ID, sb.stopping
		sb.mu.Unlock()
		switch {
		case own == ip && !stopping:
			return id, true
		case own == "":
			unknown = append(unknown, sb)
		}
	}
	for _, sb := range unknown {
		if own, err := sb.address(ctx); err == nil && own == ip {
			sb.mu.Lock()
			id, stopping := sb.run.ID, sb.stopping
			sb.mu.Unlock()
			return id, !stopping
		}
	}
	return "", false
}

// KitMount is where the agent's managed files appear in the sandbox. Claude
// Code reads managed instructions and settings from there, and gives them
// precedence over what the agent or a repository sets.
const KitMount = "/etc/claude-code"

// writeKit puts the run's managed files in a directory of their own on the
// host and returns it; "" when there are none. An awake sandbox has the
// directory mounted, so it is changed in place: each file is replaced, and
// what is no longer in the kit goes.
func (m *Manager) writeKit(run *Run) (string, error) {
	dir := filepath.Join(m.Store.runDir(run.ID), "kit")
	kit, err := withMCPRules(run.Kit, run.MCP)
	if err != nil {
		return "", err
	}
	if len(kit) == 0 {
		return "", os.RemoveAll(dir)
	}
	keep := map[string]bool{}
	for name, content := range kit {
		clean := filepath.Clean(name)
		if filepath.IsAbs(clean) || clean == "." || strings.HasPrefix(clean, "..") {
			return "", fmt.Errorf("kit file %q is outside the kit", name)
		}
		p := filepath.Join(dir, clean)
		keep[p] = true
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return "", err
		}
		// Readable by the sandbox's user, writable by nobody there: the
		// mount is read-only.
		if err := writeAtomically(p, []byte(content), 0o644); err != nil {
			return "", err
		}
	}
	var dirs []string
	err = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir():
			dirs = append(dirs, p)
		case !keep[p]:
			return os.Remove(p)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	// Deepest first; a directory that still holds files stays.
	for i := len(dirs) - 1; i > 0; i-- {
		if entries, err := os.ReadDir(dirs[i]); err == nil && len(entries) == 0 {
			if err := os.Remove(dirs[i]); err != nil {
				return "", err
			}
		}
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// writeAtomically replaces the file at p, so a reader sees the old content
// or the new, never a part.
func writeAtomically(p string, b []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(p), "."+filepath.Base(p)+".*.tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(f.Name(), mode)
	}
	if err == nil {
		err = os.Rename(f.Name(), p)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}

// kitSummary says what a kit holds, for the run's log.
func kitSummary(kit map[string]string) map[string]any {
	var skills, helpers []string
	for name := range kit {
		if rest, ok := strings.CutPrefix(name, "skills/"); ok {
			if skill, _, ok := strings.Cut(rest, "/"); ok && !slices.Contains(skills, skill) {
				skills = append(skills, skill)
			}
		}
		if rest, ok := strings.CutPrefix(name, "agents/"); ok {
			helpers = append(helpers, strings.TrimSuffix(rest, ".md"))
		}
	}
	sort.Strings(skills)
	sort.Strings(helpers)
	_, instructions := kit["CLAUDE.md"]
	_, rules := kit["managed-settings.json"]
	return map[string]any{"instructions": instructions, "rules": rules, "skills": skills, "helpers": helpers}
}
