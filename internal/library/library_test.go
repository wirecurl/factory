package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestShippedHelpersComeOnceAndReset(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	hs := s.Helpers()
	if len(hs) != len(ShippedFiles("helpers")) || len(hs) < 3 {
		t.Fatalf("helpers = %d", len(hs))
	}
	var scout Helper
	for _, h := range hs {
		if h.Name == "scout" {
			scout = h
		}
	}
	if scout.Model != "haiku" || scout.Changed || scout.Body == "" || scout.Shipped == "" {
		t.Fatalf("scout = %+v", scout)
	}
	scout.Body = "Look around."
	if changed, err := s.PutHelper(scout); err != nil || !changed.Changed {
		t.Fatalf("changed = %+v %v", changed, err)
	}
	if back, err := s.Reset(scout.ID); err != nil || back.(Helper).Body == "Look around." {
		t.Fatalf("reset = %+v %v", back, err)
	}
	// A deleted shipped helper does not come back.
	if err := s.Remove(scout.ID); err != nil {
		t.Fatal(err)
	}
	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Helpers()) != len(hs)-1 {
		t.Fatalf("after deleting one: %d", len(again.Helpers()))
	}
	if _, err := again.PutSkill(Skill{Name: "Bad Name", Description: "x"}); err == nil {
		t.Fatal("a name with spaces was taken")
	}
}

func TestRoleTextAndKit(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	adv := s.Role("advisor")
	if adv.Custom || !strings.Contains(adv.Text, "second opinion") || strings.Contains(adv.Text, "<!--") {
		t.Fatalf("advisor text = %+v", adv)
	}
	if got, _ := s.SetRole("advisor", "Be brief.", false); !got.Custom || got.Text != "Be brief." {
		t.Fatalf("changed = %+v", got)
	}
	if got, _ := s.SetRole("advisor", "", true); got.Custom {
		t.Fatal("reset kept the change")
	}

	skill, err := s.PutSkill(Skill{Name: "deploy", Description: "How we deploy.\nTwo lines.", Body: "Run make deploy."})
	if err != nil {
		t.Fatal(err)
	}
	kit := Kit(KitInput{RoleText: "Work carefully.", Instructions: "Use pnpm.", Skills: []Skill{skill},
		Helpers: s.Helpers()[:1], Deny: []string{"Bash(git push:*)"}, OnlyTheseRules: true})
	if !strings.Contains(kit["CLAUDE.md"], "Work carefully.\n\nUse pnpm.") {
		t.Fatalf("CLAUDE.md = %q", kit["CLAUDE.md"])
	}
	if !strings.Contains(kit["skills/deploy/SKILL.md"], "description: How we deploy. Two lines.") {
		t.Fatalf("skill = %q", kit["skills/deploy/SKILL.md"])
	}
	if !strings.Contains(kit["managed-settings.json"], `"allowManagedPermissionRulesOnly": true`) ||
		!strings.Contains(kit["managed-settings.json"], "git push") {
		t.Fatalf("settings = %s", kit["managed-settings.json"])
	}
	if len(Kit(KitInput{})) != 0 {
		t.Fatal("an empty profile makes files")
	}
	if CheckRules([]string{"Bash(npm test:*)", "Read", "mcp__github__create_issue"}) != nil || CheckRules([]string{"rm -rf"}) == nil {
		t.Fatal("rule check")
	}
}

func TestUntouchedShippedEntriesFollowFactory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	// Pretend both were shipped with an older text; one was changed here.
	s.mu.Lock()
	for _, h := range s.f.Helpers {
		switch h.Name {
		case "scout":
			h.Body = "old shipped text"
			h.Shipped = h.sum()
		case "reviewer":
			h.Shipped = "an older version"
			h.Body = "changed here"
		}
	}
	_ = s.saveLocked()
	s.mu.Unlock()

	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range again.Helpers() {
		switch h.Name {
		case "scout":
			if h.Body == "old shipped text" || h.Changed {
				t.Fatalf("an untouched helper kept the old text: %+v", h)
			}
		case "reviewer":
			if h.Body != "changed here" || !h.Changed {
				t.Fatalf("a changed helper was overwritten: %+v", h)
			}
		}
	}
}

// The documentation lists the starter set; this keeps it from falling behind.
func TestStarterSetIsDocumented(t *testing.T) {
	doc, err := os.ReadFile("../../docs/reference/starter-set.md")
	if err != nil {
		t.Skip("documentation not found:", err)
	}
	for _, kind := range []string{"profiles", "skills", "helpers"} {
		for _, s := range ShippedFiles(kind) {
			name := s.Fields["name"]
			if !strings.Contains(string(doc), name) {
				t.Errorf("docs/reference/starter-set.md does not mention the shipped %s %q", strings.TrimSuffix(kind, "s"), name)
			}
		}
	}
}
