// Package profile keeps the agent profiles on the central server: for each
// role, which agent works with which options and which credential. A new
// run starts from a profile; what the caller picks on top overrides it.
package profile

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"factory/internal/library"
)

// Roles an agent can have in a run.
const (
	Worker  = "worker"  // does the work
	Advisor = "advisor" // reads along and gives a second opinion
)

// Optional are the roles beside the worker. Each can join new runs by
// default or not, and every run can turn it on or off.
var Optional = []string{Advisor}

// RoleSetting is how a role takes part in new runs.
type RoleSetting struct {
	// On means new runs get the role's default profile unless they say
	// otherwise. The worker is always on.
	On bool `json:"on"`
}

// Agents a profile can name, and the provider whose credential each needs.
var Agents = []Agent{
	{ID: "claude-code", Name: "Claude Code", Provider: "anthropic"},
}

type Agent struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
}

func agent(id string) (Agent, bool) {
	for _, a := range Agents {
		if a.ID == id {
			return a, true
		}
	}
	return Agent{}, false
}

// Profile is one way to run an agent.
type Profile struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Role  string `json:"role"`
	Agent string `json:"agent"`
	// Config holds the agent's options by id: model, effort, mode and
	// whatever else the agent offers.
	Config map[string]string `json:"config,omitempty"`
	// Credential is the id of the credential to use; empty means the
	// provider's default.
	Credential string `json:"credential,omitempty"`
	// Default marks the profile new runs use for its role.
	Default bool `json:"default"`
	// Instructions say how this profile works, after the role's standing
	// instructions.
	Instructions string `json:"instructions,omitempty"`
	// Skills and Helpers are ids from the library.
	Skills  []string `json:"skills,omitempty"`
	Helpers []string `json:"helpers,omitempty"`
	// Allow and Deny are permission rules for the agent's tools, such as
	// Bash(git push:*). OnlyTheseRules ignores rules from elsewhere.
	Allow          []string `json:"allow,omitempty"`
	Deny           []string `json:"deny,omitempty"`
	OnlyTheseRules bool     `json:"onlyTheseRules,omitempty"`
	// Builtin names the shipped profile this is, Shipped the sum of the
	// shipped version it was last set to; Changed says it differs from what
	// Factory ships now.
	Builtin string `json:"builtin,omitempty"`
	Shipped string `json:"shipped,omitempty"`
	Changed bool   `json:"changed"`
	// For advisors: when they read along, and how much they say.
	Cadence    string    `json:"cadence,omitempty"`    // turn, end
	Strictness string    `json:"strictness,omitempty"` // relaxed, normal, strict
	Created    time.Time `json:"created"`
	Updated    time.Time `json:"updated"`
}

// Provider is the provider of the profile's agent.
func (p Profile) Provider() string {
	a, _ := agent(p.Agent)
	return a.Provider
}

var (
	cadences     = []string{"turn", "end"}
	strictnesses = []string{"relaxed", "normal", "strict"}
)

func (p *Profile) clean() error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return errors.New("a profile needs a name")
	}
	if p.Role != Worker && p.Role != Advisor {
		return fmt.Errorf("role must be %s or %s", Worker, Advisor)
	}
	if _, ok := agent(p.Agent); !ok {
		return fmt.Errorf("unknown agent %q", p.Agent)
	}
	for k, v := range p.Config {
		if k == "" || v == "" {
			delete(p.Config, k)
		}
	}
	p.Instructions = strings.TrimSpace(p.Instructions)
	p.Skills, p.Helpers = tidy(p.Skills), tidy(p.Helpers)
	p.Allow, p.Deny = tidy(p.Allow), tidy(p.Deny)
	if err := library.CheckRules(p.Allow); err != nil {
		return err
	}
	if err := library.CheckRules(p.Deny); err != nil {
		return err
	}
	if p.Role == Advisor {
		if p.Cadence == "" {
			p.Cadence = "turn"
		}
		if p.Strictness == "" {
			p.Strictness = "normal"
		}
		if !slices.Contains(cadences, p.Cadence) {
			return fmt.Errorf("cadence must be one of %s", strings.Join(cadences, ", "))
		}
		if !slices.Contains(strictnesses, p.Strictness) {
			return fmt.Errorf("strictness must be one of %s", strings.Join(strictnesses, ", "))
		}
	} else {
		p.Cadence, p.Strictness = "", ""
	}
	return nil
}

// tidy trims a list and drops empty and repeated entries.
func tidy(in []string) []string {
	var out []string
	for _, v := range in {
		if v = strings.TrimSpace(v); v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// Store keeps the profiles in a file.
type Store struct {
	path   string
	mu     sync.Mutex
	list   []*Profile
	roles  map[string]RoleSetting
	seeded []string
}

type file struct {
	Profiles []*Profile             `json:"profiles"`
	Roles    map[string]RoleSetting `json:"roles"`
	Seeded   []string               `json:"seeded,omitempty"`
}

// ErrNotFound means there is no profile with that id.
var ErrNotFound = errors.New("no such profile")

// Open loads the profiles. A new server starts with one worker profile
// that uses the agent's own defaults.
func Open(path string) (*Store, error) {
	s := &Store{path: path, roles: map[string]RoleSetting{}}
	b, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		// Seed brings the shipped profiles; without them a run still
		// needs a worker.
		now := time.Now().UTC()
		if len(library.ShippedFiles("profiles")) == 0 {
			s.list = []*Profile{{ID: newID(), Name: "Claude Code", Role: Worker, Agent: "claude-code", Default: true, Created: now, Updated: now}}
		}
		return s, s.saveLocked()
	case err != nil:
		return nil, err
	}
	var f file
	if err := json.Unmarshal(b, &f); err != nil {
		// The first version kept only the list.
		if err2 := json.Unmarshal(b, &f.Profiles); err2 != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	s.list = f.Profiles
	s.seeded = f.Seeded
	for k, v := range f.Roles {
		s.roles[k] = v
	}
	return s, nil
}

func newID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "p-" + hex.EncodeToString(b)
}

func (s *Store) saveLocked() error {
	sort.SliceStable(s.list, func(i, j int) bool { return s.list[i].Created.Before(s.list[j].Created) })
	b, _ := json.MarshalIndent(file{Profiles: s.list, Roles: s.roles, Seeded: s.seeded}, "", "  ")
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func clone(p *Profile) Profile {
	c := *p
	c.Config = maps.Clone(p.Config)
	c.Skills, c.Helpers = slices.Clone(p.Skills), slices.Clone(p.Helpers)
	c.Allow, c.Deny = slices.Clone(p.Allow), slices.Clone(p.Deny)
	return c
}

// List returns every profile.
func (s *Store) List() []Profile {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Profile, 0, len(s.list))
	for _, p := range s.list {
		out = append(out, clone(p))
	}
	return out
}

// Pick returns the profile with this id, or the default for the role when
// id is empty.
func (s *Store) Pick(id, role string) (Profile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.list {
		if id != "" && p.ID == id || id == "" && p.Role == role && p.Default {
			return clone(p), nil
		}
	}
	if id == "" {
		return Profile{}, fmt.Errorf("there is no default %s profile; make one in Settings, Agent profiles", role)
	}
	return Profile{}, ErrNotFound
}

// Put creates a profile (without id) or replaces one. The first profile of
// a role, and one marked default, becomes the role's default.
func (s *Store) Put(p Profile) (Profile, error) {
	if err := p.clean(); err != nil {
		return Profile{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	var old *Profile
	if p.ID != "" {
		for _, o := range s.list {
			if o.ID == p.ID {
				old = o
			}
		}
		if old == nil {
			return Profile{}, ErrNotFound
		}
		p.Created, p.Builtin, p.Shipped = old.Created, old.Builtin, old.Shipped
		// A role keeps a default: it moves only to another profile.
		if old.Default && old.Role == p.Role {
			p.Default = true
		}
	} else {
		p.ID, p.Created, p.Builtin, p.Shipped = newID(), now, "", ""
	}
	p.Updated, p.Changed = now, false
	hasDefault := false
	for _, o := range s.list {
		if o.ID != p.ID && o.Role == p.Role && o.Default {
			hasDefault = true
		}
	}
	if !hasDefault {
		p.Default = true
	}
	if p.Default {
		for _, o := range s.list {
			if o.Role == p.Role && o.ID != p.ID {
				o.Default = false
			}
		}
	}
	if old != nil {
		*old = p
		// The old role may have lost its default.
		s.ensureDefaultLocked()
	} else {
		np := p
		s.list = append(s.list, &np)
	}
	return clone(&p), s.saveLocked()
}

// ensureDefaultLocked gives every role that has profiles a default.
func (s *Store) ensureDefaultLocked() {
	for _, role := range []string{Worker, Advisor} {
		var first *Profile
		has := false
		for _, p := range s.list {
			if p.Role != role {
				continue
			}
			if first == nil {
				first = p
			}
			has = has || p.Default
		}
		if first != nil && !has {
			first.Default = true
		}
	}
}

// Remove deletes a profile. The last worker profile stays: runs need one.
func (s *Store) Remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.list, func(p *Profile) bool { return p.ID == id })
	if i < 0 {
		return ErrNotFound
	}
	p := s.list[i]
	if p.Role == Worker {
		n := 0
		for _, o := range s.list {
			if o.Role == Worker {
				n++
			}
		}
		if n == 1 {
			return errors.New("this is the only worker profile; runs need one")
		}
	}
	s.list = slices.Delete(s.list, i, i+1)
	s.ensureDefaultLocked()
	return s.saveLocked()
}

// Roles returns how each optional role takes part in new runs.
func (s *Store) Roles() map[string]RoleSetting {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]RoleSetting{}
	for _, r := range Optional {
		out[r] = s.roles[r]
	}
	return out
}

// SetRole says whether an optional role joins new runs by default.
func (s *Store) SetRole(role string, on bool) error {
	if !slices.Contains(Optional, role) {
		return fmt.Errorf("%q is not a role that can be turned on or off", role)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.roles[role] = RoleSetting{On: on}
	return s.saveLocked()
}

// Join picks the agents beside the worker for a run. asked holds what the
// caller chose, by role: a profile id, or "" for off. A role it does not
// mention follows its setting, with the role's default profile.
func (s *Store) Join(asked map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for role, id := range asked {
		if !slices.Contains(Optional, role) {
			return nil, fmt.Errorf("%q is not a role that can be turned on or off", role)
		}
		if id == "" {
			continue
		}
		p, err := s.Pick(id, role)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", role, err)
		}
		if p.Role != role {
			return nil, fmt.Errorf("%s is a %s profile, not an %s profile", p.Name, p.Role, role)
		}
		out[role] = p.ID
	}
	for role, set := range s.Roles() {
		if _, ok := asked[role]; ok || !set.On {
			continue
		}
		if p, err := s.Pick("", role); err == nil {
			out[role] = p.ID
		}
	}
	return out, nil
}

// sum fingerprints what a shipped profile sets. Default and credential are
// left out: choosing them here is not a change to the profile itself.
func (p Profile) sum() string {
	keys := make([]string, 0, len(p.Config))
	for k := range p.Config {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var cfg []string
	for _, k := range keys {
		cfg = append(cfg, k+"="+p.Config[k])
	}
	parts := []string{p.Name, p.Role, p.Agent, strings.Join(cfg, ";"), p.Instructions, strings.Join(p.Skills, ","),
		strings.Join(p.Helpers, ","), strings.Join(p.Allow, ","), strings.Join(p.Deny, ","),
		fmt.Sprint(p.OnlyTheseRules), p.Cadence, p.Strictness}
	b := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(b[:8])
}

// fromShipped builds a profile from a shipped file, naming skills and
// helpers by their library ids.
func fromShipped(sh library.Shipped, skills, helpers map[string]string) (Profile, error) {
	p := Profile{
		Name: sh.Fields["name"], Role: sh.Fields["role"], Agent: sh.Fields["agent"], Instructions: sh.Body,
		Allow: sh.List("allow"), Deny: sh.List("deny"), OnlyTheseRules: sh.Fields["only-these-rules"] == "true",
		Cadence: sh.Fields["cadence"], Strictness: sh.Fields["strictness"], Builtin: sh.Key,
		Config: map[string]string{},
	}
	if p.Agent == "" {
		p.Agent = "claude-code"
	}
	for _, k := range []string{"model", "effort", "mode"} {
		if v := sh.Fields[k]; v != "" {
			p.Config[k] = v
		}
	}
	for _, name := range sh.List("skills") {
		if id, ok := skills[name]; ok {
			p.Skills = append(p.Skills, id)
		}
	}
	for _, name := range sh.List("helpers") {
		if id, ok := helpers[name]; ok {
			p.Helpers = append(p.Helpers, id)
		}
	}
	if err := p.clean(); err != nil {
		return Profile{}, fmt.Errorf("shipped profile %s: %w", sh.Key, err)
	}
	p.Shipped = p.sum()
	return p, nil
}

// Seed adds the shipped profiles this server has not had yet and brings
// the ones nobody changed here up to date. On a new server the shipped
// defaults become the defaults; on one that has profiles, its own stay.
func (s *Store) Seed(lib *library.Store) error {
	skills, helpers := lib.IDs()
	s.mu.Lock()
	defer s.mu.Unlock()
	fresh := len(s.list) == 0
	now := time.Now().UTC()
	changed := false
	for _, sh := range library.ShippedFiles("profiles") {
		want, err := fromShipped(sh, skills, helpers)
		if err != nil {
			return err
		}
		if i := slices.IndexFunc(s.list, func(p *Profile) bool { return p.Builtin == sh.Key }); i >= 0 {
			p := s.list[i]
			if p.sum() == p.Shipped && p.Shipped != want.Shipped {
				want.ID, want.Created, want.Updated = p.ID, p.Created, now
				want.Default, want.Credential = p.Default, p.Credential
				*p = want
				changed = true
			}
			continue
		}
		if slices.Contains(s.seeded, sh.Key) {
			continue // deleted here
		}
		want.ID, want.Created, want.Updated = newID(), now, now
		want.Default = fresh && sh.Fields["default"] == "true"
		np := want
		s.list = append(s.list, &np)
		s.seeded = append(s.seeded, sh.Key)
		changed = true
	}
	if !changed {
		return nil
	}
	s.ensureDefaultLocked()
	return s.saveLocked()
}

// ResetShipped puts a shipped profile back as Factory ships it now,
// keeping whether it is a default and its credential.
func (s *Store) ResetShipped(id string, lib *library.Store) (Profile, error) {
	skills, helpers := lib.IDs()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.list {
		if p.ID != id {
			continue
		}
		var sh *library.Shipped
		for _, f := range library.ShippedFiles("profiles") {
			if f.Key == p.Builtin {
				sh = &f
			}
		}
		if sh == nil {
			return Profile{}, errors.New("this profile was not shipped with Factory")
		}
		want, err := fromShipped(*sh, skills, helpers)
		if err != nil {
			return Profile{}, err
		}
		want.ID, want.Created, want.Updated = p.ID, p.Created, time.Now().UTC()
		want.Default, want.Credential = p.Default, p.Credential
		*p = want
		return clone(p), s.saveLocked()
	}
	return Profile{}, ErrNotFound
}

// MarkChanged fills in Changed for shipped profiles in a list.
func MarkChanged(list []Profile, lib *library.Store) []Profile {
	skills, helpers := lib.IDs()
	shipped := map[string]string{}
	for _, f := range library.ShippedFiles("profiles") {
		if p, err := fromShipped(f, skills, helpers); err == nil {
			shipped[f.Key] = p.Shipped
		}
	}
	for i := range list {
		if list[i].Builtin != "" {
			list[i].Changed = list[i].sum() != shipped[list[i].Builtin]
		}
	}
	return list
}
