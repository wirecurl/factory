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
	list := s.Profiles.List()
	if s.Library != nil {
		list = profile.MarkChanged(list, s.Library)
	}
	writeJSON(w, http.StatusOK, map[string]any{"profiles": list, "agents": profile.Agents, "roles": s.Profiles.Roles()})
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

// putRole says whether an optional role joins new runs by default.
func (s *Server) putRole(w http.ResponseWriter, r *http.Request) {
	var body profile.RoleSetting
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	if err := s.Profiles.SetRole(r.PathValue("role"), body.On); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.listProfiles(w, r)
}

// runRoles applies a change of roles to what a run has now: a profile id
// turns a role on, "" turns it off, roles not named stay.
func (s *Server) runRoles(runID string, change map[string]string) (map[string]string, error) {
	run, err := s.Store.Load(runID)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for k, v := range run.Roles {
		out[k] = v
	}
	asked := map[string]string{}
	for role, id := range change {
		if id == "" {
			delete(out, role)
		}
		asked[role] = id
	}
	if s.Profiles != nil {
		chosen, err := s.Profiles.Join(asked)
		if err != nil {
			return nil, err
		}
		for role := range asked {
			if id, ok := chosen[role]; ok {
				out[role] = id
			}
		}
	}
	return out, nil
}

// resetProfile puts a shipped profile back as Factory ships it now.
func (s *Server) resetProfile(w http.ResponseWriter, r *http.Request) {
	out, err := s.Profiles.ResetShipped(r.PathValue("id"), s.Library)
	switch {
	case errors.Is(err, profile.ErrNotFound):
		fail(w, http.StatusNotFound, err.Error())
	case err != nil:
		fail(w, http.StatusBadRequest, err.Error())
	default:
		writeJSON(w, http.StatusOK, out)
	}
}
