package server

import (
	"net/http"
)

// The server's update from Factory's releases. Anyone signed in sees
// whether there is a new version; only admins check now or update.

func (s *Server) getUpdate(w http.ResponseWriter, r *http.Request) {
	if s.Updates == nil {
		fail(w, http.StatusNotFound, "this server does not look for updates (serve --releases \"\")")
		return
	}
	writeJSON(w, http.StatusOK, s.Updates.State())
}

func (s *Server) checkUpdate(w http.ResponseWriter, r *http.Request) {
	if s.Updates == nil {
		fail(w, http.StatusNotFound, "this server does not look for updates")
		return
	}
	_ = s.Updates.Check(r.Context()) // the state carries the error
	writeJSON(w, http.StatusOK, s.Updates.State())
}

func (s *Server) startUpdate(w http.ResponseWriter, r *http.Request) {
	if s.Updates == nil {
		fail(w, http.StatusNotFound, "this server does not look for updates")
		return
	}
	if err := s.Updates.Update(); err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, s.Updates.State())
}
