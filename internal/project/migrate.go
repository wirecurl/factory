package project

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// Earlier is a run from before projects: its id, the repository it works
// in ("" for none), its owner by id ("" when the name is nobody's now) and
// when it started.
type Earlier struct {
	ID      string
	Repo    string
	Owner   string
	Created time.Time
}

// Migrate sorts the runs from before projects in, once. Every repository
// they worked in becomes a project named after it, owned by whoever
// started its newest run, with everyone who started one of its runs as a
// member. The runs stay private. A repository none of whose runs has a
// known owner, and a run without repository, stay without a project.
func (s *Store) Migrate(runs []Earlier) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f.Migrated {
		return nil
	}
	byRepo := map[string][]Earlier{}
	var order []string
	for _, r := range runs {
		if r.Repo == "" {
			continue
		}
		key := strings.ToLower(r.Repo)
		if _, ok := byRepo[key]; !ok {
			order = append(order, key)
		}
		byRepo[key] = append(byRepo[key], r)
	}
	slices.Sort(order)
	now := time.Now().UTC()
	var made []*Project
	placed := map[string]RunInfo{}
	for _, key := range order {
		list := byRepo[key]
		slices.SortStableFunc(list, func(a, b Earlier) int { return b.Created.Compare(a.Created) })
		i := slices.IndexFunc(list, func(r Earlier) bool { return r.Owner != "" })
		if i < 0 {
			continue
		}
		newest := list[i]
		name := []rune(newest.Repo[strings.LastIndex(newest.Repo, "/")+1:])
		p := &Project{
			ID:            newID(),
			Name:          string(name[:min(len(name), MaxName)]),
			Owner:         newest.Owner,
			Repo:          &Repo{Name: newest.Repo},
			RunVisibility: Private,
			Created:       now,
			Updated:       now,
		}
		in := map[string]bool{newest.Owner: true}
		for _, r := range list {
			placed[r.ID] = RunInfo{Project: p.ID, Visibility: Private}
			// The newest people come first; the rest still see their own runs.
			if r.Owner != "" && !in[r.Owner] && len(p.Members) < MaxMembers {
				in[r.Owner] = true
				p.Members = append(p.Members, r.Owner)
			}
		}
		if err := p.Check(); err != nil {
			return fmt.Errorf("%s: %w", newest.Repo, err)
		}
		made = append(made, p)
	}
	before := len(s.f.Projects)
	s.f.Projects = append(s.f.Projects, made...)
	maps.Copy(s.f.Runs, placed)
	s.f.Migrated = true
	if err := s.saveLocked(); err != nil {
		s.f.Projects = s.f.Projects[:before]
		maps.DeleteFunc(s.f.Runs, func(id string, _ RunInfo) bool { _, ok := placed[id]; return ok })
		s.f.Migrated = false
		return err
	}
	return nil
}
