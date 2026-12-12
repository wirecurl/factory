package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"factory/internal/event"
	"factory/internal/github"
	"factory/internal/host"
	"factory/internal/hostapi"
	"factory/internal/repo"
	"factory/internal/vault"
)

// gitState is what the server keeps in memory about GitHub: the list of
// repositories for a while, and when each pull request was last looked at.
type gitState struct {
	mu      sync.Mutex
	repos   []github.Repo
	reposAt time.Time
	reposOf string // the credential the list is for
	pulls   map[string]time.Time
}

// GitView is the Git settings page: the settings and the connected token
// without its secret.
type GitView struct {
	Git    GitConfig         `json:"git"`
	Token  *vault.Credential `json:"token,omitempty"`
	Author host.Author       `json:"author"` // who runs commit as now
	Branch string            `json:"branch"` // an example branch name
}

func (s *Server) gitView() GitView {
	c := s.Config.Get()
	v := GitView{Git: c.Git, Author: s.author(c.Git), Branch: c.Git.Branch("a1b2c3")}
	if s.Vault != nil && c.Git.Credential != "" {
		if cred, ok := s.Vault.Get(c.Git.Credential); ok {
			v.Token = &cred
		}
	}
	return v
}

// author is who runs commit as: the one set, or the token's account.
func (s *Server) author(g GitConfig) host.Author {
	switch {
	case g.AuthorName != "":
		return host.Author{Name: g.AuthorName, Email: g.AuthorEmail}
	case g.Login != "":
		name := g.UserName
		if name == "" {
			name = g.Login
		}
		return host.Author{Name: name, Email: github.User{Login: g.Login, ID: g.UserID}.NoReply()}
	}
	return host.Author{Name: "Factory", Email: "factory@localhost"}
}

func (s *Server) getGit(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.gitView())
}

// GitRequest changes the Git settings. Token is sent once, when it is new;
// RemoveToken disconnects the stored one.
type GitRequest struct {
	Token        string `json:"token,omitempty"`
	RemoveToken  bool   `json:"removeToken,omitempty"`
	AuthorName   string `json:"authorName"`
	AuthorEmail  string `json:"authorEmail"`
	BranchPrefix string `json:"branchPrefix"`
	AnyBranch    bool   `json:"anyBranch"`
	Ready        bool   `json:"ready"`
}

// gh is a GitHub client with the token in the vault, or an error that says
// how to connect one.
func (s *Server) gh(cred string) (*github.Client, vault.Credential, error) {
	if s.Vault == nil {
		return nil, vault.Credential{}, errors.New("this server keeps no credentials")
	}
	c, secret, err := s.Vault.For("github", cred)
	if err != nil {
		return nil, c, errors.New("no GitHub token is connected; add one in Settings, Git")
	}
	return &github.Client{Token: secret, Base: s.GitHubAPI}, c, nil
}

func (s *Server) putGit(w http.ResponseWriter, r *http.Request) {
	var body GitRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<14)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	c := s.Config.Get()
	old := c.Git.Credential
	c.Git.AuthorName, c.Git.AuthorEmail = strings.TrimSpace(body.AuthorName), strings.TrimSpace(body.AuthorEmail)
	c.Git.BranchPrefix, c.Git.AnyBranch, c.Git.Ready = strings.TrimSpace(body.BranchPrefix), body.AnyBranch, body.Ready
	var added *vault.Credential
	body.Token = strings.TrimSpace(body.Token)
	switch {
	case body.Token != "":
		if s.Vault == nil {
			fail(w, http.StatusBadRequest, "this server keeps no credentials, so it cannot keep a GitHub token")
			return
		}
		if vault.GitHubTokenKind(body.Token) == "" {
			fail(w, http.StatusBadRequest, "a GitHub token starts with github_pat_ or ghp_")
			return
		}
		// Try the token first, so a wrong paste shows at once and is not kept.
		u, err := (&github.Client{Token: body.Token, Base: s.GitHubAPI}).User(r.Context())
		if err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
		cred, err := s.Vault.Add("GitHub "+u.Login, vault.GitHubToken, "", body.Token)
		if err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
		added = &cred
		c.Git.Credential, c.Git.Login, c.Git.UserID, c.Git.UserName = cred.ID, u.Login, u.ID, u.Name
	case body.RemoveToken:
		c.Git.Credential, c.Git.Login, c.Git.UserID, c.Git.UserName = "", "", 0, ""
	}
	if err := s.Config.Put(c); err != nil {
		if added != nil {
			_ = s.Vault.Remove(added.ID)
		}
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if old != "" && old != c.Git.Credential {
		_ = s.Vault.Remove(old)
	}
	if added != nil {
		// The new token is the one runs use, also when an older one is the
		// provider's default.
		_, _ = s.Vault.Update(added.ID, nil, true)
	}
	s.git.mu.Lock()
	s.git.repos = nil
	s.git.mu.Unlock()
	writeJSON(w, http.StatusOK, s.gitView())
}

// listRepos lists the repositories the token may push to, kept for a
// minute.
func (s *Server) listRepos(w http.ResponseWriter, r *http.Request) {
	cred := s.Config.Get().Git.Credential
	s.git.mu.Lock()
	if s.git.repos != nil && s.git.reposOf == cred && time.Since(s.git.reposAt) < time.Minute && r.URL.Query().Get("fresh") == "" {
		list := s.git.repos
		s.git.mu.Unlock()
		writeJSON(w, http.StatusOK, list)
		return
	}
	s.git.mu.Unlock()
	gh, _, err := s.gh(cred)
	if err != nil {
		fail(w, http.StatusNotFound, err.Error())
		return
	}
	list, err := gh.Repos(r.Context(), 300)
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	s.git.mu.Lock()
	s.git.repos, s.git.reposAt, s.git.reposOf = list, time.Now(), cred
	s.git.mu.Unlock()
	writeJSON(w, http.StatusOK, list)
}

// newRepo checks the repository and base branch a new run asks for and
// makes the run's repository from them. With a token of the run's own, it
// is checked with that one, and the commits are not by the server token's
// account.
func (s *Server) newRepo(ctx context.Context, name, base string, own *GitHubTokenRequest) (*host.Repo, error) {
	name, err := repo.Parse(name)
	if err != nil {
		return nil, err
	}
	base = strings.TrimSpace(base)
	if base != "" && !repo.ValidBranch(base) {
		return nil, fmt.Errorf("%q is not a branch name", base)
	}
	c := s.Config.Get().Git
	if own != nil {
		info, gh, err := s.checkRunToken(ctx, *own, name)
		if err != nil {
			return nil, err
		}
		if base == "" {
			base = info.DefaultBranch
		}
		a := s.ownAuthor(ctx, c, gh, own.Author)
		return &host.Repo{Name: info.Name, Base: base, Branch: c.Branch("{run}"), Author: &a}, nil
	}
	// With a token, GitHub says whether the repository is there and which
	// branch is its default. Without one, public repositories can still be
	// cloned, but not pushed to.
	if gh, _, err := s.gh(c.Credential); err == nil {
		info, err := gh.Repo(ctx, name)
		if err != nil {
			return nil, err
		}
		name = info.Name
		if base == "" {
			base = info.DefaultBranch
		}
	}
	a := s.author(c)
	return &host.Repo{Name: name, Base: base, Branch: c.Branch("{run}"), Author: &a}, nil
}

// RunGit is a run's repository and where its branch stands.
type RunGit struct {
	Repo   *host.Repo   `json:"repo"`
	Status *repo.Status `json:"status,omitempty"`
	// Error says why the status is missing, e.g. the work state expired.
	Error string `json:"error,omitempty"`
	// Links on GitHub: the branch and the comparison with the base.
	Branch  string `json:"branchUrl"`
	Compare string `json:"compareUrl"`
	// CanPush says the run has a GitHub token: its own, or the server's.
	CanPush bool `json:"canPush"`
	// Saved is what was kept of the work when the work state went.
	Saved *repo.Saved `json:"saved,omitempty"`
}

// savedWork finds what was kept of a run's work in its log.
func (s *Server) savedWork(id string) *repo.Saved {
	f, err := os.Open(s.Store.EventsPath(id))
	if err != nil {
		return nil
	}
	defer f.Close()
	var out *repo.Saved
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		if !strings.Contains(sc.Text(), `"work.saved"`) {
			continue
		}
		var e struct {
			Type string     `json:"type"`
			Data repo.Saved `json:"data"`
		}
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.Type == event.WorkSaved {
			d := e.Data
			out = &d
		}
	}
	return out
}

func (s *Server) runGit(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	run, err := s.Store.Load(id)
	if err != nil {
		fail(w, http.StatusNotFound, "no such run")
		return
	}
	if run.Repo == nil {
		writeJSON(w, http.StatusOK, RunGit{})
		return
	}
	out := RunGit{Repo: run.Repo, Branch: "https://github.com/" + run.Repo.Name + "/tree/" + run.Repo.Branch,
		Compare: "https://github.com/" + run.Repo.Name + "/compare/" + run.Repo.Base + "..." + run.Repo.Branch}
	_, access, err := s.runGH(id)
	out.CanPush = err == nil || access.Own
	if run.State == host.StateExpired {
		out.Saved = s.savedWork(id)
		out.Error = "The run's work state is gone; what was pushed is on GitHub."
	} else if raw, err := s.Fleet.Inspect(r.Context(), id, "git", run.Repo.Base); err != nil {
		out.Error = err.Error()
	} else {
		var st repo.Status
		if err := json.Unmarshal(raw, &st); err != nil {
			out.Error = "the status cannot be read"
		} else {
			out.Status = &st
		}
	}
	if pr := s.refreshPull(r.Context(), run); pr != nil {
		out.Repo.PullRequest = pr
	}
	writeJSON(w, http.StatusOK, out)
}

// refreshPull looks up an open pull request's state on GitHub now and then
// and records a change.
func (s *Server) refreshPull(ctx context.Context, run *host.Run) *host.PullRequest {
	pr := run.Repo.PullRequest
	if pr == nil || pr.State != "open" {
		return nil
	}
	s.git.mu.Lock()
	if s.git.pulls == nil {
		s.git.pulls = map[string]time.Time{}
	}
	if time.Since(s.git.pulls[run.ID]) < 30*time.Second {
		s.git.mu.Unlock()
		return nil
	}
	s.git.pulls[run.ID] = time.Now()
	s.git.mu.Unlock()
	gh, _, err := s.runGH(run.ID)
	if err != nil {
		return nil
	}
	p, err := gh.GetPull(ctx, run.Repo.Name, pr.Number)
	if err != nil || (p.State == pr.State && p.Draft == pr.Draft && p.Title == pr.Title) {
		return nil
	}
	next := *pr
	next.State, next.Draft, next.Title = p.State, p.Draft, p.Title
	if _, err := s.Fleet.SetPullRequest(ctx, run.ID, next); err != nil {
		return nil
	}
	return &next
}

// gitOp commits all changes or pushes the run's branch, for the person
// asking. The sandbox wakes for it if it sleeps.
func (s *Server) gitOp(op string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := s.runID(w, r)
		if !ok {
			return
		}
		var body struct {
			Message string `json:"message"`
		}
		if r.ContentLength != 0 {
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&body); err != nil {
				fail(w, http.StatusBadRequest, "body must be JSON")
				return
			}
		}
		by := ""
		if u, ok := UserFrom(r.Context()); ok {
			by = u.Name
		}
		if op == "push" {
			if _, access, err := s.runGH(id); err != nil {
				failCode(w, tokenStatus(err, http.StatusBadRequest), s.tokenTrouble(id, access, "push", s.repoName(id), err))
				return
			}
		}
		res, err := s.Fleet.Git(r.Context(), id, hostapi.GitRequest{Op: op, Message: body.Message, By: by})
		if err != nil {
			failErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	}
}

// PullRequestRequest opens a pull request from the run's branch. Empty
// fields take their defaults: the run's title, the agent's last summary,
// and the server's draft setting.
type PullRequestRequest struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Draft *bool  `json:"draft"`
}

// openPull pushes the run's branch if it has commits GitHub lacks, then
// opens a pull request from it, or takes up one that is open already.
func (s *Server) openPull(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	var body PullRequestRequest
	if r.ContentLength != 0 {
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
			fail(w, http.StatusBadRequest, "body must be JSON")
			return
		}
	}
	by := ""
	if u, ok := UserFrom(r.Context()); ok {
		by = u.Name
	}
	pr, code, err := s.OpenPullRequest(r.Context(), id, body, by)
	if err != nil {
		failCode(w, code, err)
		return
	}
	writeJSON(w, http.StatusOK, pr)
}

// OpenPullRequest is openPull for any caller, such as the MCP server. It
// returns an HTTP status with its error.
func (s *Server) OpenPullRequest(ctx context.Context, id string, body PullRequestRequest, by string) (*host.PullRequest, int, error) {
	run, err := s.Store.Load(id)
	if err != nil {
		return nil, http.StatusNotFound, errors.New("no such run")
	}
	if run.Repo == nil {
		return nil, http.StatusBadRequest, errors.New("the run has no repository")
	}
	cfg := s.Config.Get()
	gh, access, err := s.runGH(id)
	trouble := func(err error) error { return s.tokenTrouble(id, access, "pull_request", run.Repo.Name, err) }
	if err != nil {
		return nil, tokenStatus(err, http.StatusBadRequest), trouble(err)
	}
	if run.State != host.StateExpired {
		if _, err := s.Fleet.Git(ctx, id, hostapi.GitRequest{Op: "push", By: by}); err != nil {
			return nil, status(err), fmt.Errorf("push: %w", err)
		}
	}
	p, found, err := gh.FindPull(ctx, run.Repo.Name, run.Repo.Branch)
	if err = trouble(err); tokenStatus(err, 0) != 0 {
		return nil, http.StatusConflict, err
	}
	if err == nil && found && p.State == "open" {
		pr := host.PullRequest{Number: p.Number, URL: p.URL, Title: p.Title, State: p.State, Draft: p.Draft, Opened: time.Now().UTC(), By: by}
		if _, err := s.Fleet.SetPullRequest(ctx, id, pr); err != nil {
			return nil, status(err), err
		}
		return &pr, http.StatusOK, nil
	}
	title := strings.TrimSpace(body.Title)
	if title == "" {
		title = run.Title
	}
	if title == "" {
		title = "Changes from Factory run " + run.ID
	}
	text := strings.TrimSpace(body.Body)
	if text == "" {
		text = s.lastSummary(id)
	}
	text += s.pullFooter(run, cfg)
	draft := !cfg.Git.Ready
	if body.Draft != nil {
		draft = *body.Draft
	}
	base := run.Repo.Base
	if base == "" {
		info, err := gh.Repo(ctx, run.Repo.Name)
		if err != nil {
			err = trouble(err)
			return nil, tokenStatus(err, http.StatusBadGateway), err
		}
		base = info.DefaultBranch
	}
	p, err = gh.OpenPull(ctx, run.Repo.Name, github.NewPull{Title: title, Body: strings.TrimSpace(text), Head: run.Repo.Branch, Base: base, Draft: draft})
	if err != nil {
		var ge *github.Error
		if errors.As(err, &ge) && ge.Status == http.StatusUnprocessableEntity && strings.Contains(ge.Message, "No commits") {
			return nil, http.StatusConflict, errors.New("the branch has no commits the base lacks; commit the changes first")
		}
		err = trouble(err)
		return nil, tokenStatus(err, http.StatusBadGateway), err
	}
	pr := host.PullRequest{Number: p.Number, URL: p.URL, Title: p.Title, State: p.State, Draft: p.Draft, Opened: time.Now().UTC(), By: by}
	if _, err := s.Fleet.SetPullRequest(ctx, id, pr); err != nil {
		return nil, status(err), fmt.Errorf("the pull request %s is open, but the run could not record it: %w", p.URL, err)
	}
	return &pr, http.StatusOK, nil
}

// repoName is the run's repository, for messages; "" when it has none.
func (s *Server) repoName(id string) string {
	if run, err := s.Store.Load(id); err == nil && run.Repo != nil {
		return run.Repo.Name
	}
	return ""
}

// lastSummary is what the agent said in its last turn, which it is told
// to end with a summary.
func (s *Server) lastSummary(id string) string {
	f, err := os.Open(s.Store.EventsPath(id))
	if err != nil {
		return ""
	}
	defer f.Close()
	var b strings.Builder
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		var e event.Event
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		switch e.Type {
		case event.UserMessage, event.ToolStarted:
			// Only what follows the last message and the last tool counts.
			b.Reset()
		case event.MessageDelta:
			var t event.Text
			if json.Unmarshal(e.Data, &t) == nil {
				b.WriteString(t.Text)
			}
		}
	}
	text := strings.TrimSpace(b.String())
	if len(text) > 30000 {
		text = text[:30000] + "…"
	}
	return text
}

// pullFooter says where a pull request comes from.
func (s *Server) pullFooter(run *host.Run, cfg Config) string {
	var lines []string
	if cfg.Web.HTTPS && cfg.Web.Domain != "" {
		lines = append(lines, fmt.Sprintf("Made in [Factory run %s](https://%s/runs/%s), started by %s.", run.ID, cfg.Web.Domain, run.ID, run.Owner))
	} else {
		lines = append(lines, fmt.Sprintf("Made in Factory run %s, started by %s.", run.ID, run.Owner))
	}
	if src := run.Source; src != nil {
		ref := strings.TrimSpace(src.Name + " " + src.Ref)
		if src.URL != "" {
			ref = fmt.Sprintf("[%s](%s)", ref, src.URL)
		}
		lines = append(lines, "From "+ref+".")
	}
	return "\n\n---\n" + strings.Join(lines, " ")
}

// getSaved hands out what was kept of a run's work when its work state
// went: the unpushed commits as a Git bundle, the uncommitted changes as a
// patch.
func (s *Server) getSaved(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if name != repo.BundleName && name != repo.PatchName {
		fail(w, http.StatusNotFound, "no such file")
		return
	}
	body, err := s.Fleet.Saved(r.Context(), id, name)
	if err != nil {
		failErr(w, err)
		return
	}
	defer body.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-%s"`, id, name))
	_, _ = io.Copy(w, body)
}
