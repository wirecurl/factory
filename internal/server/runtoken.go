package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"factory/internal/event"
	"factory/internal/github"
	"factory/internal/host"
	"factory/internal/vault"
)

// GitHubTokenRequest hands a run a GitHub token of its own, such as a
// GitHub App's installation token: in "github" of a new run, and to renew
// it with PUT /api/runs/{id}/github-token.
type GitHubTokenRequest struct {
	Token     string     `json:"token"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	// Author, for a new run only, is who its commits are by.
	Author *host.Author `json:"author,omitempty"`
}

// Codes of a TokenError.
const (
	CodeTokenExpired = "github_token_expired"
	CodeTokenRefused = "github_token_refused"
)

// TokenError is a run's own GitHub token failing: it expired and no new
// one came, or GitHub refused it.
type TokenError struct {
	Code string
	Err  error
}

func (e *TokenError) Error() string { return e.Err.Error() }
func (e *TokenError) Unwrap() error { return e.Err }

// tokenStatus is the HTTP status for err: 409 for a TokenError, which
// waits on the run's caller, else otherwise.
func tokenStatus(err error, otherwise int) int {
	var te *TokenError
	if errors.As(err, &te) {
		return http.StatusConflict
	}
	return otherwise
}

// runGH is a GitHub client for a run: with the run's own token when its
// caller gave one, else with the server's.
func (s *Server) runGH(runID string) (*github.Client, vault.GitHubAccess, error) {
	if s.Vault == nil {
		return nil, vault.GitHubAccess{}, errors.New("this server keeps no credentials")
	}
	a, err := s.Vault.GitHub(runID, s.Config.Get().Git.Credential)
	var expired *vault.TokenExpiredError
	if errors.As(err, &expired) {
		return nil, a, &TokenError{Code: CodeTokenExpired, Err: err}
	}
	if err != nil {
		return nil, a, err
	}
	return &github.Client{Token: a.Secret, Base: s.GitHubAPI}, a, nil
}

// tokenTrouble tells the run's log when its own token expired or GitHub
// refused it, for use (push, pull_request, api) in repo, and turns the
// refusal into a TokenError. Other errors pass as they are.
func (s *Server) tokenTrouble(runID string, a vault.GitHubAccess, use, repo string, err error) error {
	if err == nil || !a.Own {
		return err
	}
	var expired *vault.TokenExpiredError
	if errors.As(err, &expired) {
		at := expired.At
		s.NoteGitHubToken(runID, event.GitHubTokenExpired, event.GitHubToken{Kind: a.Kind, ExpiresAt: &at, Use: use, Repo: repo})
		return err
	}
	status := refusedStatus(err)
	if status == 0 {
		return err
	}
	s.NoteGitHubToken(runID, event.GitHubTokenRefused, event.GitHubToken{Kind: a.Kind, Use: use, Repo: repo, Status: status, Message: err.Error()})
	return &TokenError{Code: CodeTokenRefused, Err: fmt.Errorf("GitHub refused the run's own token: %w", err)}
}

// refusedStatus is 401 or 403 when GitHub's answer refuses the token
// itself or what it may reach, else 0. A rate limit is no refusal.
func refusedStatus(err error) int {
	var ge *github.Error
	switch {
	case errors.Is(err, github.ErrToken):
		return http.StatusUnauthorized
	case errors.As(err, &ge) && ge.Status == http.StatusForbidden && !strings.Contains(strings.ToLower(ge.Message), "rate limit"):
		return http.StatusForbidden
	}
	return 0
}

// NoteGitHubToken records in the run's log what became of its own GitHub
// token: renewed, or expired or refused, each once per token. The log is
// on the run's host, so it goes there in the background.
func (s *Server) NoteGitHubToken(runID, typ string, d event.GitHubToken) {
	if s.Fleet == nil || s.Vault == nil {
		return
	}
	if typ != event.GitHubTokenRenewed && !s.Vault.FirstNote(runID, typ+" "+strconv.Itoa(d.Status)) {
		return
	}
	base := s.Ctx
	if base == nil {
		base = context.Background()
	}
	e := event.New(typ, d)
	go func() {
		ctx, cancel := context.WithTimeout(base, 30*time.Second)
		defer cancel()
		if err := s.Fleet.Note(ctx, runID, e); err != nil {
			log.Printf("run %s: noting %s: %v", runID, typ, err)
		}
	}()
}

// checkRunToken asks GitHub whether a token handed over for a run reaches
// its repository, and returns the repository as the token sees it.
func (s *Server) checkRunToken(ctx context.Context, t GitHubTokenRequest, repo string) (github.Repo, *github.Client, error) {
	if _, err := vault.CheckRunToken(t.Token, t.ExpiresAt); err != nil {
		return github.Repo{}, nil, err
	}
	gh := &github.Client{Token: strings.TrimSpace(t.Token), Base: s.GitHubAPI}
	info, err := gh.Repo(ctx, repo)
	if status := refusedStatus(err); status != 0 {
		return info, nil, &TokenError{Code: CodeTokenRefused, Err: fmt.Errorf("GitHub refused the token for %s: %w", repo, err)}
	}
	return info, gh, err
}

// gitHubStatus is the HTTP status for an error of a call to GitHub that a
// caller's request needed: 502 when GitHub could not be asked or failed,
// else otherwise.
func gitHubStatus(err error, otherwise int) int {
	var ue *url.Error
	var ge *github.Error
	if errors.As(err, &ue) || (errors.As(err, &ge) && ge.Status >= 500) {
		return http.StatusBadGateway
	}
	return otherwise
}

// checkAuthor checks the author a caller names for a run's commits.
func checkAuthor(a host.Author) (host.Author, error) {
	a.Name, a.Email = strings.TrimSpace(a.Name), strings.TrimSpace(a.Email)
	switch {
	case a.Name == "" || a.Email == "":
		return a, errors.New("author: give both a name and an address")
	case !strings.Contains(a.Email, "@"):
		return a, fmt.Errorf("author: %q is not an address", a.Email)
	case len(a.Name) > 200 || len(a.Email) > 200:
		return a, errors.New("author: name or address is too long")
	case strings.ContainsAny(a.Name+a.Email, "<>\x00\r\n"):
		return a, errors.New("author: name and address cannot hold <, > or line breaks")
	}
	return a, nil
}

// ownAuthor is who a run with a token of its own commits as: the author
// its caller named, the one set for the server, or the account of a token
// that belongs to a person. Never the server token's account: that is not
// who works here.
func (s *Server) ownAuthor(ctx context.Context, g GitConfig, gh *github.Client, want *host.Author) host.Author {
	switch {
	case want != nil:
		return *want
	case g.AuthorName != "":
		return host.Author{Name: g.AuthorName, Email: g.AuthorEmail}
	}
	// An installation token has no account of its own to ask about.
	if vault.GitHubTokenKind(gh.Token) != "installation" {
		if u, err := gh.User(ctx); err == nil {
			name := u.Name
			if name == "" {
				name = u.Login
			}
			return host.Author{Name: name, Email: u.NoReply()}
		}
	}
	return host.Author{Name: "Factory", Email: "factory@localhost"}
}

// tokenView is what the API shows of a run's own token.
func tokenView(t vault.RunToken) *host.GitHubToken {
	return &host.GitHubToken{Kind: t.Kind, ExpiresAt: t.ExpiresAt, Since: t.Set, Expired: t.Expired(time.Now())}
}

// decorate adds to a run what only the central server knows: its place
// in the queue, what is known of its own GitHub token, and its MCP servers
// as they are now, which its host learns with the next turn.
func (s *Server) decorate(run *host.Run) {
	s.Fleet.Decorate(run)
	if s.Projects != nil {
		info := s.Projects.Run(run.ID)
		run.Project, run.Visibility = info.Project, string(info.Visibility)
	}
	if s.Vault != nil {
		if t, ok := s.Vault.RunToken(run.ID); ok {
			run.GitHubToken = tokenView(t)
		}
		run.MCP = s.runMCP(run.ID)
	}
}

// putGitHubToken gives a run a new token of its own, as its caller renews
// a short-lived one: Git requests and GitHub calls use it from the next on,
// and those waiting for it go on.
func (s *Server) putGitHubToken(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	if code, err := s.ownRun(r, id, "give it a GitHub token"); err != nil {
		fail(w, code, err.Error())
		return
	}
	var body GitHubTokenRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<14)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	if body.Author != nil {
		fail(w, http.StatusBadRequest, "author is set when the run starts")
		return
	}
	if s.Vault == nil {
		fail(w, http.StatusBadRequest, "this server keeps no credentials, so it cannot keep a GitHub token")
		return
	}
	run, err := s.Store.Load(id)
	if err != nil {
		fail(w, http.StatusNotFound, "no such run")
		return
	}
	switch {
	case run.Repo == nil:
		fail(w, http.StatusConflict, "the run has no repository")
		return
	case run.State == host.StateExpired:
		fail(w, http.StatusConflict, "the run's work state is gone; it needs no token any more")
		return
	}
	if _, _, err := s.checkRunToken(r.Context(), body, run.Repo.Name); err != nil {
		failCode(w, gitHubStatus(err, http.StatusBadRequest), err)
		return
	}
	t, err := s.Vault.SetRunToken(id, body.Token, body.ExpiresAt)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	by := ""
	if u, ok := UserFrom(r.Context()); ok {
		by = u.Name
	}
	s.NoteGitHubToken(id, event.GitHubTokenRenewed, event.GitHubToken{Kind: t.Kind, ExpiresAt: t.ExpiresAt, By: by})
	writeJSON(w, http.StatusOK, tokenView(t))
}

// dropRunSecrets forgets the GitHub tokens and MCP headers of runs whose
// work state is gone, and of runs that never came to be.
func (s *Server) dropRunSecrets() {
	if s.Vault == nil {
		return
	}
	for _, kept := range []map[string]time.Time{s.Vault.RunTokens(), s.Vault.RunMCPs()} {
		for id, set := range kept {
			run, err := s.Store.Load(id)
			switch {
			case err == nil && run.State != host.StateExpired:
				continue
			case err != nil && (!errors.Is(err, os.ErrNotExist) || time.Since(set) < time.Hour):
				// A run that is starting has its secrets before its record.
				continue
			}
			s.forgetRunSecrets(id)
		}
	}
}

// forgetRunSecrets forgets a run's own GitHub token and its MCP servers.
func (s *Server) forgetRunSecrets(id string) {
	if s.Vault == nil {
		return
	}
	if err := s.Vault.RemoveRunToken(id); err != nil {
		log.Printf("run %s: forgetting its GitHub token: %v", id, err)
	}
	if err := s.Vault.RemoveRunMCP(id); err != nil {
		log.Printf("run %s: forgetting its MCP servers: %v", id, err)
	}
}
