package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"factory/internal/egress"
	"factory/internal/quota"
	"factory/internal/vault"
)

// credentialView is a credential as the web interface shows it: its
// metadata and, for a subscription, the use of its windows as of now.
type credentialView struct {
	vault.Credential
	// Usage is the newest figure of each window, with its age and source.
	Usage *quota.Usage `json:"usage,omitempty"`
	// OwnerName is the name of the person a personal credential belongs to.
	OwnerName string `json:"ownerName,omitempty"`
	// Factory is what this server's runs used of it lately.
	Factory *Share `json:"factory,omitempty"`
}

func (s *Server) viewOf(c vault.Credential) credentialView {
	v := credentialView{Credential: c, Usage: s.usageOf(c), Factory: s.shareOf(c.ID)}
	if c.Owner != "" && s.Auth != nil {
		if u, ok := s.Auth.Store.User(c.Owner); ok {
			v.OwnerName = u.Name
		}
	}
	return v
}

// usageOf is what is known now of a subscription's windows: the newest
// sample of each, and the latest headers the vault keeps for figures from
// before there was a history.
func (s *Server) usageOf(c vault.Credential) *quota.Usage {
	var samples []quota.Sample
	if s.Quota != nil {
		samples = s.Quota.Latest(c.ID)
	}
	if l := vault.ReadLimits(c.Limits); c.LimitsAt != nil && (l.Five != nil || l.Week != nil) {
		samples = append(samples, quota.Sample{At: *c.LimitsAt, Five: l.Five, Week: l.Week})
	}
	return quota.ViewOf(s.now(), samples...)
}

// now is the clock of the subscriptions' history, so tests can move it.
func (s *Server) now() time.Time {
	if s.Quota != nil && s.Quota.Now != nil {
		return s.Quota.Now()
	}
	return time.Now()
}

// credentialUsage returns a subscription's samples between from and to,
// by default of the last seven days.
func (s *Server) credentialUsage(w http.ResponseWriter, r *http.Request) {
	c, ok := s.Vault.Get(r.PathValue("id"))
	if info, _ := vault.Info(c.Kind); !ok || info.Use != vault.ForAgents {
		fail(w, http.StatusNotFound, vault.ErrNotFound.Error())
		return
	}
	now := s.now().UTC()
	from, to := now.Add(-7*24*time.Hour), now
	for _, p := range []struct {
		name string
		t    *time.Time
	}{{"from", &from}, {"to", &to}} {
		v := r.URL.Query().Get(p.name)
		if v == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			if t, err = time.Parse(time.DateOnly, v); err != nil {
				fail(w, http.StatusBadRequest, p.name+": want a time such as 2026-11-30T14:05:00Z or a day such as 2026-11-30")
				return
			}
		}
		*p.t = t.UTC()
	}
	if to.Before(from) {
		fail(w, http.StatusBadRequest, "to is before from")
		return
	}
	samples, err := s.Quota.Samples(c.ID, from, to)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"credential": c.ID, "from": from, "to": to, "samples": samples, "usage": s.usageOf(c)})
}

// mayLend tells whether a run triggered by the person called owner may use
// a credential. A subscription belongs to one person and is lent only to
// their runs: using someone else's to get around one's own limits is what
// the providers forbid. Kinds that can be shared, and subscriptions given
// to nobody, are lent to anyone.
func (s *Server) mayLend(c vault.Credential, owner string) error {
	info, _ := vault.Info(c.Kind)
	if !info.Personal || c.Owner == "" || s.Auth == nil {
		return nil
	}
	if u, ok := s.Auth.Store.ByName(owner); ok && u.ID == c.Owner {
		return nil
	}
	whose := "someone else"
	if u, ok := s.Auth.Store.User(c.Owner); ok {
		whose = u.Name
	}
	return fmt.Errorf("%s is %s's subscription; only runs %s starts may use it", c.Name, whose, whose)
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
	if s.Quota != nil {
		_ = s.Quota.Forget(r.PathValue("id"))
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
