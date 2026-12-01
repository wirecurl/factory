package runner

import (
	"slices"
	"strings"
	"testing"

	"factory/internal/event"
)

func TestAServiceStartsAgainWithWhatItsShellHadSetUp(t *testing.T) {
	base := []string{"HOME=/home/node", "PATH=/usr/bin:/bin", "LANG=C.UTF-8"}
	env := []string{"HOME=/home/node", "PATH=/home/node/.local/bin:/usr/bin:/bin", "LANG=C.UTF-8",
		"LD_LIBRARY_PATH=/home/node/.local/lib", "PWD=/work", "SHLVL=2", "_=/usr/bin/mise",
		"CLAUDE_CODE_SESSION_ID=abc", "CLAUDECODE=1", "ANTHROPIC_BASE_URL=http://x"}
	extra := envBeyond(env, base)
	if want := []string{"PATH=/home/node/.local/bin:/usr/bin:/bin", "LD_LIBRARY_PATH=/home/node/.local/lib"}; !slices.Equal(extra, want) {
		t.Fatalf("beyond %v", extra)
	}
	if got := withEnv(base, extra); !slices.Equal(got, []string{"HOME=/home/node", "LANG=C.UTF-8",
		"PATH=/home/node/.local/bin:/usr/bin:/bin", "LD_LIBRARY_PATH=/home/node/.local/lib"}) {
		t.Fatalf("with %v", got)
	}

	envs := serviceEnv{dir: t.TempDir()}
	must(t, envs.save(3997, "mise run run_server", "/work", extra))
	if got := envs.load(3997, "mise run run_server", "/work"); !slices.Equal(got, extra) {
		t.Fatalf("loaded %v", got)
	}
	// Another command on the port does not get it.
	if got := envs.load(3997, "npm run dev", "/work"); got != nil {
		t.Fatalf("another command got %v", got)
	}

	s, rec := newServices(t)
	s.envs = envs
	dir := t.TempDir()
	must(t, envs.save(3996, "echo $FACTORY_TEST_TOOL", dir, []string{"FACTORY_TEST_TOOL=found"}))
	s.start(event.Command{Type: "service", Port: 3996, Text: "echo $FACTORY_TEST_TOOL", Cwd: dir})
	if exited := rec.waitFor(t, event.ServiceExited); !strings.Contains(exited.Output, "found") {
		t.Fatalf("service.exited = %+v", exited)
	}
}
