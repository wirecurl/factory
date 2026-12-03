package host

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"factory/internal/event"
)

// A sandbox's memory is watched in its cgroup on this machine: so that the
// run can be told when it runs short, and so that a sandbox the kernel
// ended for want of memory is reported as such rather than as "exit status
// 137". Under gVisor all of the sandbox's memory, its programs' as well as
// its file cache and tmpfs, is one block on the host that counts in full.

// memEvery is how often a sandbox's memory is read.
const memEvery = 2 * time.Second

// Above memHigh of its limit a sandbox is short of memory; below memOK it
// is fine again.
const (
	memHigh = 0.9
	memOK   = 0.75
)

// memState is what is known about a live sandbox's memory.
type memState struct {
	used, limit, peak int64
	ooms              int64 // oom_kill in memory.events
	high              bool
}

// cgroupRoot is where the cgroup v2 hierarchy is mounted.
var cgroupRoot = "/sys/fs/cgroup"

// cgroupOf finds the cgroup directory of the container's first process.
func cgroupOf(ctx context.Context, container string) (string, error) {
	for {
		out, err := exec.CommandContext(ctx, "docker", "inspect", "-f", "{{.State.Pid}}", container).Output()
		if err == nil {
			if pid, _ := strconv.Atoi(strings.TrimSpace(string(out))); pid > 0 {
				b, err := os.ReadFile(fmt.Sprintf("/proc/%d/cgroup", pid))
				if err != nil {
					return "", err
				}
				return parseCgroup(b)
			}
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// parseCgroup reads the unified hierarchy's path from /proc/<pid>/cgroup.
func parseCgroup(b []byte) (string, error) {
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		if p, ok := strings.CutPrefix(sc.Text(), "0::"); ok {
			return filepath.Join(cgroupRoot, p), nil
		}
	}
	return "", errors.New("no cgroup v2 path; memory is not watched on cgroup v1")
}

// readMemory reads usage, limit (0: none) and OOM kills of a cgroup.
func readMemory(dir string) (used, limit, ooms int64, err error) {
	b, err := os.ReadFile(filepath.Join(dir, "memory.current"))
	if err != nil {
		return 0, 0, 0, err
	}
	used, _ = strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	if b, err := os.ReadFile(filepath.Join(dir, "memory.max")); err == nil {
		limit, _ = strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "memory.events")); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if v, ok := strings.CutPrefix(l, "oom_kill "); ok {
				ooms, _ = strconv.ParseInt(strings.TrimSpace(v), 10, 64)
			}
		}
	}
	return used, limit, ooms, nil
}

// watchMemory follows the sandbox's memory until it ends. On a machine
// without cgroup v2 or without access to it, nothing is watched.
func (sb *sandbox) watchMemory(container string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	go func() {
		<-sb.gone
		cancel()
	}()
	dir, err := cgroupOf(ctx, container)
	cancel()
	if err != nil {
		return
	}
	t := time.NewTicker(memEvery)
	defer t.Stop()
	for {
		used, limit, ooms, err := readMemory(dir)
		if err != nil {
			return
		}
		sb.mu.Lock()
		if sb.closed {
			sb.mu.Unlock()
			return
		}
		sb.noteMemoryLocked(used, limit, ooms)
		sb.mu.Unlock()
		select {
		case <-sb.gone:
			return
		case <-t.C:
		}
	}
}

// noteMemoryLocked keeps a reading and tells the run when the sandbox runs
// short of memory, and when it no longer does.
func (sb *sandbox) noteMemoryLocked(used, limit, ooms int64) {
	m := &sb.mem
	m.used, m.limit, m.ooms = used, limit, ooms
	m.peak = max(m.peak, used)
	if limit <= 0 {
		return
	}
	share := float64(used) / float64(limit)
	switch {
	case !m.high && share >= memHigh:
		m.high = true
		sb.record(event.New(event.SandboxMemory, event.Memory{Level: "high", Used: used, Limit: limit,
			Message: fmt.Sprintf("The sandbox uses %s of its %s memory. When it needs more, the kernel ends it.", Bytes(used), Bytes(limit))}))
	case m.high && share < memOK:
		m.high = false
		sb.record(event.New(event.SandboxMemory, event.Memory{Level: "ok", Used: used, Limit: limit}))
	}
}

// crashLocked says how a sandbox ended that nobody stopped, from how its
// process ended and what was seen of its memory.
func (sb *sandbox) crashLocked(waitErr error) *Crash {
	c := &Crash{Time: time.Now().UTC()}
	code := -1
	var ee *exec.ExitError
	if errors.As(waitErr, &ee) {
		code = ee.ExitCode()
	}
	m := sb.mem
	// The kernel's SIGKILL shows as 137 from docker run. Usage is read
	// every few seconds, so the last reading can be some way below the
	// limit when the sandbox grew fast.
	outOfMemory := m.ooms > 0 || (code == 137 && m.limit > 0 && float64(m.peak) >= 0.8*float64(m.limit))
	switch {
	case outOfMemory:
		c.Cause, c.Limit, c.Peak = "memory", m.limit, max(m.peak, m.limit)
		c.Message = fmt.Sprintf("The sandbox ran out of memory: together, the agent, the app and the Compose services needed more than its limit of %s, and the kernel ended it.", Bytes(m.limit))
	case code == 137:
		c.Cause = "killed"
		c.Message = "The sandbox was killed from outside (exit status 137), by the kernel or a person on the host."
	default:
		c.Cause = "exited"
		c.Message = fmt.Sprintf("The sandbox ended unexpectedly (%v).", waitErr)
	}
	return c
}

// Bytes says a number of bytes the way people read it, as 1.5 GB.
func Bytes(n int64) string {
	const gb, mb = 1 << 30, 1 << 20
	switch {
	case n >= gb:
		s := strconv.FormatFloat(float64(n)/gb, 'f', 1, 64)
		return strings.TrimSuffix(s, ".0") + " GB"
	case n >= mb:
		return strconv.FormatInt(n/mb, 10) + " MB"
	}
	return strconv.FormatInt(n, 10) + " bytes"
}

// SandboxMemory is what a host reports of one awake sandbox, so that the
// central server can tell how much room is left and which sandbox may
// sleep to make more.
type SandboxMemory struct {
	Run   string `json:"run"`
	Used  int64  `json:"used"`
	Peak  int64  `json:"peak"`
	Limit int64  `json:"limit"`
	// Busy: a turn, a question about the code, a commit or push, a
	// handover or the advisor is in progress; such a sandbox is not put to
	// sleep for others.
	Busy bool `json:"busy,omitempty"`
	// App: the app was started and not stopped since.
	App bool `json:"app,omitempty"`
	// Awake: a person set the run to stay awake until put to sleep; it
	// does not sleep to make room for others.
	Awake bool `json:"awake,omitempty"`
	// Since is when the sandbox started, Active when it last had a turn,
	// a visit to its preview or a wake.
	Since  time.Time `json:"since"`
	Active time.Time `json:"active"`
}

// occupiedLocked tells whether the sandbox is doing something for someone
// right now.
func (sb *sandbox) occupiedLocked() bool {
	return sb.busy() || sb.adv.busy || sb.asides > 0 || sb.gitOp != "" || sb.hand.turn != 0 || len(sb.open) > 0
}

// Memory reports the awake sandboxes and what they use.
func (m *Manager) Memory() []SandboxMemory {
	m.mu.Lock()
	live := make([]*sandbox, 0, len(m.live))
	for _, sb := range m.live {
		live = append(live, sb)
	}
	m.mu.Unlock()
	out := []SandboxMemory{}
	for _, sb := range live {
		sb.mu.Lock()
		if !sb.stopping {
			out = append(out, SandboxMemory{Run: sb.run.ID, Used: sb.mem.used, Peak: sb.mem.peak, Limit: sb.mem.limit,
				Busy: sb.occupiedLocked(), App: sb.app, Since: sb.since, Active: sb.active,
				Awake: sb.run.IdleTimeout != nil && *sb.run.IdleTimeout < 0})
		}
		sb.mu.Unlock()
	}
	return out
}

// ErrOccupied means a sandbox was not put to sleep because it is doing
// something for someone.
var ErrOccupied = errors.New("the sandbox is working and stays awake")

// SleepIdle puts the run's sandbox to sleep unless it is doing something
// for someone, and waits until it is gone. A sleeping run is fine.
func (m *Manager) SleepIdle(runID, reason string) error {
	m.mu.Lock()
	sb := m.live[runID]
	m.mu.Unlock()
	if sb == nil {
		return nil
	}
	sb.mu.Lock()
	if sb.occupiedLocked() {
		sb.mu.Unlock()
		return ErrOccupied
	}
	sb.stopLocked(reason)
	sb.mu.Unlock()
	<-sb.gone
	return nil
}
