package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"factory/internal/hooks"
)

func (s *Server) listHooks(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"hooks": s.Hooks.List(), "events": hooks.Events, "deliveries": s.Hooks.Deliveries("")})
}

func (s *Server) addHook(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name   string   `json:"name"`
		URL    string   `json:"url"`
		Events []string `json:"events"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<14)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	by := ""
	if u, ok := UserFrom(r.Context()); ok {
		by = u.Name
	}
	h, err := s.Hooks.Add(body.Name, body.URL, body.Events, by)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	// The secret is shown this once.
	writeJSON(w, http.StatusCreated, h)
}

func hookStatus(err error) int {
	if errors.Is(err, hooks.ErrNotFound) {
		return http.StatusNotFound
	}
	return http.StatusBadRequest
}

func (s *Server) updateHook(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name   *string  `json:"name"`
		URL    *string  `json:"url"`
		Events []string `json:"events"`
		Active *bool    `json:"active"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<14)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	h, err := s.Hooks.Update(r.PathValue("id"), body.Name, body.URL, body.Events, body.Active)
	if err != nil {
		fail(w, hookStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, h)
}

func (s *Server) removeHook(w http.ResponseWriter, r *http.Request) {
	if err := s.Hooks.Remove(r.PathValue("id")); err != nil {
		fail(w, hookStatus(err), err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) testHook(w http.ResponseWriter, r *http.Request) {
	d, err := s.Hooks.Test(r.PathValue("id"))
	if err != nil {
		fail(w, hookStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, d)
}
