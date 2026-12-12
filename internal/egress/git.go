package egress

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"factory/internal/event"
	"factory/internal/vault"
)

// PathGit carries Git's HTTP requests: /egress/git/github.com/<owner>/<name>.git/<rest>.
const PathGit = "/egress/git/"

// GitHub is where Git requests go.
const GitHub = "https://github.com"

// gitPath takes the paths Git and Git LFS use, and nothing else: no dot
// segments, which GitHub might resolve into another repository.
var gitPath = regexp.MustCompile(`^github\.com/([A-Za-z0-9][A-Za-z0-9-]*)/([A-Za-z0-9._-]+?)(?:\.git)?/(info/refs|git-upload-pack|git-receive-pack|info/lfs/objects/batch|info/lfs/locks|info/lfs/locks/verify|info/lfs/locks/[0-9]+/unlock)$`)

// maxPushHead bounds the ref updates read at the start of a push.
const maxPushHead = 1 << 20

// git passes a Git request on to GitHub. For the run's own repository it
// adds the GitHub token, and lets a push update only the run's branch
// unless the server allows any. Other repositories may be fetched, without
// the token, from where the allowlist permits; pushing to them is refused.
func (e *Exit) git(w http.ResponseWriter, r *http.Request, hostID, runID string) {
	rest := strings.TrimPrefix(r.URL.Path, PathGit)
	m := gitPath.FindStringSubmatch(rest)
	if strings.Contains(rest, "..") || strings.Contains(r.URL.RawPath, "%") || (m != nil && m[2] == ".") {
		m = nil
	}
	ent := e.Log.start(Entry{Host: hostID, Run: runID, Kind: "git", Target: rest})
	deny := func(status int, msg string) {
		e.Log.finish(ent, func(x *Entry) { x.Decision, x.Status, x.Note = Denied, status, msg })
		plain(w, status, "Factory: "+msg)
	}
	if m == nil {
		deny(http.StatusNotFound, "only Git on github.com goes this way")
		return
	}
	repo, what := m[1]+"/"+m[2], m[3]
	push := what == "git-receive-pack" || (what == "info/refs" && r.URL.Query().Get("service") == "git-receive-pack")
	op := "fetch"
	if push {
		op = "push"
	}
	ent.Target = "github.com/" + repo + " " + op
	own, branch := false, ""
	if e.Repo != nil {
		var name string
		name, branch = e.Repo(runID)
		own = name != "" && strings.EqualFold(name, repo)
	}
	credID, anyBranch := "", false
	if e.Git != nil {
		credID, anyBranch = e.Git()
	}
	var access vault.GitHubAccess
	var expired *vault.TokenExpiredError
	if own {
		var err error
		access, err = e.gitHubAccess(r.Context(), runID, credID, op, repo)
		errors.As(err, &expired)
	}
	token := access.Secret
	switch {
	case push && !own:
		deny(http.StatusForbidden, "this run may push only to its own repository")
		return
	case expired != nil:
		// Not 401 here either: Git would ask for a password and hide the reason.
		deny(http.StatusForbidden, "this run's GitHub token expired at "+expired.At.Format(time.RFC3339)+
			" and no new one has arrived. Your commits are safe; go on working and try again later.")
		return
	case push && token == "":
		// Not 401: Git would ask for a password and hide the reason.
		deny(http.StatusForbidden, "no GitHub token is connected; add one in Settings, Git")
		return
	case !own && strings.HasPrefix(what, "info/lfs/"):
		deny(http.StatusForbidden, "Git LFS works for the run's own repository only")
		return
	case !own && !e.Policy().Permits("github.com", 443):
		deny(http.StatusForbidden, "github.com is not on the server's allowlist. Allow it in Settings, Network.")
		return
	}
	var pushed []string
	if push && what == "git-receive-pack" {
		allowed := branch
		if anyBranch {
			allowed = "" // any
		}
		body, refs, err := checkPush(r, allowed, anyBranch)
		if err != nil {
			deny(http.StatusForbidden, err.Error())
			return
		}
		r.Body = body
		pushed = refs
		ent.Target += " " + strings.Join(refs, " ")
	}
	base := e.GitHubURL
	if base == "" {
		base = GitHub
	}
	target, _ := url.Parse(base)
	in := &countingBody{ReadCloser: r.Body}
	r.Body = in
	out := &countingWriter{ResponseWriter: w}
	var status atomic.Int64
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.URL.Path = "/" + repo + ".git/" + what
			pr.Out.URL.RawPath = ""
			pr.Out.Header.Del(HeaderRun)
			pr.Out.Header.Del("Cookie")
			pr.Out.Header.Del("Authorization")
			if token != "" {
				pr.Out.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("x-access-token:"+token)))
			}
		},
		Transport:     e.tr,
		FlushInterval: -1,
		ModifyResponse: func(res *http.Response) error {
			status.Store(int64(res.StatusCode))
			// Git would ask for a password it cannot be given; it shows a
			// refusal's text instead.
			if access.Own && (res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden) && e.OnGitHubToken != nil {
				e.OnGitHubToken(runID, event.GitHubTokenRefused, event.GitHubToken{Kind: access.Kind, Use: op, Repo: repo, Status: res.StatusCode})
			}
			if res.StatusCode == http.StatusUnauthorized {
				msg := "Factory: GitHub refused access to " + repo + ": it is private or does not exist, and no token is used for it\n"
				switch {
				case access.Own:
					msg = "Factory: GitHub refused this run's GitHub token for " + repo + "; whoever started the run must hand over a new one\n"
				case token != "":
					msg = "Factory: GitHub refused the token for " + repo + "; check that it may reach this repository\n"
				}
				res.Body.Close()
				res.StatusCode, res.Status = http.StatusForbidden, "403 Forbidden"
				res.Header = http.Header{"Content-Type": {"text/plain; charset=utf-8"}}
				res.Body = io.NopCloser(strings.NewReader(msg))
				res.ContentLength = int64(len(msg))
				status.Store(http.StatusForbidden)
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if r.Context().Err() == nil {
				status.Store(502)
				plain(w, http.StatusBadGateway, "Factory: GitHub cannot be reached: "+err.Error())
			}
		},
	}
	rp.ServeHTTP(out, r)
	if len(pushed) > 0 && status.Load() == http.StatusOK && e.OnPush != nil {
		e.OnPush(runID, pushed)
	}
	e.Log.finish(ent, func(x *Entry) {
		x.Status, x.Up, x.Down, x.Credential = int(status.Load()), in.n.Load(), out.n.Load(), access.Name
		x.Decision = Allowed
		if x.Status == 0 || x.Status >= 500 {
			x.Decision = Failed
		}
	})
}

// gitHubAccess is the token for a Git request of the run to its own
// repository. When the run's own token has expired, the caller is told,
// and the request waits a while for a new one: a renewal that comes a
// moment late does not fail the push.
func (e *Exit) gitHubAccess(ctx context.Context, runID, credID, op, repo string) (vault.GitHubAccess, error) {
	renewed := e.Vault.Renewed(runID)
	a, err := e.Vault.GitHub(runID, credID)
	var expired *vault.TokenExpiredError
	if !errors.As(err, &expired) {
		return a, err
	}
	if e.OnGitHubToken != nil {
		at := expired.At
		e.OnGitHubToken(runID, event.GitHubTokenExpired, event.GitHubToken{Kind: a.Kind, ExpiresAt: &at, Use: op, Repo: repo})
	}
	wait := e.RenewWait
	if wait <= 0 {
		wait = time.Minute
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-renewed:
		return e.Vault.GitHub(runID, credID)
	case <-t.C:
	case <-ctx.Done():
	}
	return a, err
}

// checkPush reads the ref updates at the start of a push and, unless
// anyBranch, refuses any but those of the run's branch. It returns the
// body to send on, the updates again and then the rest, and the refs.
func checkPush(r *http.Request, branch string, anyBranch bool) (io.ReadCloser, []string, error) {
	if branch == "" && !anyBranch {
		return nil, nil, errors.New("this run has no branch of its own to push to")
	}
	var src io.Reader = r.Body
	gz := strings.EqualFold(r.Header.Get("Content-Encoding"), "gzip")
	if gz {
		z, err := gzip.NewReader(r.Body)
		if err != nil {
			return nil, nil, fmt.Errorf("the push cannot be read: %v", err)
		}
		src = z
	}
	br := bufio.NewReaderSize(src, 64<<10)
	var head bytes.Buffer
	var refs []string
	for {
		var n [4]byte
		if _, err := io.ReadFull(br, n[:]); err != nil {
			return nil, nil, errors.New("the push cannot be read")
		}
		head.Write(n[:])
		size, err := strconv.ParseUint(string(n[:]), 16, 16)
		if err != nil {
			return nil, nil, errors.New("the push cannot be read")
		}
		if size == 0 {
			break // flush: the updates are done, the pack follows
		}
		if size < 4 {
			return nil, nil, errors.New("the push cannot be read")
		}
		line := make([]byte, size-4)
		if _, err := io.ReadFull(br, line); err != nil {
			return nil, nil, errors.New("the push cannot be read")
		}
		head.Write(line)
		if head.Len() > maxPushHead {
			return nil, nil, errors.New("the push updates too many refs at once")
		}
		text, _, _ := strings.Cut(strings.TrimRight(string(line), "\n"), "\x00")
		if strings.HasPrefix(text, "shallow ") {
			continue
		}
		// A signed push carries its commands inside the certificate, where
		// this check would not see them.
		if strings.HasPrefix(text, "push-cert") {
			return nil, nil, errors.New("signed pushes are not supported")
		}
		f := strings.Fields(text)
		if len(f) != 3 {
			return nil, nil, errors.New("the push cannot be read")
		}
		ref := f[2]
		if !anyBranch && ref != "refs/heads/"+branch {
			return nil, nil, fmt.Errorf("this run may push only to its branch %s, not to %s", branch, strings.TrimPrefix(ref, "refs/heads/"))
		}
		refs = append(refs, strings.TrimPrefix(ref, "refs/heads/"))
	}
	if len(refs) == 0 {
		return nil, nil, errors.New("the push updates no branch")
	}
	body := io.MultiReader(&head, br)
	if gz {
		// Sent on as it is now: plain.
		r.Header.Del("Content-Encoding")
		r.ContentLength = -1
		r.Header.Del("Content-Length")
	}
	return struct {
		io.Reader
		io.Closer
	}{body, r.Body}, refs, nil
}
