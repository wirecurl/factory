// Package library keeps what agents are given to work with, on the central
// server: skills (instructions an agent loads when a task matches), helpers
// (smaller agents it can hand work to) and the standing instructions of each
// role. Factory ships some of each; all of them can be changed, and shipped
// ones reset to how they came.
//
// Kit turns a profile's choices into the files Claude Code reads: managed
// instructions and permissions it cannot change, and skills and helpers.
package library

import (
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

//go:embed builtin/*.md
var builtinFS embed.FS

// Skill is a set of instructions an agent loads when its description
// matches the task at hand.
type Skill struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Body        string `json:"body"`
	// Builtin names the shipped original, if it is one.
	Builtin string    `json:"builtin,omitempty"`
	Changed bool      `json:"changed"` // differs from the shipped original
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
}

// Helper is a smaller agent the main agent can hand work to, with its own
// instructions, tools and model.
type Helper struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Tools the helper may use; empty means all the main agent has.
	Tools []string `json:"tools,omitempty"`
	// Model: haiku, sonnet, opus, or empty for the main agent's.
	Model   string    `json:"model,omitempty"`
	Body    string    `json:"body"`
	Builtin string    `json:"builtin,omitempty"`
	Changed bool      `json:"changed"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
}

// RoleText is the standing instructions of a role.
type RoleText struct {
	Text string `json:"text"`
	// Default is Factory's own text for the role; Custom says Text differs.
	Default string `json:"default"`
	Custom  bool   `json:"custom"`
}

type file struct {
	Skills  []*Skill          `json:"skills"`
	Helpers []*Helper         `json:"helpers"`
	Roles   map[string]string `json:"roles,omitempty"` // role to its changed text
	// Seeded lists the shipped entries put in once, so a deleted one does
	// not come back.
	Seeded []string `json:"seeded"`
}

// Store keeps the library in a file.
type Store struct {
	path string
	mu   sync.Mutex
	f    file
}

// ErrNotFound means there is no entry with that id.
var ErrNotFound = errors.New("no such entry")

// shipped is one built-in file: front matter fields and body.
type shipped struct {
	fields map[string]string
	body   string
}

func readShipped(name string) (shipped, bool) {
	b, err := builtinFS.ReadFile("builtin/" + name + ".md")
	if err != nil {
		return shipped{}, false
	}
	return parseFrontMatter(string(b)), true
}

// parseFrontMatter reads "key: value" lines between --- markers.
func parseFrontMatter(s string) shipped {
	out := shipped{fields: map[string]string{}}
	rest, ok := strings.CutPrefix(s, "---\n")
	if !ok {
		out.body = strings.TrimSpace(s)
		return out
	}
	head, body, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		out.body = strings.TrimSpace(s)
		return out
	}
	for _, line := range strings.Split(head, "\n") {
		if k, v, ok := strings.Cut(line, ":"); ok {
			out.fields[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	out.body = strings.TrimSpace(body)
	return out
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// builtinHelpers are the helpers Factory ships, by file name.
var builtinHelpers = []string{"scout", "reviewer", "security-reviewer"}

func helperFrom(key string) (*Helper, bool) {
	s, ok := readShipped(key)
	if !ok {
		return nil, false
	}
	return &Helper{Name: s.fields["name"], Description: s.fields["description"], Tools: splitList(s.fields["tools"]),
		Model: s.fields["model"], Body: s.body, Builtin: key}, true
}

// DefaultRoleText is Factory's standing text for a role; the advisor's
// comes from builtin/advisor.md without its leading comment.
func DefaultRoleText(role string) string {
	if role != "advisor" {
		return ""
	}
	s, _ := readShipped("advisor")
	body := s.body
	if strings.HasPrefix(body, "<!--") {
		if _, after, ok := strings.Cut(body, "-->"); ok {
			body = after
		}
	}
	return strings.TrimSpace(body)
}

func newID(prefix string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

// Open loads the library and adds shipped entries it has not had yet.
func Open(path string) (*Store, error) {
	s := &Store{path: path}
	b, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(b, &s.f); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	added := false
	now := time.Now().UTC()
	for _, key := range builtinHelpers {
		if slices.Contains(s.f.Seeded, "helper:"+key) {
			continue
		}
		h, ok := helperFrom(key)
		if !ok {
			continue
		}
		h.ID, h.Created, h.Updated = newID("h-"), now, now
		s.f.Helpers = append(s.f.Helpers, h)
		s.f.Seeded = append(s.f.Seeded, "helper:"+key)
		added = true
	}
	if added || errors.Is(err, os.ErrNotExist) {
		return s, s.saveLocked()
	}
	return s, nil
}

func (s *Store) saveLocked() error {
	b, _ := json.MarshalIndent(s.f, "", "  ")
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// changedFrom says whether a shipped entry differs from its original.
func (h Helper) changedFrom() bool {
	o, ok := helperFrom(h.Builtin)
	if !ok {
		return false
	}
	return h.Name != o.Name || h.Description != o.Description || h.Model != o.Model || h.Body != o.Body ||
		strings.Join(h.Tools, ",") != strings.Join(o.Tools, ",")
}

// Skills returns every skill, by name.
func (s *Store) Skills() []Skill {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Skill, 0, len(s.f.Skills))
	for _, k := range s.f.Skills {
		out = append(out, *k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Helpers returns every helper, by name.
func (s *Store) Helpers() []Helper {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Helper, 0, len(s.f.Helpers))
	for _, h := range s.f.Helpers {
		c := *h
		c.Tools = slices.Clone(h.Tools)
		if c.Builtin != "" {
			c.Changed = c.changedFrom()
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Names of skills and helpers become directory and file names in the
// sandbox, and Claude Code expects them in this form.
var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

func checkName(kind, name string) error {
	if !namePattern.MatchString(name) {
		return fmt.Errorf("%s name %q: lowercase letters, digits and dashes, starting with a letter or digit", kind, name)
	}
	return nil
}

// PutSkill creates (without id) or replaces a skill.
func (s *Store) PutSkill(k Skill) (Skill, error) {
	k.Name, k.Description, k.Body = strings.TrimSpace(k.Name), strings.TrimSpace(k.Description), strings.TrimSpace(k.Body)
	if err := checkName("skill", k.Name); err != nil {
		return Skill{}, err
	}
	if k.Description == "" {
		return Skill{}, errors.New("a skill needs a description: the agent decides by it when to load the skill")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.f.Skills {
		if o.Name == k.Name && o.ID != k.ID {
			return Skill{}, fmt.Errorf("there is a skill named %s already", k.Name)
		}
	}
	now := time.Now().UTC()
	k.Updated = now
	if k.ID == "" {
		k.ID, k.Created = newID("s-"), now
		k.Builtin = ""
		s.f.Skills = append(s.f.Skills, &k)
		return k, s.saveLocked()
	}
	for _, o := range s.f.Skills {
		if o.ID == k.ID {
			k.Created, k.Builtin = o.Created, o.Builtin
			*o = k
			return k, s.saveLocked()
		}
	}
	return Skill{}, ErrNotFound
}

// PutHelper creates (without id) or replaces a helper.
func (s *Store) PutHelper(h Helper) (Helper, error) {
	h.Name, h.Description, h.Body = strings.TrimSpace(h.Name), strings.TrimSpace(h.Description), strings.TrimSpace(h.Body)
	if err := checkName("helper", h.Name); err != nil {
		return Helper{}, err
	}
	if h.Description == "" {
		return Helper{}, errors.New("a helper needs a description: the main agent decides by it when to use the helper")
	}
	if h.Model != "" && !slices.Contains([]string{"haiku", "sonnet", "opus", "inherit"}, h.Model) {
		return Helper{}, errors.New("model: haiku, sonnet, opus, or empty for the main agent's")
	}
	if h.Model == "inherit" {
		h.Model = ""
	}
	var tools []string
	for _, t := range h.Tools {
		if t = strings.TrimSpace(t); t != "" && !slices.Contains(tools, t) {
			tools = append(tools, t)
		}
	}
	h.Tools = tools
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.f.Helpers {
		if o.Name == h.Name && o.ID != h.ID {
			return Helper{}, fmt.Errorf("there is a helper named %s already", h.Name)
		}
	}
	now := time.Now().UTC()
	h.Updated = now
	if h.ID == "" {
		h.ID, h.Created, h.Builtin = newID("h-"), now, ""
		s.f.Helpers = append(s.f.Helpers, &h)
		return h, s.saveLocked()
	}
	for _, o := range s.f.Helpers {
		if o.ID == h.ID {
			h.Created, h.Builtin = o.Created, o.Builtin
			*o = h
			if h.Builtin != "" {
				h.Changed = h.changedFrom()
			}
			return h, s.saveLocked()
		}
	}
	return Helper{}, ErrNotFound
}

// ResetHelper puts a shipped helper back as it came.
func (s *Store) ResetHelper(id string) (Helper, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.f.Helpers {
		if o.ID != id {
			continue
		}
		orig, ok := helperFrom(o.Builtin)
		if !ok {
			return Helper{}, errors.New("this helper was not shipped with Factory")
		}
		orig.ID, orig.Created, orig.Updated = o.ID, o.Created, time.Now().UTC()
		*o = *orig
		return *orig, s.saveLocked()
	}
	return Helper{}, ErrNotFound
}

// Remove deletes a skill or helper.
func (s *Store) Remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := slices.IndexFunc(s.f.Skills, func(k *Skill) bool { return k.ID == id }); i >= 0 {
		s.f.Skills = slices.Delete(s.f.Skills, i, i+1)
		return s.saveLocked()
	}
	if i := slices.IndexFunc(s.f.Helpers, func(h *Helper) bool { return h.ID == id }); i >= 0 {
		s.f.Helpers = slices.Delete(s.f.Helpers, i, i+1)
		return s.saveLocked()
	}
	return ErrNotFound
}

// Roles lists the roles that have standing instructions.
var Roles = []string{"worker", "advisor"}

// Role returns a role's standing instructions.
func (s *Store) Role(role string) RoleText {
	s.mu.Lock()
	defer s.mu.Unlock()
	def := DefaultRoleText(role)
	if t, ok := s.f.Roles[role]; ok {
		return RoleText{Text: t, Default: def, Custom: t != def}
	}
	return RoleText{Text: def, Default: def}
}

// SetRole changes a role's standing instructions; reset goes back to
// Factory's text.
func (s *Store) SetRole(role, text string, reset bool) (RoleText, error) {
	if !slices.Contains(Roles, role) {
		return RoleText{}, fmt.Errorf("no role %q", role)
	}
	s.mu.Lock()
	if s.f.Roles == nil {
		s.f.Roles = map[string]string{}
	}
	if reset || strings.TrimSpace(text) == strings.TrimSpace(DefaultRoleText(role)) {
		delete(s.f.Roles, role)
	} else {
		s.f.Roles[role] = strings.TrimSpace(text)
	}
	err := s.saveLocked()
	s.mu.Unlock()
	return s.Role(role), err
}
