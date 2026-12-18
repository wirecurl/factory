// Package project keeps Factory's projects: workspaces with a name, at most
// one repository, defaults for new runs, instructions every run gets, and
// the people who may work in them. It also keeps which project each run
// belongs to and whether the run is shared with it. Projects are no plan;
// topics and tasks belong to callers.
package project

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Visibility says who sees a run besides its owner and the admins.
type Visibility string

const (
	// Private runs are seen by their owner only.
	Private Visibility = "private"
	// Shared runs are seen by everyone in their project.
	Shared Visibility = "project"
)

// Valid says whether v is a visibility.
func (v Visibility) Valid() bool { return v == Private || v == Shared }

// Limits of what a project holds.
const (
	MaxName         = 80
	MaxInstructions = 20000
	MaxMembers      = 100
)

// Repo is the GitHub repository new runs of a project work in.
type Repo struct {
	Name string `json:"name"`           // owner/name
	Base string `json:"base,omitempty"` // empty: the repository's default branch
}

// Defaults are what new runs of a project start with unless they choose.
type Defaults struct {
	Profile string `json:"profile,omitempty"`
	Host    string `json:"host,omitempty"`
}

// Project is a workspace.
type Project struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Owner and Members are people by id. The owner changes the project;
	// members start runs in it and see what is shared with it.
	Owner         string     `json:"owner"`
	Members       []string   `json:"members"`
	Repo          *Repo      `json:"repo,omitempty"`
	Defaults      Defaults   `json:"defaults"`
	Instructions  string     `json:"instructions,omitempty"`
	RunVisibility Visibility `json:"runVisibility"`
	Created       time.Time  `json:"created"`
	Updated       time.Time  `json:"updated"`
}

// Has says whether a person, by id, is in the project.
func (p Project) Has(person string) bool {
	return person != "" && (p.Owner == person || slices.Contains(p.Members, person))
}

// Check validates what a person may set. It trims the name.
func (p *Project) Check() error {
	p.Name = strings.TrimSpace(p.Name)
	switch {
	case p.Name == "":
		return errors.New("a project needs a name")
	case utf8.RuneCountInString(p.Name) > MaxName:
		return fmt.Errorf("the name is longer than %d characters", MaxName)
	case strings.ContainsAny(p.Name, "\r\n"):
		return errors.New("the name is one line")
	case utf8.RuneCountInString(p.Instructions) > MaxInstructions:
		return fmt.Errorf("the instructions are longer than %d characters", MaxInstructions)
	case !p.RunVisibility.Valid():
		return fmt.Errorf(`runVisibility must be %q or %q`, Private, Shared)
	}
	members := slices.DeleteFunc(slices.Compact(slices.Sorted(slices.Values(p.Members))), func(m string) bool { return m == "" || m == p.Owner })
	if len(members) > MaxMembers {
		return fmt.Errorf("a project has at most %d members", MaxMembers)
	}
	p.Members = members
	return nil
}

func (p *Project) clone() Project {
	c := *p
	c.Members = slices.Clone(p.Members)
	if p.Repo != nil {
		r := *p.Repo
		c.Repo = &r
	}
	return c
}

// RunInfo is what the project store knows of a run.
type RunInfo struct {
	Project    string     `json:"project,omitempty"`
	Visibility Visibility `json:"visibility"`
}

// ErrNotFound is a project that is not there.
var ErrNotFound = errors.New("no such project")

type file struct {
	Projects []*Project         `json:"projects"`
	Runs     map[string]RunInfo `json:"runs"`
	// Migrated is set once the runs from before projects were sorted in.
	Migrated bool `json:"migrated"`
}

// Store keeps the projects and the runs' places in them, in one file.
type Store struct {
	mu   sync.Mutex
	path string
	f    file
}

// Open reads the store at path; a missing file is an empty store.
func Open(path string) (*Store, error) {
	s := &Store{path: path, f: file{Runs: map[string]RunInfo{}}}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &s.f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if s.f.Runs == nil {
		s.f.Runs = map[string]RunInfo{}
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

func newID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "p_" + hex.EncodeToString(b)
}

func (s *Store) findLocked(id string) *Project {
	for _, p := range s.f.Projects {
		if p.ID == id {
			return p
		}
	}
	return nil
}

// List returns every project, oldest first.
func (s *Store) List() []Project {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Project, 0, len(s.f.Projects))
	for _, p := range s.f.Projects {
		out = append(out, p.clone())
	}
	return out
}

// Get returns one project.
func (s *Store) Get(id string) (Project, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.findLocked(id); p != nil {
		return p.clone(), true
	}
	return Project{}, false
}

// Create adds a project. Its id and times are the store's; runs are
// private by default.
func (s *Store) Create(p Project) (Project, error) {
	if p.RunVisibility == "" {
		p.RunVisibility = Private
	}
	if err := p.Check(); err != nil {
		return Project{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p.ID = newID()
	p.Created = time.Now().UTC()
	p.Updated = p.Created
	c := p.clone()
	s.f.Projects = append(s.f.Projects, &c)
	if err := s.saveLocked(); err != nil {
		s.f.Projects = s.f.Projects[:len(s.f.Projects)-1]
		return Project{}, err
	}
	return p, nil
}

// Update changes a project through change, which gets a copy; what it
// leaves is checked and kept. Id, owner and times stay the store's.
func (s *Store) Update(id string, change func(*Project) error) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.findLocked(id)
	if p == nil {
		return Project{}, ErrNotFound
	}
	next := p.clone()
	if err := change(&next); err != nil {
		return Project{}, err
	}
	next.ID, next.Owner, next.Created = p.ID, p.Owner, p.Created
	if err := next.Check(); err != nil {
		return Project{}, err
	}
	next.Updated = time.Now().UTC()
	old := *p
	*p = next.clone()
	if err := s.saveLocked(); err != nil {
		*p = old
		return Project{}, err
	}
	return next, nil
}

// Remove deletes a project. Its runs go on without one and become
// private.
func (s *Store) Remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.f.Projects, func(p *Project) bool { return p.ID == id })
	if i < 0 {
		return ErrNotFound
	}
	s.f.Projects = slices.Delete(s.f.Projects, i, i+1)
	for run, info := range s.f.Runs {
		if info.Project == id {
			delete(s.f.Runs, run)
		}
	}
	return s.saveLocked()
}

// Run is where a run belongs. A run the store does not know has no
// project and is private.
func (s *Store) Run(id string) RunInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	if info, ok := s.f.Runs[id]; ok {
		return info
	}
	return RunInfo{Visibility: Private}
}

// SetRun puts a run into a project, or none, and says who sees it. A run
// without a project is private.
func (s *Store) SetRun(id string, info RunInfo) error {
	if !info.Visibility.Valid() {
		return fmt.Errorf(`visibility must be %q or %q`, Private, Shared)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if info.Project != "" && s.findLocked(info.Project) == nil {
		return ErrNotFound
	}
	if info.Project == "" && info.Visibility == Shared {
		return errors.New("a run without a project is private")
	}
	old, had := s.f.Runs[id]
	if info.Project == "" {
		delete(s.f.Runs, id)
	} else {
		s.f.Runs[id] = info
	}
	if err := s.saveLocked(); err != nil {
		if had {
			s.f.Runs[id] = old
		} else {
			delete(s.f.Runs, id)
		}
		return err
	}
	return nil
}

// ForgetRun drops a run that is gone.
func (s *Store) ForgetRun(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.f.Runs[id]; !ok {
		return nil
	}
	delete(s.f.Runs, id)
	return s.saveLocked()
}
