package server

import (
	"net/http"
	"strings"

	"factory/internal/auth"
	"factory/internal/host"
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

// sees says whether the person behind a request may see a run: their own,
// and as an admin every run.
func (s *Server) sees(r *http.Request, run *host.Run) bool {
	return s.admin(r) || s.mine(r, run)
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
