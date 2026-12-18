package server

import (
	"encoding/json"
	"errors"
	"fmt"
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

// switchProfile gives a run's worker another worker profile of the same
// agent, with the profile's options and, where the run's owner may use it,
// its credential. Only the run's owner and admins may: a profile decides the
// agent's rules and credential. It answers with a status for a failure.
func (s *Server) switchProfile(r *http.Request, runID, id string) (int, error) {
	if code, err := s.ownRun(r, runID, "change its profile"); err != nil {
		return code, err
	}
	if s.Profiles == nil {
		return http.StatusNotFound, errors.New("this server has no agent profiles")
	}
	run, err := s.Store.Load(runID)
	if err != nil {
		return http.StatusNotFound, fmt.Errorf("no run %s", runID)
	}
	next, err := s.Profiles.Pick(id, profile.Worker)
	if err != nil || id == "" || next.Role != profile.Worker {
		return http.StatusBadRequest, fmt.Errorf("there is no worker profile %q", id)
	}
	if next.ID == run.Profile {
		return 0, nil
	}
	from := ""
	if run.Profile != "" {
		if cur, err := s.Profiles.Pick(run.Profile, profile.Worker); err == nil {
			// The agent's session goes on with the new profile, so it
			// stays the same agent.
			if cur.Agent != next.Agent {
				return http.StatusBadRequest, fmt.Errorf("%s runs another agent than this run; a run keeps its agent", next.Name)
			}
			from = cur.Name
		}
	}
	if len(next.Config) > 0 {
		if _, err := s.Fleet.SetConfig(r.Context(), runID, next.Config); err != nil {
			return status(err), err
		}
	}
	// The profile's credential gives way when it is gone or not the
	// owner's to use, as for a new run.
	if next.Credential != "" && s.Vault != nil {
		if _, err := s.lendable(next.Credential, run.Owner); err == nil {
			if code, err := s.switchCredential(r, runID, next.Credential); err != nil {
				return code, err
			}
		}
	}
	if _, err := s.Fleet.SetProfile(r.Context(), runID, next.ID, next.Name, from, personName(r)); err != nil {
		return status(err), err
	}
	return 0, nil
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
