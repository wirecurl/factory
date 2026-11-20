// Package library keeps what agents are given to work with, on the central
// server: skills (instructions an agent loads when a task matches), helpers
// (smaller agents it can hand work to) and the standing instructions of each
// role. Factory ships a starter set of each, and of agent profiles; all of
// them can be changed, and shipped ones reset to how they came.
//
// Shipped entries stay current: when a new version of Factory brings a new
// text for one that nobody changed here, it takes the new text.
//
// Kit turns a profile's choices into the files Claude Code reads: managed
// instructions and permissions it cannot change, and skills and helpers.
package library

import (
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

//go:embed builtin
var builtinFS embed.FS

// Skill is a set of instructions an agent loads when its description
// matches the task at hand.
type Skill struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Body        string `json:"body"`
	// Builtin names the shipped original, if it is one; Shipped is the sum
	// of the shipped text it was last set to.
	Builtin string    `json:"builtin,omitempty"`
	Shipped string    `json:"shipped,omitempty"`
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
	Shipped string    `json:"shipped,omitempty"`
	Changed bool      `json:"changed"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
}

func (k Skill) sum() string { return sum(k.Name, k.Description, k.Body) }
func (h Helper) sum() string {
	return sum(h.Name, h.Description, strings.Join(h.Tools, ","), h.Model, h.Body)
}

// sum fingerprints the parts of an entry a person can change.
func sum(parts ...string) string {
	b := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(b[:8])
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

// Shipped is one file Factory ships: front matter fields and body.
type Shipped struct {
	Key    string // file name without .md
	Fields map[string]string
	Body   string
}

// List returns a front matter field as a list: "a, b" or "[a, b]".
func (s Shipped) List(field string) []string {
	return splitList(strings.Trim(s.Fields[field], "[]"))
}

// ShippedFiles returns the shipped files of a kind: helpers, skills,
// profiles, roles.
func ShippedFiles(kind string) []Shipped {
	entries, err := fs.ReadDir(builtinFS, "builtin/"+kind)
	if err != nil {
		return nil
	}
	var out []Shipped
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		if s, ok := readShipped(kind, strings.TrimSuffix(e.Name(), ".md")); ok {
			out = append(out, s)
		}
	}
	return out
}

func readShipped(kind, key string) (Shipped, bool) {
	b, err := builtinFS.ReadFile(path.Join("builtin", kind, key+".md"))
	if err != nil {
		return Shipped{}, false
	}
	s := parseFrontMatter(string(b))
	s.Key = key
	return s, true
}

// parseFrontMatter reads "key: value" lines between --- markers. A leading
// HTML comment, a note for whoever edits the file, is dropped from the body.
func parseFrontMatter(s string) Shipped {
	out := Shipped{Fields: map[string]string{}}
	body := s
	if rest, ok := strings.CutPrefix(s, "---\n"); ok {
		if head, b, ok := strings.Cut(rest, "\n---\n"); ok {
			for _, line := range strings.Split(head, "\n") {
				if k, v, ok := strings.Cut(line, ":"); ok {
					out.Fields[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"`)
				}
			}
			body = b
		}
	}
	body = strings.TrimSpace(body)
	if strings.HasPrefix(body, "<!--") {
		if _, after, ok := strings.Cut(body, "-->"); ok {
			body = after
		}
	}
	out.Body = strings.TrimSpace(body)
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

func helperFrom(key string) (*Helper, bool) {
	s, ok := readShipped("helpers", key)
	if !ok {
		return nil, false
	}
	h := &Helper{Name: s.Fields["name"], Description: s.Fields["description"], Tools: s.List("tools"),
		Model: s.Fields["model"], Body: s.Body, Builtin: key}
	if h.Name == "" {
		h.Name = key
	}
	h.Shipped = h.sum()
	return h, true
}

func skillFrom(key string) (*Skill, bool) {
	s, ok := readShipped("skills", key)
	if !ok {
		return nil, false
	}
	k := &Skill{Name: s.Fields["name"], Description: s.Fields["description"], Body: s.Body, Builtin: key}
	if k.Name == "" {
		k.Name = key
	}
	k.Shipped = k.sum()
	return k, true
}

// DefaultRoleText is Factory's standing text for a role.
func DefaultRoleText(role string) string {
	s, _ := readShipped("roles", role)
	return s.Body
}

func newID(prefix string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

// Open loads the library, adds shipped entries it has not had yet, and
// brings shipped entries nobody changed up to date.
func Open(path string) (*Store, error) {
	s := &Store{path: path}
	b, err := os.ReadFile(path)
	fresh := errors.Is(err, os.ErrNotExist)
	switch {
	case fresh:
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(b, &s.f); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	if s.syncShipped(time.Now().UTC()) || fresh {
		return s, s.saveLocked()
	}
	return s, nil
}

// syncShipped seeds and updates shipped skills and helpers; it reports
// whether anything changed.
func (s *Store) syncShipped(now time.Time) bool {
	changed := false
	for _, sh := range ShippedFiles("helpers") {
		orig, _ := helperFrom(sh.Key)
		if i := slices.IndexFunc(s.f.Helpers, func(h *Helper) bool { return h.Builtin == sh.Key }); i >= 0 {
			h := s.f.Helpers[i]
			if h.Shipped == "" { // from before entries kept their shipped sum
				h.Shipped, changed = h.sum(), true
			}
			// Untouched here, and Factory's text moved on: take the new one.
			if h.sum() == h.Shipped && h.Shipped != orig.Shipped {
				orig.ID, orig.Created, orig.Updated = h.ID, h.Created, now
				*h = *orig
				changed = true
			}
			continue
		}
		if slices.Contains(s.f.Seeded, "helper:"+sh.Key) {
			continue // deleted here
		}
		orig.ID, orig.Created, orig.Updated = newID("h-"), now, now
		s.f.Helpers = append(s.f.Helpers, orig)
		s.f.Seeded = append(s.f.Seeded, "helper:"+sh.Key)
		changed = true
	}
	for _, sh := range ShippedFiles("skills") {
		orig, _ := skillFrom(sh.Key)
		if i := slices.IndexFunc(s.f.Skills, func(k *Skill) bool { return k.Builtin == sh.Key }); i >= 0 {
			k := s.f.Skills[i]
			if k.sum() == k.Shipped && k.Shipped != orig.Shipped {
				orig.ID, orig.Created, orig.Updated = k.ID, k.Created, now
				*k = *orig
				changed = true
			}
			continue
		}
		if slices.Contains(s.f.Seeded, "skill:"+sh.Key) {
			continue
		}
		// A skill of the same name made here wins; the shipped one waits.
		if slices.ContainsFunc(s.f.Skills, func(k *Skill) bool { return k.Name == orig.Name }) {
			continue
		}
		orig.ID, orig.Created, orig.Updated = newID("s-"), now, now
		s.f.Skills = append(s.f.Skills, orig)
		s.f.Seeded = append(s.f.Seeded, "skill:"+sh.Key)
		changed = true
	}
	return changed
}

func (s *Store) saveLocked() error {
	b, _ := json.MarshalIndent(s.f, "", "  ")
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Skills returns every skill, by name.
func (s *Store) Skills() []Skill {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Skill, 0, len(s.f.Skills))
	for _, k := range s.f.Skills {
		c := *k
		if c.Builtin != "" {
			if o, ok := skillFrom(c.Builtin); ok {
				c.Changed = c.sum() != o.Shipped
			}
		}
		out = append(out, c)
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
			if o, ok := helperFrom(c.Builtin); ok {
				c.Changed = c.sum() != o.Shipped
			}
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
	k.Updated, k.Changed = now, false
	if k.ID == "" {
		k.ID, k.Created, k.Builtin, k.Shipped = newID("s-"), now, "", ""
		s.f.Skills = append(s.f.Skills, &k)
		return k, s.saveLocked()
	}
	for _, o := range s.f.Skills {
		if o.ID == k.ID {
			k.Created, k.Builtin, k.Shipped = o.Created, o.Builtin, o.Shipped
			*o = k
			if k.Builtin != "" {
				k.Changed = k.sum() != k.Shipped
			}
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
	h.Updated, h.Changed = now, false
	if h.ID == "" {
		h.ID, h.Created, h.Builtin, h.Shipped = newID("h-"), now, "", ""
		s.f.Helpers = append(s.f.Helpers, &h)
		return h, s.saveLocked()
	}
	for _, o := range s.f.Helpers {
		if o.ID == h.ID {
			h.Created, h.Builtin, h.Shipped = o.Created, o.Builtin, o.Shipped
			*o = h
			if h.Builtin != "" {
				h.Changed = h.sum() != h.Shipped
			}
			return h, s.saveLocked()
		}
	}
	return Helper{}, ErrNotFound
}

// Reset puts a shipped skill or helper back as Factory ships it now.
func (s *Store) Reset(id string) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	for _, o := range s.f.Helpers {
		if o.ID != id {
			continue
		}
		orig, ok := helperFrom(o.Builtin)
		if !ok {
			return nil, errors.New("this helper was not shipped with Factory")
		}
		orig.ID, orig.Created, orig.Updated = o.ID, o.Created, now
		*o = *orig
		return *orig, s.saveLocked()
	}
	for _, o := range s.f.Skills {
		if o.ID != id {
			continue
		}
		orig, ok := skillFrom(o.Builtin)
		if !ok {
			return nil, errors.New("this skill was not shipped with Factory")
		}
		orig.ID, orig.Created, orig.Updated = o.ID, o.Created, now
		*o = *orig
		return *orig, s.saveLocked()
	}
	return nil, ErrNotFound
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

// IDs maps names of skills and helpers to their ids, for shipped profiles
// that name them.
func (s *Store) IDs() (skills, helpers map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	skills, helpers = map[string]string{}, map[string]string{}
	for _, k := range s.f.Skills {
		skills[k.Name] = k.ID
	}
	for _, h := range s.f.Helpers {
		helpers[h.Name] = h.ID
	}
	return skills, helpers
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
// Factory's text, which then follows Factory's updates again.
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
