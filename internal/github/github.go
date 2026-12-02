// Package github is the little of GitHub's REST API the central server
// uses: who a token belongs to, which repositories it reaches, and pull
// requests. Agents never call it; they have no token.
package github

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// API is GitHub's API address.
const API = "https://api.github.com"

// Client calls GitHub with a token.
type Client struct {
	Token string
	// Base overrides the API address, for tests.
	Base string
	HTTP *http.Client
}

// Error is an answer from GitHub that is not a success.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return fmt.Sprintf("GitHub answered %d: %s", e.Status, e.Message) }

// ErrToken means GitHub does not accept the token.
var ErrToken = errors.New("GitHub does not accept this token")

func (c *Client) do(ctx context.Context, method, path string, body, out any) (http.Header, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	base := c.Base
	if base == "" {
		base = API
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, base+path, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "Factory")
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	res, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GitHub cannot be reached: %w", err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if res.StatusCode == http.StatusUnauthorized {
		return res.Header, ErrToken
	}
	if res.StatusCode >= 300 {
		var e struct {
			Message string `json:"message"`
			Errors  []struct {
				Message string `json:"message"`
			} `json:"errors"`
		}
		_ = json.Unmarshal(b, &e)
		msg := e.Message
		for _, x := range e.Errors {
			if x.Message != "" {
				msg += ": " + x.Message
			}
		}
		if msg == "" {
			msg = http.StatusText(res.StatusCode)
		}
		return res.Header, &Error{Status: res.StatusCode, Message: msg}
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			return res.Header, fmt.Errorf("GitHub's answer cannot be read: %w", err)
		}
	}
	return res.Header, nil
}

// User is the account a token belongs to.
type User struct {
	Login string `json:"login"`
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	// Scopes are a classic token's scopes; fine-grained tokens have none.
	Scopes []string `json:"scopes,omitempty"`
}

// NoReply is the address GitHub links to the account without showing
// anyone's own.
func (u User) NoReply() string {
	return fmt.Sprintf("%d+%s@users.noreply.github.com", u.ID, u.Login)
}

// User asks who the token belongs to.
func (c *Client) User(ctx context.Context) (User, error) {
	var u User
	h, err := c.do(ctx, "GET", "/user", nil, &u)
	if err != nil {
		return u, err
	}
	if s := h.Get("X-OAuth-Scopes"); s != "" {
		for _, x := range strings.Split(s, ",") {
			u.Scopes = append(u.Scopes, strings.TrimSpace(x))
		}
	}
	return u, nil
}

// Repo is a repository the token reaches.
type Repo struct {
	Name          string    `json:"name"` // owner/name
	Private       bool      `json:"private"`
	DefaultBranch string    `json:"defaultBranch"`
	Description   string    `json:"description,omitempty"`
	Pushed        time.Time `json:"pushed"`
	// Push says the token may push to it.
	Push bool `json:"push"`
}

type apiRepo struct {
	FullName      string    `json:"full_name"`
	Private       bool      `json:"private"`
	DefaultBranch string    `json:"default_branch"`
	Description   string    `json:"description"`
	PushedAt      time.Time `json:"pushed_at"`
	Archived      bool      `json:"archived"`
	Permissions   struct {
		Push bool `json:"push"`
	} `json:"permissions"`
}

func (r apiRepo) repo() Repo {
	return Repo{Name: r.FullName, Private: r.Private, DefaultBranch: r.DefaultBranch, Description: r.Description,
		Pushed: r.PushedAt, Push: r.Permissions.Push}
}

// Repos lists the repositories the token may push to, most recently
// pushed first, up to max.
func (c *Client) Repos(ctx context.Context, max int) ([]Repo, error) {
	out := []Repo{}
	for page := 1; len(out) < max && page <= 10; page++ {
		var list []apiRepo
		if _, err := c.do(ctx, "GET", "/user/repos?per_page=100&sort=pushed&page="+strconv.Itoa(page), nil, &list); err != nil {
			return out, err
		}
		for _, r := range list {
			if !r.Archived && r.Permissions.Push {
				out = append(out, r.repo())
			}
		}
		if len(list) < 100 {
			break
		}
	}
	if len(out) > max {
		out = out[:max]
	}
	return out, nil
}

// Repo looks up one repository.
func (c *Client) Repo(ctx context.Context, name string) (Repo, error) {
	var r apiRepo
	if _, err := c.do(ctx, "GET", "/repos/"+name, nil, &r); err != nil {
		var ge *Error
		if errors.As(err, &ge) && ge.Status == http.StatusNotFound {
			return Repo{}, fmt.Errorf("GitHub has no repository %s that this token can see", name)
		}
		return Repo{}, err
	}
	return r.repo(), nil
}

// File returns a file of a repository's default branch, and false when
// there is none.
func (c *Client) File(ctx context.Context, repo, path string) ([]byte, bool, error) {
	var f struct {
		Type     string `json:"type"`
		Content  string `json:"content"`
		Encoding string `json:"encoding"`
	}
	if _, err := c.do(ctx, "GET", "/repos/"+repo+"/contents/"+path, nil, &f); err != nil {
		var ge *Error
		if errors.As(err, &ge) && ge.Status == http.StatusNotFound {
			return nil, false, nil
		}
		return nil, false, err
	}
	if f.Type != "file" || f.Encoding != "base64" {
		return nil, false, nil
	}
	b, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(f.Content, "\n", ""))
	if err != nil {
		return nil, false, fmt.Errorf("GitHub's answer for %s cannot be read: %w", path, err)
	}
	return b, true, nil
}

// Pull is a pull request.
type Pull struct {
	Number int    `json:"number"`
	URL    string `json:"url"`
	Title  string `json:"title"`
	State  string `json:"state"` // open, closed or merged
	Draft  bool   `json:"draft"`
}

type apiPull struct {
	Number   int        `json:"number"`
	HTMLURL  string     `json:"html_url"`
	Title    string     `json:"title"`
	State    string     `json:"state"`
	Draft    bool       `json:"draft"`
	MergedAt *time.Time `json:"merged_at"`
}

func (p apiPull) pull() Pull {
	s := p.State
	if p.MergedAt != nil {
		s = "merged"
	}
	return Pull{Number: p.Number, URL: p.HTMLURL, Title: p.Title, State: s, Draft: p.Draft}
}

// NewPull is what a pull request is opened with.
type NewPull struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Head  string `json:"head"`
	Base  string `json:"base"`
	Draft bool   `json:"draft"`
}

// OpenPull opens a pull request in repo.
func (c *Client) OpenPull(ctx context.Context, repo string, p NewPull) (Pull, error) {
	var out apiPull
	if _, err := c.do(ctx, "POST", "/repos/"+repo+"/pulls", p, &out); err != nil {
		return Pull{}, err
	}
	return out.pull(), nil
}

// FindPull returns the newest pull request from branch head in repo, if
// there is one.
func (c *Client) FindPull(ctx context.Context, repo, head string) (Pull, bool, error) {
	owner, _, _ := strings.Cut(repo, "/")
	var list []apiPull
	q := url.Values{"head": {owner + ":" + head}, "state": {"all"}, "per_page": {"5"}}
	if _, err := c.do(ctx, "GET", "/repos/"+repo+"/pulls?"+q.Encode(), nil, &list); err != nil {
		return Pull{}, false, err
	}
	if len(list) == 0 {
		return Pull{}, false, nil
	}
	return list[0].pull(), true, nil
}

// GetPull reads a pull request.
func (c *Client) GetPull(ctx context.Context, repo string, number int) (Pull, error) {
	var out apiPull
	if _, err := c.do(ctx, "GET", "/repos/"+repo+"/pulls/"+strconv.Itoa(number), nil, &out); err != nil {
		return Pull{}, err
	}
	return out.pull(), nil
}

// Issue is an issue or a pull request: GitHub numbers both in one series.
type Issue struct {
	Number  int       `json:"number"`
	Title   string    `json:"title"`
	State   string    `json:"state"` // open, closed, or merged for a pull request
	Pull    bool      `json:"pull,omitempty"`
	URL     string    `json:"url"`
	Updated time.Time `json:"updated"`
}

type apiIssue struct {
	Number      int       `json:"number"`
	Title       string    `json:"title"`
	State       string    `json:"state"`
	HTMLURL     string    `json:"html_url"`
	UpdatedAt   time.Time `json:"updated_at"`
	PullRequest *struct {
		MergedAt *time.Time `json:"merged_at"`
	} `json:"pull_request"`
}

func (i apiIssue) issue() Issue {
	out := Issue{Number: i.Number, Title: i.Title, State: i.State, URL: i.HTMLURL, Updated: i.UpdatedAt, Pull: i.PullRequest != nil}
	if i.PullRequest != nil && i.PullRequest.MergedAt != nil {
		out.State = "merged"
	}
	return out
}

// GetIssue reads an issue or a pull request by its number.
func (c *Client) GetIssue(ctx context.Context, repo string, number int) (Issue, error) {
	var out apiIssue
	if _, err := c.do(ctx, "GET", "/repos/"+repo+"/issues/"+strconv.Itoa(number), nil, &out); err != nil {
		return Issue{}, err
	}
	return out.issue(), nil
}

// Issues lists a repository's issues and pull requests, the recently
// updated first, up to max: all of them without a query, the one with
// the number a query of digits names, or those GitHub's search finds.
func (c *Client) Issues(ctx context.Context, repo, query string, max int) ([]Issue, error) {
	query = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(query), "#"))
	out := []Issue{}
	if n, err := strconv.Atoi(query); err == nil && n > 0 {
		i, err := c.GetIssue(ctx, repo, n)
		var ge *Error
		if errors.As(err, &ge) && ge.Status == http.StatusNotFound {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		return append(out, i), nil
	}
	var list []apiIssue
	if query == "" {
		q := url.Values{"state": {"all"}, "sort": {"updated"}, "per_page": {strconv.Itoa(max)}}
		if _, err := c.do(ctx, "GET", "/repos/"+repo+"/issues?"+q.Encode(), nil, &list); err != nil {
			return out, err
		}
	} else {
		var found struct {
			Items []apiIssue `json:"items"`
		}
		q := url.Values{"q": {query + " repo:" + repo}, "sort": {"updated"}, "per_page": {strconv.Itoa(max)}}
		if _, err := c.do(ctx, "GET", "/search/issues?"+q.Encode(), nil, &found); err != nil {
			return out, err
		}
		list = found.Items
	}
	for _, i := range list {
		out = append(out, i.issue())
	}
	return out, nil
}
