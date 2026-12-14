package host

import (
	"strings"
	"testing"
)

// UseFakeSandboxes lets the tests of package host_test run m: its sandboxes
// are fake runners, Docker answers the given addresses for them in turn, and
// spawned returns how each sandbox was started.
func UseFakeSandboxes(t *testing.T, m *Manager, ips ...string) (spawned func() []string) {
	t.Helper()
	f := newFakeDocker(t)
	f.ips = ips
	m.spawn = f.spawn
	t.Cleanup(func() { m.Shutdown("test finished") })
	return func() []string {
		f.mu.Lock()
		defer f.mu.Unlock()
		out := make([]string, len(f.spawned))
		for i, a := range f.spawned {
			out[i] = strings.Join(a, " ")
		}
		return out
	}
}
