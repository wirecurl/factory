package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"strings"

	"factory/internal/fleet"
	"factory/internal/profile"
	"factory/internal/project"
	"factory/internal/repo"
)

// ProjectPerson is someone in a project, with their name.
type ProjectPerson struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Owner bool   `json:"owner,omitempty"`
}

// ProjectView is a project as the API shows it: with the names of the
// people in it, the owner first. People who left the server are left out.
type ProjectView struct {
	project.Project
	People []ProjectPerson `json:"people"`
}

func (s *Server) projectView(p project.Project) ProjectView {
	v := ProjectView{Project: p, People: []ProjectPerson{}}
	if v.Members == nil {
		v.Members = []string{}
	}
	for _, id := range append([]string{p.Owner}, p.Members...) {
		name := ""
		if s.Auth != nil {
			u, ok := s.Auth.Store.User(id)
			if !ok {
				continue
			}
			name = u.Name
		}
		v.People = append(v.People, ProjectPerson{ID: id, Name: name, Owner: id == p.Owner})
	}
	return v
}

// projectBody is what a person sets on a project. Left out, a field stays;
// repo "" removes the repository.
type projectBody struct {
	Name          *string             `json:"name"`
	Repo          *string             `json:"repo"`
	Base          *string             `json:"base"`
	Instructions  *string             `json:"instructions"`
	RunVisibility *project.Visibility `json:"runVisibility"`
	Defaults      *project.Defaults   `json:"defaults"`
	Members       *[]string           `json:"members"`
}

// apply puts what the body sets into a project, checking what the project
// store cannot: the repository, the profile, the machine and the people.
func (s *Server) apply(b projectBody, p *project.Project) error {
	if b.Name != nil {
		p.Name = *b.Name
	}
	if b.Instructions != nil {
		p.Instructions = *b.Instructions
	}
	if b.RunVisibility != nil {
		p.RunVisibility = *b.RunVisibility
	}
	if b.Repo != nil {
		old := p.Repo
		p.Repo = nil
		if strings.TrimSpace(*b.Repo) != "" {
			name, err := repo.Parse(*b.Repo)
			if err != nil {
				return err
			}
			p.Repo = &project.Repo{Name: name}
			// Another repository starts from its own default branch.
			if old != nil && strings.EqualFold(old.Name, name) {
				p.Repo.Base = old.Base
			}
		}
	}
	if b.Base != nil {
		base := strings.TrimSpace(*b.Base)
		switch {
		case base == "":
		case p.Repo == nil:
			return errors.New("base is the branch of the project's repository; it has none")
		case !repo.ValidBranch(base):
			return fmt.Errorf("%q is not a branch name", base)
		}
		if p.Repo != nil {
			p.Repo.Base = base
		}
	}
	if b.Defaults != nil {
		d := *b.Defaults
		if d.Profile != "" && !s.workerProfile(d.Profile) {
			return fmt.Errorf("defaults: there is no worker profile %q", d.Profile)
		}
		if d.Host != "" && !s.knownHost(d.Host) {
			return fmt.Errorf("defaults: there is no machine %q", d.Host)
		}
		p.Defaults = d
	}
	if b.Members != nil {
		for _, id := range *b.Members {
			if s.Auth == nil {
				return errors.New("this server has no people to add")
			}
			if _, ok := s.Auth.Store.User(id); !ok {
				return fmt.Errorf("members: there is nobody with the id %q", id)
			}
		}
		p.Members = slices.Clone(*b.Members)
	}
	return nil
}

// applyChecked applies a body and checks the whole project, so that what
// the store refuses afterwards is its own failure, not the person's.
func (s *Server) applyChecked(b projectBody, p *project.Project) error {
	if err := s.apply(b, p); err != nil {
		return err
	}
	return p.Check()
}

// workerProfile says whether a worker profile has this id. A server
// without profiles has none to check.
func (s *Server) workerProfile(id string) bool {
	if s.Profiles == nil {
		return true
	}
	p, err := s.Profiles.Pick(id, profile.Worker)
	return err == nil && p.Role == profile.Worker
}

func (s *Server) knownHost(id string) bool {
	return slices.ContainsFunc(s.Fleet.Hosts(), func(h fleet.HostView) bool { return h.ID == id && h.Removed == nil })
}

func readProjectBody(w http.ResponseWriter, r *http.Request) (projectBody, bool) {
	var b projectBody
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<17)).Decode(&b); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return b, false
	}
	return b, true
}

// withProjects answers 404 on a server that keeps no projects.
func (s *Server) withProjects(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.Projects == nil {
			fail(w, http.StatusNotFound, "this server keeps no projects")
			return
		}
		next(w, r)
	}
}

// listProjects answers the projects the person asking is in; with
// ?scope=all every project, for admins.
func (s *Server) listProjects(w http.ResponseWriter, r *http.Request) {
	all := false
	switch r.URL.Query().Get("scope") {
	case "", "mine":
	case "all":
		if !s.admin(r) {
			fail(w, http.StatusForbidden, "only admins list every project")
			return
		}
		all = true
	default:
		fail(w, http.StatusBadRequest, `scope must be "mine" or "all"`)
		return
	}
	out := []ProjectView{}
	for _, p := range s.Projects.List() {
		if all || s.inProject(r, p) {
			out = append(out, s.projectView(p))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) createProject(w http.ResponseWriter, r *http.Request) {
	b, ok := readProjectBody(w, r)
	if !ok {
		return
	}
	p := project.Project{RunVisibility: project.Private}
	if u, ok := UserFrom(r.Context()); ok {
		p.Owner = u.ID
	}
	if err := s.applyChecked(b, &p); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	p, err := s.Projects.Create(p)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, s.projectView(p))
}

// project finds the project of a request that the person asking may see:
// one they are in, or any for an admin. Others answer as if it did not
// exist.
func (s *Server) project(w http.ResponseWriter, r *http.Request) (project.Project, bool) {
	p, ok := s.Projects.Get(r.PathValue("id"))
	if !ok || !s.admin(r) && !s.inProject(r, p) {
		fail(w, http.StatusNotFound, "no such project")
		return project.Project{}, false
	}
	return p, true
}

func (s *Server) getProject(w http.ResponseWriter, r *http.Request) {
	if p, ok := s.project(w, r); ok {
		writeJSON(w, http.StatusOK, s.projectView(p))
	}
}

func (s *Server) updateProject(w http.ResponseWriter, r *http.Request) {
	p, ok := s.project(w, r)
	if !ok {
		return
	}
	if !s.ownsProject(r, p) {
		fail(w, http.StatusForbidden, "only the project's owner and admins change it")
		return
	}
	b, ok := readProjectBody(w, r)
	if !ok {
		return
	}
	var bad error
	p, err := s.Projects.Update(p.ID, func(p *project.Project) error {
		bad = s.applyChecked(b, p)
		return bad
	})
	switch {
	case bad != nil:
		fail(w, http.StatusBadRequest, bad.Error())
	case errors.Is(err, project.ErrNotFound):
		fail(w, http.StatusNotFound, "no such project")
	case err != nil:
		fail(w, http.StatusInternalServerError, err.Error())
	default:
		writeJSON(w, http.StatusOK, s.projectView(p))
	}
}

// deleteProject removes a project; its runs go on without one.
func (s *Server) deleteProject(w http.ResponseWriter, r *http.Request) {
	p, ok := s.project(w, r)
	if !ok {
		return
	}
	if !s.ownsProject(r, p) {
		fail(w, http.StatusForbidden, "only the project's owner and admins delete it")
		return
	}
	if err := s.Projects.Remove(p.ID); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// placeRun works out where a run goes: into a project the person behind
// the request is in (any, for admins), or none. Without a visibility it
// takes the project's default; a run without a project is private.
func (s *Server) placeRun(r *http.Request, id string, v project.Visibility) (project.RunInfo, *project.Project, error) {
	if v != "" && !v.Valid() {
		return project.RunInfo{}, nil, fmt.Errorf("visibility must be %q or %q", project.Private, project.Shared)
	}
	if id == "" {
		if v == project.Shared {
			return project.RunInfo{}, nil, errors.New("visibility: a run without a project is private")
		}
		return project.RunInfo{Visibility: project.Private}, nil, nil
	}
	if s.Projects == nil {
		return project.RunInfo{}, nil, errors.New("this server keeps no projects")
	}
	p, ok := s.Projects.Get(id)
	if !ok || !s.admin(r) && !s.inProject(r, p) {
		return project.RunInfo{}, nil, fmt.Errorf("project: there is no project %q", id)
	}
	if v == "" {
		v = p.RunVisibility
	}
	return project.RunInfo{Project: p.ID, Visibility: v}, &p, nil
}

// forgetRunProject drops a run's place in its project, for a run that is
// gone or never came to be.
func (s *Server) forgetRunProject(id string) {
	if s.Projects == nil {
		return
	}
	if err := s.Projects.ForgetRun(id); err != nil {
		log.Printf("run %s: forgetting its project: %v", id, err)
	}
}
