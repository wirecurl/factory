package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// fakeProc builds a /proc of its own: processes with parent, command line
// and directory, and one socket listening on a port.
type fakeProc struct {
	t    *testing.T
	root string
}

func newFakeProc(t *testing.T) *fakeProc {
	t.Helper()
	p := &fakeProc{t: t, root: t.TempDir()}
	if err := os.MkdirAll(filepath.Join(p.root, "net"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func (p *fakeProc) proc(pid, ppid int, cwd string, argv ...string) {
	p.t.Helper()
	dir := filepath.Join(p.root, strconv.Itoa(pid))
	must(p.t, os.MkdirAll(filepath.Join(dir, "fd"), 0o755))
	// The command name may hold spaces and parentheses.
	stat := fmt.Sprintf("%d (%s) S %d %d 0 0", pid, "a (b) c", ppid, pid)
	must(p.t, os.WriteFile(filepath.Join(dir, "stat"), []byte(stat), 0o644))
	must(p.t, os.WriteFile(filepath.Join(dir, "cmdline"), []byte(strings.Join(argv, "\x00")+"\x00"), 0o644))
	must(p.t, os.Symlink(cwd, filepath.Join(dir, "cwd")))
}

// listen makes pid hold a socket listening on port.
func (p *fakeProc) listen(pid, port, inode int) {
	p.t.Helper()
	must(p.t, os.Symlink(fmt.Sprintf("socket:[%d]", inode), filepath.Join(p.root, strconv.Itoa(pid), "fd", "7")))
	line := fmt.Sprintf("   0: 0100007F:%04X 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 %d 1 0 0 0 0 0 -1\n", port, inode)
	header := "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n"
	must(p.t, os.WriteFile(filepath.Join(p.root, "net", "tcp"), []byte(header+line), 0o644))
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

const (
	runnerPid  = 1
	adapterPid = 10
	cliPid     = 11
)

// agentTree adds the runner, the ACP adapter and the agent's CLI below it.
func (p *fakeProc) agentTree() map[int]bool {
	p.proc(runnerPid, 0, "/work", "/factory/factory", "runner")
	p.proc(adapterPid, runnerPid, "/work", "node", "/usr/local/bin/claude-agent-acp")
	p.proc(cliPid, adapterPid, "/work", "/usr/local/bin/claude", "--output-format", "stream-json")
	return map[int]bool{adapterPid: true}
}

const toolWrapper = "source /home/node/.claude/shell-snapshots/snapshot-bash.sh && eval 'npm run dev' < /dev/null && pwd -P >| /tmp/cwd"

func TestStartCommandOfAServerTheAgentRunsInTheBackground(t *testing.T) {
	p := newFakeProc(t)
	agents := p.agentTree()
	p.proc(20, cliPid, "/work", "/bin/bash", "-c", "-l", toolWrapper)
	p.proc(21, 20, "/work/app", "npm", "run", "dev")
	p.proc(22, 21, "/work/app", "sh", "-c", "vite --port 5173")
	p.proc(23, 22, "/work/app", "node", "/work/app/node_modules/.bin/vite", "--port", "5173")
	p.listen(23, 5173, 4242)

	cmd, dir := procFS{p.root}.startCommand(5173, agents, runnerPid)
	if cmd != "npm run dev" || dir != "/work/app" {
		t.Fatalf("start command = %q in %q, want npm run dev in /work/app", cmd, dir)
	}
}

func TestStartCommandOfAServerAdoptedByTheRunner(t *testing.T) {
	p := newFakeProc(t)
	agents := p.agentTree()
	// Started with "nohup sh -c '...' &"; its shell ended and the runner
	// adopted it.
	p.proc(30, runnerPid, "/work", "sh", "-c", "while true; do node server.js; done")
	p.proc(31, 30, "/work", "node", "server.js")
	p.listen(31, 3000, 99)

	cmd, dir := procFS{p.root}.startCommand(3000, agents, runnerPid)
	if cmd != "while true; do node server.js; done" || dir != "/work" {
		t.Fatalf("start command = %q in %q", cmd, dir)
	}
}

func TestStartCommandSkipsAnAdoptedSubshellOfTheToolShell(t *testing.T) {
	p := newFakeProc(t)
	agents := p.agentTree()
	// "(cd site && python3 -m http.server 8000 &)": the subshell is a fork of
	// the tool shell and carries its wrapper.
	p.proc(40, runnerPid, "/work", "/bin/bash", "-c", "-l", toolWrapper)
	p.proc(41, 40, "/work/site", "python3", "-m", "http.server", "8000")
	p.listen(41, 8000, 7)

	cmd, dir := procFS{p.root}.startCommand(8000, agents, runnerPid)
	if cmd != "python3 -m http.server 8000" || dir != "/work/site" {
		t.Fatalf("start command = %q in %q", cmd, dir)
	}
}

func TestStartCommandOfAServerTheAgentStartedWithoutAShell(t *testing.T) {
	p := newFakeProc(t)
	agents := p.agentTree()
	p.proc(50, cliPid, "/work", "node", "server.js", "--title", "it's mine")
	p.listen(50, 8080, 5)

	cmd, _ := procFS{p.root}.startCommand(8080, agents, runnerPid)
	if cmd != `node server.js --title 'it'\''s mine'` {
		t.Fatalf("start command = %q", cmd)
	}
}

func TestStartCommandIsEmptyWithoutAnOwner(t *testing.T) {
	p := newFakeProc(t)
	agents := p.agentTree()
	if cmd, dir := (procFS{p.root}).startCommand(3000, agents, runnerPid); cmd != "" || dir != "" {
		t.Fatalf("start command without any listener = %q in %q", cmd, dir)
	}
	// A socket nobody holds, as when the owner's fd table cannot be read.
	p.listen(cliPid, 3000, 77)
	must(t, os.Remove(filepath.Join(p.root, strconv.Itoa(cliPid), "fd", "7")))
	if cmd, _ := (procFS{p.root}).startCommand(3000, agents, runnerPid); cmd != "" {
		t.Fatalf("start command of an orphaned socket = %q", cmd)
	}
}

func TestCommandLine(t *testing.T) {
	cases := []struct {
		argv []string
		want string
	}{
		{[]string{"npm", "run", "dev"}, "npm run dev"},
		{[]string{"sh", "-c", "PORT=3000 node a.js"}, "PORT=3000 node a.js"},
		{[]string{"/bin/bash", "-lc", "cd x && make serve"}, "cd x && make serve"},
		{[]string{"python3", "-m", "http.server", ""}, "python3 -m http.server ''"},
		{[]string{"echo", "a b", "$HOME"}, "echo 'a b' '$HOME'"},
		{[]string{"bash", "--norc", "serve.sh"}, "bash --norc serve.sh"},
		// npm rewrites its process title into one padded argument.
		{[]string{"npm exec node server.js 3001                    "}, "npm exec node server.js 3001"},
	}
	for _, c := range cases {
		if got := commandLine(c.argv); got != c.want {
			t.Errorf("commandLine(%q) = %q, want %q", c.argv, got, c.want)
		}
	}
}

func TestNoStartCommandForPortsOfTheSandboxesDocker(t *testing.T) {
	p := newFakeProc(t)
	agents := p.agentTree()
	// A port Compose published: Docker's proxy holds it.
	p.proc(40, runnerPid, "/", "dockerd")
	p.proc(41, 40, "/", "/usr/bin/docker-proxy", "-proto", "tcp", "-host-port", "5432")
	p.listen(41, 5432, 501)
	if cmd, _ := (procFS{p.root}).startCommand(5432, agents, runnerPid); cmd != "" {
		t.Fatalf("docker-proxy's port got the start command %q", cmd)
	}

	// A container's own process, adopted by the runner from its shim.
	q := newFakeProc(t)
	agents = q.agentTree()
	q.proc(50, runnerPid, "/", "/usr/bin/containerd-shim-runc-v2", "-namespace", "moby", "-id", "abc")
	q.proc(51, 50, "/", "postgres")
	q.listen(51, 5432, 502)
	if cmd, _ := (procFS{q.root}).startCommand(5432, agents, runnerPid); cmd != "" {
		t.Fatalf("a container's port got the start command %q", cmd)
	}
}
