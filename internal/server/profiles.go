package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"factory/internal/profile"
)

// listProfiles returns the profiles and what a profile can name.
func (s *Server) listProfiles(w http.ResponseWriter, r *http.Request) {
	if s.Profiles == nil {
		fail(w, http.StatusNotFound, "this server has no agent profiles")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"profiles": s.Profiles.List(), "agents": profile.Agents})
}

func (s *Server) putProfile(w http.ResponseWriter, r *http.Request) {
	if s.Profiles == nil {
		fail(w, http.StatusNotFound, "this server has no agent profiles")
		return
	}
	var p profile.Profile
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&p); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	p.ID = r.PathValue("id")
	if p.Credential != "" && s.Vault != nil {
		c, ok := s.Vault.Get(p.Credential)
		if !ok {
			fail(w, http.StatusBadRequest, "no such credential")
			return
		}
		if c.Provider != p.Provider() {
			fail(w, http.StatusBadRequest, "this credential is for "+c.Provider+", the agent needs one for "+p.Provider())
			return
		}
	}
	out, err := s.Profiles.Put(p)
	switch {
	case errors.Is(err, profile.ErrNotFound):
		fail(w, http.StatusNotFound, err.Error())
	case err != nil:
		fail(w, http.StatusBadRequest, err.Error())
	default:
		writeJSON(w, http.StatusOK, out)
	}
}

func (s *Server) removeProfile(w http.ResponseWriter, r *http.Request) {
	err := s.Profiles.Remove(r.PathValue("id"))
	switch {
	case errors.Is(err, profile.ErrNotFound):
		fail(w, http.StatusNotFound, err.Error())
	case err != nil:
		fail(w, http.StatusConflict, err.Error())
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
