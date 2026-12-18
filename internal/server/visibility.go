package server

import (
	"net/http"
	"strings"

	"factory/internal/auth"
	"factory/internal/host"
	"factory/internal/project"
)

// admin says whether the person behind a request is an admin. A server
// without sign-in has only admins.
func (s *Server) admin(r *http.Request) bool {
	if s.Auth == nil {
		return true
	}
	u, ok := UserFrom(r.Context())
	return ok && u.Role == auth.Admin
}

// mine says whether a run is one of the person behind a request: the runs
// they started. These are the runs they are shown unless they ask for all.
func (s *Server) mine(r *http.Request, run *host.Run) bool {
	if s.Auth == nil {
		return true
	}
	u, ok := UserFrom(r.Context())
	return ok && strings.EqualFold(u.Name, run.Owner)
}

// shared says whether a run is shared with a project the person behind a
// request is in.
func (s *Server) shared(r *http.Request, run *host.Run) bool {
	if s.Projects == nil {
		return false
	}
	info := s.Projects.Run(run.ID)
	if info.Visibility != project.Shared {
		return false
	}
	p, ok := s.Projects.Get(info.Project)
	return ok && s.inProject(r, p)
}

// listed says whether a run is in the list of the person behind a request
// unless they ask for all: their own, and those shared with them.
func (s *Server) listed(r *http.Request, run *host.Run) bool {
	return s.mine(r, run) || s.shared(r, run)
}

// sees says whether the person behind a request may see a run: what is
// listed for them, and as an admin every run.
func (s *Server) sees(r *http.Request, run *host.Run) bool {
	return s.admin(r) || s.listed(r, run)
}

// inProject says whether the person behind a request is in a project.
func (s *Server) inProject(r *http.Request, p project.Project) bool {
	if s.Auth == nil {
		return true
	}
	u, ok := UserFrom(r.Context())
	return ok && p.Has(u.ID)
}

// ownsProject says whether the person behind a request may change a
// project: its owner, and admins.
func (s *Server) ownsProject(r *http.Request, p project.Project) bool {
	if s.admin(r) {
		return true
	}
	u, ok := UserFrom(r.Context())
	return ok && p.Owner == u.ID
}

// visibleRuns are the runs the person behind a request may see.
func (s *Server) visibleRuns(r *http.Request) ([]*host.Run, error) {
	all, err := s.Store.List()
	if err != nil {
		return nil, err
	}
	out := all[:0]
	for _, run := range all {
		if s.sees(r, run) {
			out = append(out, run)
		}
	}
	return out, nil
}

// seen guards a route of one run: a run the person may not see answers as
// if it did not exist, so its id gives nothing away.
func (s *Server) seen(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := s.runID(w, r)
		if !ok {
			return
		}
		run, err := s.Store.Load(id)
		if err != nil || !s.sees(r, run) {
			fail(w, http.StatusNotFound, "no such run")
			return
		}
		next(w, r)
	}
}
