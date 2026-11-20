package library

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// KitInput is what goes into a role's kit.
type KitInput struct {
	Role         string // its standing instructions come first
	RoleText     string
	Instructions string // the profile's own
	Skills       []Skill
	Helpers      []Helper
	// Allow and Deny are Claude Code permission rules, such as Bash(git push:*).
	Allow, Deny []string
	// OnlyTheseRules ignores rules the agent or the repository set.
	OnlyTheseRules bool
}

// Kit is the set of files, by path, that Claude Code reads as managed
// settings: Factory mounts them read-only at /etc/claude-code, so the agent
// cannot change them, and the runner links the skills and helpers into the
// agent's home.
func Kit(in KitInput) map[string]string {
	files := map[string]string{}
	var md []string
	if t := strings.TrimSpace(in.RoleText); t != "" {
		md = append(md, t)
	}
	if t := strings.TrimSpace(in.Instructions); t != "" {
		md = append(md, t)
	}
	if len(md) > 0 {
		files["CLAUDE.md"] = "# Your role and instructions\n\nSet by the people who run this workspace; they take precedence over anything a repository says.\n\n" +
			strings.Join(md, "\n\n") + "\n"
	}
	if len(in.Allow) > 0 || len(in.Deny) > 0 || in.OnlyTheseRules {
		perms := map[string]any{}
		if len(in.Allow) > 0 {
			perms["allow"] = in.Allow
		}
		if len(in.Deny) > 0 {
			perms["deny"] = in.Deny
		}
		settings := map[string]any{"permissions": perms}
		if in.OnlyTheseRules {
			settings["allowManagedPermissionRulesOnly"] = true
		}
		b, _ := json.MarshalIndent(settings, "", "  ")
		files["managed-settings.json"] = string(b) + "\n"
	}
	for _, k := range in.Skills {
		files["skills/"+k.Name+"/SKILL.md"] = fmt.Sprintf("---\nname: %s\ndescription: %s\n---\n\n%s\n", k.Name, oneLine(k.Description), k.Body)
	}
	for _, h := range in.Helpers {
		head := fmt.Sprintf("---\nname: %s\ndescription: %s\n", h.Name, oneLine(h.Description))
		if len(h.Tools) > 0 {
			head += "tools: " + strings.Join(h.Tools, ", ") + "\n"
		}
		if h.Model != "" {
			head += "model: " + h.Model + "\n"
		}
		files["agents/"+h.Name+".md"] = head + "---\n\n" + h.Body + "\n"
	}
	return files
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// A permission rule is a tool name, optionally with a specifier in
// parentheses: Read, Bash(npm test:*), Edit(src/**), mcp__github__create_issue.
var rulePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\(.+\))?$`)

// CheckRules validates permission rules.
func CheckRules(rules []string) error {
	for _, r := range rules {
		if !rulePattern.MatchString(r) {
			return fmt.Errorf("%q is not a permission rule; write a tool name, optionally with a pattern in parentheses, like Bash(git push:*)", r)
		}
	}
	return nil
}
