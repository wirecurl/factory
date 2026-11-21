package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"factory/internal/egress"
	"factory/internal/vault"
)

// credentialView is a credential as the web interface shows it: its
// metadata and, for a subscription, the use of its windows as of now.
type credentialView struct {
	vault.Credential
	Usage *vault.Usage `json:"usage,omitempty"`
}

func (s *Server) viewOf(c vault.Credential) credentialView {
	return credentialView{Credential: c, Usage: vault.UsageOf(c.Limits, time.Now())}
}

// Credentials are shown with their metadata only; a secret goes in once
// and never comes back out.
func (s *Server) listCredentials(w http.ResponseWriter, r *http.Request) {
	if s.Vault == nil {
		fail(w, http.StatusNotFound, "this server keeps no credentials")
		return
	}
	// DNS tokens are the server's own and shown with the domains.
	list := []credentialView{}
	for _, c := range s.Vault.List() {
		if info, _ := vault.Info(c.Kind); info.Use == vault.ForAgents {
			list = append(list, s.viewOf(c))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"kinds": vault.KindsFor(vault.ForAgents), "credentials": list})
}

func (s *Server) addCredential(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name   string     `json:"name"`
		Kind   vault.Kind `json:"kind"`
		Secret string     `json:"secret"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<14)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	if info, _ := vault.Info(body.Kind); info.Use != vault.ForAgents {
		fail(w, http.StatusBadRequest, "DNS tokens are set in Settings, Domains and HTTPS")
		return
	}
	c, err := s.Vault.Add(body.Name, body.Kind, "", body.Secret)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	// Test it right away, so a wrong paste shows at once.
	if s.Egress != nil {
		s.Egress.Check(r.Context(), c.ID)
		c, _ = s.Vault.Get(c.ID)
	}
	writeJSON(w, http.StatusCreated, s.viewOf(c))
}

func (s *Server) updateCredential(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name    *string `json:"name"`
		Default bool    `json:"default"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	c, err := s.Vault.Update(r.PathValue("id"), body.Name, body.Default)
	if err != nil {
		fail(w, credStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.viewOf(c))
}

func (s *Server) removeCredential(w http.ResponseWriter, r *http.Request) {
	if err := s.Vault.Remove(r.PathValue("id")); err != nil {
		fail(w, credStatus(err), err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) checkCredential(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.Vault.Get(id); !ok {
		fail(w, http.StatusNotFound, vault.ErrNotFound.Error())
		return
	}
	s.Egress.Check(r.Context(), id)
	c, _ := s.Vault.Get(id)
	writeJSON(w, http.StatusOK, s.viewOf(c))
}

func credStatus(err error) int {
	if errors.Is(err, vault.ErrNotFound) {
		return http.StatusNotFound
	}
	return http.StatusBadRequest
}

// getEgress shows the policy and what went out lately.
func (s *Server) getEgress(w http.ResponseWriter, r *http.Request) {
	n, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if n <= 0 || n > 1000 {
		n = 200
	}
	var entries []egress.Entry
	var totals egress.Totals
	if s.Egress != nil {
		entries, totals = s.Egress.Recent(n, r.URL.Query().Get("run"))
	}
	if entries == nil {
		entries = []egress.Entry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"policy": s.Config.Get().Egress, "defaultAllow": egress.DefaultAllow, "entries": entries, "totals": totals,
	})
}

func (s *Server) putEgressPolicy(w http.ResponseWriter, r *http.Request) {
	var p egress.Policy
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&p); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	c := s.Config.Get()
	c.Egress = p
	if err := s.Config.Put(c); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.getEgress(w, r)
}
