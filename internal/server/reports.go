package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"factory/internal/auth"
	"factory/internal/quota"
	"factory/internal/vault"
)

// ReportPath is where people's Claude Code sessions report a
// subscription's windows, with a report token.
const ReportPath = "/api/usage/report"

// reportTokenView is a report token as the API shows it: without its hash,
// with the name of the person who made it.
type reportTokenView struct {
	ID         string     `json:"id"`
	Credential string     `json:"credential"`
	User       string     `json:"user,omitempty"`
	UserName   string     `json:"userName,omitempty"`
	Name       string     `json:"name"`
	Hint       string     `json:"hint"`
	Created    time.Time  `json:"created"`
	LastUsed   *time.Time `json:"lastUsed,omitempty"`
}

func (s *Server) tokenView(t quota.ReportToken) reportTokenView {
	v := reportTokenView{ID: t.ID, Credential: t.Credential, User: t.User, Name: t.Name, Hint: t.Hint, Created: t.Created, LastUsed: t.LastUsed}
	if s.Auth != nil {
		if u, ok := s.Auth.Store.User(t.User); ok {
			v.UserName = u.Name
		}
	}
	return v
}

// reportable finds the subscription of a report token request.
func (s *Server) reportable(w http.ResponseWriter, r *http.Request) (vault.Credential, bool) {
	c, ok := s.Vault.Get(r.PathValue("id"))
	if !ok {
		fail(w, http.StatusNotFound, vault.ErrNotFound.Error())
		return c, false
	}
	if c.Kind != vault.ClaudeSubscription {
		fail(w, http.StatusBadRequest, "only a subscription has windows to report")
		return c, false
	}
	return c, true
}

// newReportToken makes a report token for a subscription the caller may
// use: their own, or one given to nobody.
func (s *Server) newReportToken(w http.ResponseWriter, r *http.Request) {
	c, ok := s.reportable(w, r)
	if !ok {
		return
	}
	u, _ := UserFrom(r.Context())
	if err := s.mayLend(c, u.Name); err != nil {
		fail(w, http.StatusForbidden, err.Error())
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	t, secret, err := s.Quota.NewToken(c.ID, u.ID, body.Name)
	if err != nil {
		fail(w, reportStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"token": s.tokenView(t), "secret": secret, "url": ReportPath})
}

// listReportTokens shows a subscription's report tokens: to an admin all,
// to anyone else their own.
func (s *Server) listReportTokens(w http.ResponseWriter, r *http.Request) {
	c, ok := s.reportable(w, r)
	if !ok {
		return
	}
	u, signedIn := UserFrom(r.Context())
	out := []reportTokenView{}
	for _, t := range s.Quota.Tokens(c.ID) {
		if !signedIn || u.Role == auth.Admin || t.User == u.ID {
			out = append(out, s.tokenView(t))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// revokeReportToken removes a report token: its maker's own, or any for
// an admin.
func (s *Server) revokeReportToken(w http.ResponseWriter, r *http.Request) {
	c, ok := s.reportable(w, r)
	if !ok {
		return
	}
	t, found := s.Quota.Token(c.ID, r.PathValue("token"))
	u, signedIn := UserFrom(r.Context())
	if !found || signedIn && u.Role != auth.Admin && t.User != u.ID {
		fail(w, http.StatusNotFound, quota.ErrNoToken.Error())
		return
	}
	if err := s.Quota.RevokeToken(c.ID, t.ID); err != nil {
		fail(w, reportStatus(err), err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// usageReport takes a report from a person's Claude Code session. It is
// authorized by the report token alone, which names the one subscription
// it may report; the person who made the token must still be allowed to
// use that subscription.
func (s *Server) usageReport(w http.ResponseWriter, r *http.Request) {
	secret, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	t, ok := s.Quota.ByToken(secret)
	if !ok {
		fail(w, http.StatusUnauthorized, quota.ErrBadToken.Error())
		return
	}
	c, ok := s.Vault.Get(t.Credential)
	if !ok {
		fail(w, http.StatusUnauthorized, quota.ErrBadToken.Error())
		return
	}
	if s.Auth != nil {
		u, ok := s.Auth.Store.User(t.User)
		if !ok {
			fail(w, http.StatusUnauthorized, quota.ErrBadToken.Error())
			return
		}
		if err := s.mayLend(c, u.Name); err != nil {
			fail(w, http.StatusForbidden, err.Error())
			return
		}
	}
	var rep quota.Report
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&rep); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	if _, err := s.Quota.Accept(t, rep); err != nil {
		if errors.Is(err, quota.ErrTooSoon) {
			w.Header().Set("Retry-After", "60")
		}
		fail(w, reportStatus(err), err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func reportStatus(err error) int {
	var bad *quota.BadReport
	switch {
	case errors.Is(err, quota.ErrOtherCredential):
		return http.StatusForbidden
	case errors.Is(err, quota.ErrTooSoon):
		return http.StatusTooManyRequests
	case errors.Is(err, quota.ErrNoToken):
		return http.StatusNotFound
	case errors.As(err, &bad):
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}

// isReportTokenPath tells whether a path is about a credential's report
// tokens, which people manage for the subscriptions they may use.
func isReportTokenPath(p string) bool {
	parts := strings.Split(p, "/")
	return len(parts) >= 5 && parts[1] == "api" && parts[2] == "credentials" && parts[4] == "report-tokens"
}
