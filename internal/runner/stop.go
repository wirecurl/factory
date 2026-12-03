package runner

import (
	"context"
	"os"
	"os/exec"
	"slices"
	"syscall"
	"time"

	"factory/internal/event"
)

// Stopping the app frees what it holds while the sandbox and the agent go
// on: the servers the runner started for it, the servers that listen on a
// port and were started otherwise, such as by the agent in the background,
// and the repository's Compose services, which are stopped, not removed,
// so their data stays. Starting the app again brings all of it back.

// stopGrace is how long the app's processes get to end before they are
// killed.
const stopGrace = 10 * time.Second

// stopper finds the servers that were started outside the runner.
type stopper struct {
	proc   procFS
	agents *pidSet
	self   int
}

// track notes a process group the runner started for the app, with the
// command it runs.
func (s *serviceSet) track(pgid int, command string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.groups == nil {
		s.groups = map[int]string{}
	}
	s.groups[pgid] = command
}

// untrack forgets a process group that ended and tells whether it ended
// because the app was stopped.
func (s *serviceSet) untrack(pgid int) (stopped bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.groups, pgid)
	stopped = s.halted[pgid]
	delete(s.halted, pgid)
	return stopped
}

// stopApp stops the app in the background and reports it with app.stopped.
func (s *serviceSet) stopApp(reason string) {
	go s.stopNow(reason, "", false)
}

// tidy stops what the agent started for its turn once it is over: the
// servers it started itself, and the app when it asked for it. The
// Compose services stay, as they came with the sandbox and the agent's
// tests may need them. When there is nothing of the agent's, it says
// nothing.
func (s *serviceSet) tidy(reason string) {
	go s.stopNow(reason, "agent", true)
}

// stopNow stops the app's servers and those started otherwise, and with
// all of the app its Compose services; with onlyAgent, only what the
// agent started. It reports what it stopped with app.stopped.
func (s *serviceSet) stopNow(reason, by string, onlyAgent bool) event.App {
	s.mu.Lock()
	if s.setupCancel != nil && (!onlyAgent || s.appBy == "agent") {
		s.setupHalted = true
		s.setupCancel()
	}
	if s.halted == nil {
		s.halted = map[int]bool{}
	}
	var stopped []string
	var groups, own []int
	for pgid, command := range s.groups {
		own = append(own, pgid)
		if onlyAgent && s.appBy != "agent" {
			continue
		}
		groups = append(groups, pgid)
		s.halted[pgid] = true
		stopped = append(stopped, command)
	}
	s.mu.Unlock()

	// Servers started otherwise: the process tree of the command that was
	// typed, for each port that is not the sandbox's Docker, the runner or
	// the agent itself.
	var trees []int
	if st := s.stop; st != nil {
		agents := st.agents.snapshot()
		for _, port := range s.listening() {
			if port == event.ForwardPort {
				continue
			}
			chain := st.proc.ownerChain(port, st.self)
			if len(chain) == 0 || st.proc.chainFromDocker(chain) || agents[chain[0]] {
				continue
			}
			command, _, pid := st.proc.starter(port, agents, st.self)
			if pid <= 0 || agents[pid] || pid == st.self || ownGroup(pid, own) || inGroups(st.proc, pid, own) {
				continue
			}
			for _, p := range st.proc.tree(pid) {
				if !slices.Contains(trees, p) && !agents[p] && p != st.self {
					trees = append(trees, p)
				}
			}
			if command != "" && !slices.Contains(stopped, command) {
				stopped = append(stopped, command)
			}
		}
	}
	if onlyAgent && len(groups) == 0 && len(trees) == 0 {
		return event.App{}
	}

	signal := func(sig syscall.Signal) {
		for _, g := range groups {
			_ = syscall.Kill(-g, sig)
		}
		for _, p := range trees {
			_ = syscall.Kill(p, sig)
		}
	}
	signal(syscall.SIGTERM)
	deadline := time.Now().Add(stopGrace)
	for time.Now().Before(deadline) && s.anyAlive(groups, trees) {
		select {
		case <-s.ctx.Done():
			return event.App{}
		case <-time.After(200 * time.Millisecond):
		}
	}
	signal(syscall.SIGKILL)

	compose := false
	if c := s.compose; c != nil && !onlyAgent {
		compose = c.stop()
	}
	if len(groups) > 0 || !onlyAgent {
		s.mu.Lock()
		s.appBy = ""
		s.mu.Unlock()
	}
	slices.Sort(stopped)
	out := event.App{Stopped: stopped, Compose: compose, By: by, Reason: reason, Partial: onlyAgent && len(groups) == 0}
	s.news(event.AppStopped, out)
	return out
}

// inGroups tells whether pid runs in one of the runner's own process
// groups, such as a server a start command of the app spawned.
func inGroups(p procFS, pid int, groups []int) bool {
	g := p.group(pid)
	return g > 0 && slices.Contains(groups, g)
}

// ownGroup tells whether pid leads one of the runner's own groups.
func ownGroup(pid int, groups []int) bool {
	return slices.Contains(groups, pid)
}

// anyAlive tells whether a process of the groups or the trees still runs.
func (s *serviceSet) anyAlive(groups, trees []int) bool {
	for _, g := range groups {
		if syscall.Kill(-g, 0) == nil {
			return true
		}
	}
	for _, p := range trees {
		if syscall.Kill(p, 0) == nil {
			return true
		}
	}
	return false
}

// listening returns the ports that listen in the sandbox.
func (s *serviceSet) listening() []int {
	if s.ports != nil {
		return s.ports()
	}
	return listeningPorts()
}

// tree returns pid and all its descendants.
func (p procFS) tree(pid int) []int {
	children := map[int][]int{}
	for _, q := range p.pids() {
		children[p.parent(q)] = append(children[p.parent(q)], q)
	}
	out := []int{pid}
	for i := 0; i < len(out) && len(out) < 4096; i++ {
		out = append(out, children[out[i]]...)
	}
	return out
}

// stop stops the Compose services, keeping their containers and data, and
// reports whether there were any running to stop.
func (c *composer) stop() bool {
	c.mu.Lock()
	was := c.started
	c.started = false
	c.halted = c.halted || was
	c.mu.Unlock()
	if !was {
		return false
	}
	ctx, cancel := context.WithTimeout(c.ctx, time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "compose", "-f", c.file, "stop")
	cmd.Dir = c.dir
	if f, err := os.OpenFile(c.logDir+"/compose.log", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		defer f.Close()
		cmd.Stdout, cmd.Stderr = f, f
	}
	return cmd.Run() == nil
}

// ensure brings the Compose services up again after the app stopped
// them, before the app starts again.
func (c *composer) ensure() {
	c.mu.Lock()
	again := c.halted && !c.started && !c.inProgress
	c.halted = false
	c.mu.Unlock()
	if again {
		c.start()
	}
}
