package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"factory/internal/auth"
	"factory/internal/profile"
)

// putDefaults replaces what the signed-in person's new runs start with: a
// worker profile ("" for the server's default) and options on top of it.
func (s *Server) putDefaults(w http.ResponseWriter, r *http.Request) {
	var d auth.RunDefaults
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&d); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	if d.Profile != "" && !s.workerProfile(d.Profile) {
		fail(w, http.StatusBadRequest, fmt.Sprintf("there is no worker profile %q", d.Profile))
		return
	}
	if len(d.Config) > 16 {
		fail(w, http.StatusBadRequest, "config: at most 16 options")
		return
	}
	u, _ := UserFrom(r.Context())
	u, err := s.Auth.Store.SetDefaults(u.ID, d)
	if err != nil {
		fail(w, authStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, viewOf(u))
}

// personalDefaults applies the signed-in person's defaults to a new run:
// their profile when nothing named one, and their options when the run
// starts from that profile. A profile removed since gives way.
func (s *Server) personalDefaults(r *http.Request, profileID string) (string, map[string]string) {
	u, ok := UserFrom(r.Context())
	if !ok || s.Auth == nil {
		return profileID, nil
	}
	if fresh, found := s.Auth.Store.User(u.ID); found {
		u = fresh
	}
	d := u.Defaults
	if d.Profile != "" && !s.workerProfile(d.Profile) {
		return profileID, nil
	}
	if profileID == "" {
		profileID = d.Profile
	}
	if s.Profiles != nil {
		// Defaults without a profile go with the server's default one.
		mine, err := s.Profiles.Pick(d.Profile, profile.Worker)
		run, err2 := s.Profiles.Pick(profileID, profile.Worker)
		if err != nil || err2 != nil || mine.ID != run.ID {
			return profileID, nil
		}
	}
	return profileID, d.Config
}
