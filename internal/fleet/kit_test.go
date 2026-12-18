package fleet

import (
	"strings"
	"testing"

	"factory/internal/host"
)

func TestARunsInstructionsFollowItsProfilesAndPrecedeTheRepository(t *testing.T) {
	f := &Fleet{
		Kit: func(profile string) map[string]string {
			return map[string]string{"CLAUDE.md": "Profile " + profile, "skills/x/SKILL.md": "x"}
		},
		Instructions: func(runID string) string {
			if runID == "r1" {
				return "  Project notes\n"
			}
			return ""
		},
	}
	got := f.kit("r1", "builder", &host.Repo{Name: "acme/shop", Branch: "factory/r1"})["CLAUDE.md"]
	profile, project, repo := strings.Index(got, "Profile builder"), strings.Index(got, "Project notes"), strings.Index(got, "acme/shop")
	if profile != 0 || project < profile || repo < project {
		t.Fatalf("CLAUDE.md = %q", got)
	}
	// A run without instructions or repository keeps its profile's file.
	if got := f.kit("r2", "builder", nil); got["CLAUDE.md"] != "Profile builder" || got["skills/x/SKILL.md"] != "x" {
		t.Fatalf("without instructions: %v", got)
	}
	// A profile without a file of its own still gets the run's.
	f.Kit = func(string) map[string]string { return nil }
	if got := f.kit("r1", "", nil)["CLAUDE.md"]; got != "Project notes" {
		t.Fatalf("without a profile file: %q", got)
	}
}
