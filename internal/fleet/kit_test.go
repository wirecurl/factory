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

func TestARunOfAProjectIsToldAboutItsFolder(t *testing.T) {
	f := &Fleet{
		Kit:     func(string) map[string]string { return map[string]string{"CLAUDE.md": "Profile"} },
		Project: func(runID string) string { return map[string]string{"r1": "p_shop"}[runID] },
	}
	if got := f.kit("r1", "", nil)["CLAUDE.md"]; !strings.Contains(got, "/project") || !strings.HasPrefix(got, "Profile") {
		t.Fatalf("in a project: %q", got)
	}
	if got := f.kit("r2", "", nil)["CLAUDE.md"]; got != "Profile" {
		t.Fatalf("without a project: %q", got)
	}
	if p := f.folder("r2"); p == nil || *p != "" {
		t.Fatalf("a run without a project must leave its folder: %v", p)
	}
	f.Project = nil
	if p := f.folder("r1"); p != nil {
		t.Fatalf("without projects the host's choice must stay: %v", *p)
	}
}
