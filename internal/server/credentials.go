package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"time"

	"factory/internal/auth"
	"factory/internal/egress"
	"factory/internal/vault"
)

// credentialView is a credential as the web interface shows it: its
// metadata and, for a subscription, the use of its windows as of now.
type credentialView struct {
	vault.Credential
	Usage *vault.Usage `json:"usage,omitempty"`
	// OwnerName is the name of the person a personal credential belongs to.
	OwnerName string `json:"ownerName,omitempty"`
	// Factory is what this server's runs used of it lately.
	Factory *Share `json:"factory,omitempty"`
}

func (s *Server) viewOf(c vault.Credential) credentialView {
	v := credentialView{Credential: c, Usage: vault.UsageOf(c.Limits, time.Now()), Factory: s.shareOf(c.ID)}
	if c.Owner != "" && s.Auth != nil {
		if u, ok := s.Auth.Store.User(c.Owner); ok {
			v.OwnerName = u.Name
		}
	}
	return v
}

// NotLentError refuses a run a credential its person may not use.
type NotLentError struct{ Reason string }

func (e *NotLentError) Error() string { return e.Reason }

// MayLend tells whether a run of the person called owner may use a
// credential (decision 6 in KONZEPT.md). A subscription is lent only to the
// runs of the person it belongs to: the providers forbid sharing one, and
// one given to nobody is lent to no run. Shared kinds are lent to anyone.
// Without people, as on a server nobody signs in to, everything is lent.
func MayLend(people *auth.Store, c vault.Credential, owner string) error {
	info, _ := vault.Info(c.Kind)
	if !info.Personal || people == nil {
		return nil
	}
	if c.Owner == "" {
		return &NotLentError{fmt.Sprintf("%s is a subscription given to nobody, so no run may use it; give it to the person it belongs to in Settings, Credentials", c.Name)}
	}
	if u, ok := people.ByName(owner); ok && u.ID == c.Owner {
		return nil
	}
	whose := "someone else"
	if u, ok := people.User(c.Owner); ok {
		whose = u.Name
	}
	return &NotLentError{fmt.Sprintf("%s is %s's subscription; only %s's runs may use it", c.Name, whose, whose)}
}

func (s *Server) people() *auth.Store {
	if s.Auth == nil {
		return nil
	}
	return s.Auth.Store
}

func (s *Server) mayLend(c vault.Credential, owner string) error {
	return MayLend(s.people(), c, owner)
}

// lend picks the credential for the agent of a run of owner, as the fleet
// and the egress do: want, else one the run may use.
func (s *Server) lend(owner, want string) (vault.Credential, error) {
	c, _, err := s.Vault.Lend("anthropic", want, func(c vault.Credential) error { return s.mayLend(c, owner) })
	return c, err
}

// lendable checks a credential a caller names for a run of owner.
func (s *Server) lendable(id, owner string) (vault.Credential, error) {
	if s.Vault == nil {
		return vault.Credential{}, errors.New("this server keeps no credentials")
	}
	c, ok := s.Vault.Get(id)
	if info, _ := vault.Info(c.Kind); !ok || info.Use != vault.ForAgents {
		return vault.Credential{}, fmt.Errorf("no credential %q for agents", id)
	}
	return c, s.mayLend(c, owner)
}

// lendStatus is the status for an error of lendable.
func lendStatus(err error) int {
	if errors.As(err, new(*NotLentError)) {
		return http.StatusForbidden
	}
	return http.StatusBadRequest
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
		// Owner, for a personal kind, is the id of the person it belongs to;
		// by default the one who adds it.
		Owner *string `json:"owner"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<14)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	info, _ := vault.Info(body.Kind)
	if info.Use != vault.ForAgents {
		fail(w, http.StatusBadRequest, "DNS tokens are set in Settings, Domains and HTTPS")
		return
	}
	owner := ""
	if info.Personal {
		if u, ok := UserFrom(r.Context()); ok {
			owner = u.ID
		}
		if body.Owner != nil {
			if owner = *body.Owner; !s.isPerson(owner) {
				fail(w, http.StatusBadRequest, "owner: no such person")
				return
			}
		}
	}
	c, err := s.Vault.Add(body.Name, body.Kind, owner, body.Secret)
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
		// Owner gives a personal credential to a person, by id; "" to nobody.
		Owner *string `json:"owner"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	id := r.PathValue("id")
	if body.Owner != nil {
		c, ok := s.Vault.Get(id)
		if !ok {
			fail(w, http.StatusNotFound, vault.ErrNotFound.Error())
			return
		}
		if info, _ := vault.Info(c.Kind); !info.Personal && *body.Owner != "" {
			fail(w, http.StatusBadRequest, "owner: only a subscription belongs to a person; this kind is shared")
			return
		}
		if *body.Owner != "" && !s.isPerson(*body.Owner) {
			fail(w, http.StatusBadRequest, "owner: no such person")
			return
		}
		if _, err := s.Vault.SetOwner(id, *body.Owner); err != nil {
			fail(w, credStatus(err), err.Error())
			return
		}
	}
	c, err := s.Vault.Update(id, body.Name, body.Default)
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
	if s.Meter != nil {
		s.Meter.Forget(r.PathValue("id"))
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

// isPerson tells whether id is someone who may use Factory.
func (s *Server) isPerson(id string) bool {
	if s.Auth == nil {
		return false
	}
	_, ok := s.Auth.Store.User(id)
	return ok
}

func credStatus(err error) int {
	if errors.Is(err, vault.ErrNotFound) {
		return http.StatusNotFound
	}
	return http.StatusBadRequest
}

// getEgress shows the policy and what went out lately: for admins all of
// it, for others what their own runs sent among the latest entries. The
// totals are the server's.
func (s *Server) getEgress(w http.ResponseWriter, r *http.Request) {
	n, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if n <= 0 || n > 1000 {
		n = 200
	}
	runID := r.URL.Query().Get("run")
	if runID != "" {
		if run, err := s.Store.Load(runID); err != nil || !s.sees(r, run) {
			fail(w, http.StatusNotFound, "no such run")
			return
		}
	}
	var entries []egress.Entry
	var totals egress.Totals
	if s.Egress != nil {
		entries, totals = s.Egress.Recent(n, runID)
	}
	if runID == "" && !s.admin(r) {
		runs, err := s.visibleRuns(r)
		if err != nil {
			fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		seen := map[string]bool{}
		for _, run := range runs {
			seen[run.ID] = true
		}
		entries = slices.DeleteFunc(entries, func(e egress.Entry) bool { return !seen[e.Run] })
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
	if err := p.Check(); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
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
