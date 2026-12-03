package runner

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// A sandbox loses its processes when it goes to sleep. To start a server
// again later, the runner notes how the server on each published port was
// started: it finds the process that owns the listening socket and walks up
// its parents to the command a person or the agent typed.

// procFS reads process information below a /proc directory. Tests point it
// at a directory of their own.
type procFS struct{ root string }

func (p procFS) path(parts ...string) string {
	return filepath.Join(append([]string{p.root}, parts...)...)
}

// listeningInodes returns the socket inodes listening on port.
func (p procFS) listeningInodes(port int) map[string]bool {
	inodes := map[string]bool{}
	for _, name := range []string{"tcp", "tcp6"} {
		f, err := os.Open(p.path("net", name))
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Scan() // header
		for sc.Scan() {
			fields := strings.Fields(sc.Text())
			if len(fields) < 10 || fields[3] != "0A" {
				continue
			}
			i := strings.LastIndexByte(fields[1], ':')
			if i < 0 {
				continue
			}
			if v, err := strconv.ParseUint(fields[1][i+1:], 16, 16); err == nil && int(v) == port && fields[9] != "0" {
				inodes[fields[9]] = true
			}
		}
		f.Close()
	}
	return inodes
}

// pids returns the ids of all processes.
func (p procFS) pids() []int {
	entries, _ := os.ReadDir(p.root)
	var pids []int
	for _, e := range entries {
		if pid, err := strconv.Atoi(e.Name()); err == nil && pid > 0 {
			pids = append(pids, pid)
		}
	}
	return pids
}

// socketOwner returns a process holding one of the sockets, or 0.
func (p procFS) socketOwner(inodes map[string]bool) int {
	for _, pid := range p.pids() {
		dir := p.path(strconv.Itoa(pid), "fd")
		fds, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, fd := range fds {
			link, err := os.Readlink(filepath.Join(dir, fd.Name()))
			if err != nil || !strings.HasPrefix(link, "socket:[") {
				continue
			}
			if inodes[strings.TrimSuffix(strings.TrimPrefix(link, "socket:["), "]")] {
				return pid
			}
		}
	}
	return 0
}

// parent returns the parent of pid, or 0.
func (p procFS) parent(pid int) int { return p.statField(pid, 1) }

// group returns the process group of pid, or 0.
func (p procFS) group(pid int) int { return p.statField(pid, 2) }

// statField reads the n-th field after the command name in
// /proc/<pid>/stat: 0 is the state, 1 the parent, 2 the process group.
func (p procFS) statField(pid, n int) int {
	b, err := os.ReadFile(p.path(strconv.Itoa(pid), "stat"))
	if err != nil {
		return 0
	}
	// The command name in parentheses may itself hold spaces and
	// parentheses; the fields after the last ")" are fixed.
	i := bytes.LastIndexByte(b, ')')
	if i < 0 {
		return 0
	}
	fields := strings.Fields(string(b[i+1:]))
	if len(fields) <= n {
		return 0
	}
	v, _ := strconv.Atoi(fields[n])
	return v
}

func (p procFS) argv(pid int) []string {
	b, err := os.ReadFile(p.path(strconv.Itoa(pid), "cmdline"))
	if err != nil || len(b) == 0 {
		return nil
	}
	return strings.Split(strings.TrimRight(string(b), "\x00"), "\x00")
}

func (p procFS) cwd(pid int) string {
	dir, _ := os.Readlink(p.path(strconv.Itoa(pid), "cwd"))
	return dir
}

// startCommand returns the command line that started the server listening
// on port and the directory it ran in, or "" when it cannot tell. agents
// are the agent processes the runner started; the runner itself is self.
func (p procFS) startCommand(port int, agents map[int]bool, self int) (command, dir string) {
	command, dir, _ = p.starter(port, agents, self)
	return command, dir
}

// starter is startCommand with the process that ran the command, 0 when
// it cannot tell.
func (p procFS) starter(port int, agents map[int]bool, self int) (command, dir string, pid int) {
	chain := p.ownerChain(port, self)
	if len(chain) == 0 {
		return "", "", 0
	}
	// Ports the sandbox's Docker publishes come back with the Compose
	// services, not by starting its proxy or a container's process again.
	if p.chainFromDocker(chain) {
		return "", "", 0
	}
	pick := p.pickStarter(chain, agents)
	if pick == 0 {
		return "", "", 0
	}
	argv := p.argv(pick)
	if len(argv) == 0 {
		return "", "", 0
	}
	return commandLine(argv), p.cwd(pick), pick
}

// environ is the environment pid runs with.
func (p procFS) environ(pid int) []string {
	b, err := os.ReadFile(p.path(strconv.Itoa(pid), "environ"))
	if err != nil || len(b) == 0 {
		return nil
	}
	return strings.Split(strings.TrimRight(string(b), "\x00"), "\x00")
}

// pickStarter chooses the process in chain, which runs from the socket's
// owner upwards, whose command is the one to run again.
func (p procFS) pickStarter(chain []int, agents map[int]bool) int {
	top := chain[len(chain)-1]
	if !agents[top] {
		// Started in the background and adopted when its shell ended: the
		// topmost process is what was started. A subshell of the agent's
		// tool shell carries the tool shell's wrapper; what it ran is below.
		for i := len(chain) - 1; i > 0; i-- {
			if !isShell(p.argv(chain[i])) || !isToolWrapper(p.argv(chain[i])) {
				return chain[i]
			}
		}
		return chain[0]
	}
	// Still a descendant of the agent: below the agent sits the shell its
	// tool runs commands in, and below that the command itself.
	for i := len(chain) - 1; i >= 0; i-- {
		if agents[chain[i]] || !isShell(p.argv(chain[i])) {
			continue
		}
		j := i - 1
		for j > 0 && isShell(p.argv(chain[j])) && isToolWrapper(p.argv(chain[j])) {
			j--
		}
		return chain[max(j, 0)]
	}
	return chain[0]
}

// dockerParts are the programs of a Docker engine that own or start the
// processes behind its containers' ports.
var dockerParts = map[string]bool{
	"dockerd": true, "docker-proxy": true, "containerd": true,
	"containerd-shim": true, "containerd-shim-runc-v2": true, "runc": true, "docker-init": true,
}

// ownerChain returns the process that listens on port and its parents up
// to the runner or init, which adopt servers that were started in the
// background; nil when no process of the sandbox holds the port.
func (p procFS) ownerChain(port, self int) []int {
	owner := p.socketOwner(p.listeningInodes(port))
	if owner == 0 {
		return nil
	}
	chain := []int{owner}
	for len(chain) < 64 {
		ppid := p.parent(chain[len(chain)-1])
		if ppid <= 1 || ppid == self {
			break
		}
		chain = append(chain, ppid)
	}
	return chain
}

// fromDockerPort tells whether the sandbox's Docker holds port: its proxy
// for a published port, or a container's process.
func (p procFS) fromDockerPort(port, self int) bool {
	return p.chainFromDocker(p.ownerChain(port, self))
}

func (p procFS) chainFromDocker(chain []int) bool {
	for _, pid := range chain {
		if fromDocker(p.argv(pid)) {
			return true
		}
	}
	return false
}

func fromDocker(argv []string) bool {
	return len(argv) > 0 && dockerParts[filepath.Base(argv[0])]
}

var shells = map[string]bool{"sh": true, "bash": true, "dash": true, "zsh": true, "ash": true, "fish": true}

func isShell(argv []string) bool {
	return len(argv) > 0 && shells[strings.TrimPrefix(filepath.Base(argv[0]), "-")]
}

// isToolWrapper tells the shell an agent's tool runs a command in, which
// wraps it, from a shell a command started.
func isToolWrapper(argv []string) bool {
	for _, a := range argv[1:] {
		if strings.Contains(a, "eval ") || strings.Contains(a, "snapshot") {
			return true
		}
	}
	return false
}

// commandLine turns an argument vector into a shell command line. A shell
// running a script with -c becomes the script.
func commandLine(argv []string) string {
	// Programs that set their process title, as npm does, leave one argument
	// that is the whole command line, padded with spaces.
	if len(argv) == 1 && strings.ContainsRune(strings.TrimSpace(argv[0]), ' ') {
		return strings.TrimSpace(argv[0])
	}
	if isShell(argv) {
		for i := 1; i < len(argv)-1; i++ {
			if argv[i] == "-c" || (strings.HasPrefix(argv[i], "-") && strings.HasSuffix(argv[i], "c") && !strings.HasPrefix(argv[i], "--")) {
				return argv[i+1]
			}
		}
	}
	quoted := make([]string, len(argv))
	for i, a := range argv {
		quoted[i] = shellQuote(a)
	}
	return strings.Join(quoted, " ")
}

func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	safe := true
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./:=@%+,", r)) {
			safe = false
			break
		}
	}
	if safe {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// pidSet holds the agent processes the runner started.
type pidSet struct {
	mu   sync.Mutex
	pids map[int]bool
}

func (s *pidSet) add(pid int) {
	if pid <= 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pids == nil {
		s.pids = map[int]bool{}
	}
	s.pids[pid] = true
}

func (s *pidSet) snapshot() map[int]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[int]bool, len(s.pids))
	for p := range s.pids {
		out[p] = true
	}
	return out
}
