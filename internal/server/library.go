package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"factory/internal/library"
)

func (s *Server) getLibrary(w http.ResponseWriter, r *http.Request) {
	if s.Library == nil {
		fail(w, http.StatusNotFound, "this server has no library")
		return
	}
	roles := map[string]library.RoleText{}
	for _, role := range library.Roles {
		roles[role] = s.Library.Role(role)
	}
	writeJSON(w, http.StatusOK, map[string]any{"skills": s.Library.Skills(), "helpers": s.Library.Helpers(), "roles": roles})
}

func libStatus(err error) int {
	if errors.Is(err, library.ErrNotFound) {
		return http.StatusNotFound
	}
	return http.StatusBadRequest
}

func (s *Server) putSkill(w http.ResponseWriter, r *http.Request) {
	var k library.Skill
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&k); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	k.ID = r.PathValue("id")
	out, err := s.Library.PutSkill(k)
	if err != nil {
		fail(w, libStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) putHelper(w http.ResponseWriter, r *http.Request) {
	var h library.Helper
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&h); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	h.ID = r.PathValue("id")
	out, err := s.Library.PutHelper(h)
	if err != nil {
		fail(w, libStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) resetHelper(w http.ResponseWriter, r *http.Request) {
	out, err := s.Library.ResetHelper(r.PathValue("id"))
	if err != nil {
		fail(w, libStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) removeLibraryEntry(w http.ResponseWriter, r *http.Request) {
	if err := s.Library.Remove(r.PathValue("id")); err != nil {
		fail(w, libStatus(err), err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// putRoleText changes a role's standing instructions, or resets them to
// Factory's.
func (s *Server) putRoleText(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text  string `json:"text"`
		Reset bool   `json:"reset"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	out, err := s.Library.SetRole(r.PathValue("role"), body.Text, body.Reset)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}
