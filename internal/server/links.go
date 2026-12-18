package server

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"

	"factory/internal/github"
	"factory/internal/host"
	"factory/internal/mention"
	"factory/internal/repo"
)

// What runs are linked by: what their conversations name, the issue or
// ticket they came from, and their pull requests.

// storeRuns lets the index of mentions read the central copy of the runs.
type storeRuns struct{ store host.Store }

func (s storeRuns) Runs() []mention.RunInfo {
	runs, _ := s.store.List()
	out := make([]mention.RunInfo, 0, len(runs))
	for _, r := range runs {
		info := mention.RunInfo{ID: r.ID}
		if r.Repo != nil {
			info.Repo = r.Repo.Name
		}
		out = append(out, info)
	}
	return out
}

func (s storeRuns) EventsPath(id string) string { return s.store.EventsPath(id) }

// linkState holds the index, made with the first request that needs it,
// and the issues read from GitHub for a while.
type linkState struct {
	once   sync.Once
	index  *mention.Index
	mu     sync.Mutex
	issues map[string]issueSeen
}

type issueSeen struct {
	issue *github.Issue
	at    time.Time
}

func (s *Server) mentions() *mention.Index {
	s.links.once.Do(func() { s.links.index = mention.NewIndex(storeRuns{s.Store}) })
	return s.links.index
}

// RunBrief is what a link shows of a run.
type RunBrief struct {
	ID          string            `json:"id"`
	Title       string            `json:"title,omitempty"`
	State       string            `json:"state"`
	Container   string            `json:"container,omitempty"` // set while its sandbox is awake
	Owner       string            `json:"owner"`
	Repo        string            `json:"repo,omitempty"`
	Branch      string            `json:"branch,omitempty"`
	PullRequest *host.PullRequest `json:"pullRequest,omitempty"`
	Updated     time.Time         `json:"updated"`
}

func brief(r *host.Run) RunBrief {
	b := RunBrief{ID: r.ID, Title: r.Title, State: r.State, Container: r.Container, Owner: r.Owner, Updated: r.Updated}
	if r.Repo != nil {
		b.Repo, b.Branch, b.PullRequest = r.Repo.Name, r.Repo.Branch, r.Repo.PullRequest
	}
	return b
}

// Link is one thing a run is linked with: a run, or an issue or pull
// request, how they are linked, and since when.
type Link struct {
	Ref mention.Ref `json:"ref"`
	// How: "mentions" (the run names it), "mentioned" (it names the run),
	// "source" (the run came from it), "pull" (it is the run's pull
	// request), "shares" (another run linked with the same issue).
	How   string        `json:"how"`
	Via   *mention.Ref  `json:"via,omitempty"` // for "shares": the issue
	Time  time.Time     `json:"time,omitempty"`
	Run   *RunBrief     `json:"run,omitempty"`
	Issue *github.Issue `json:"issue,omitempty"`
}

// RunLinks is everything a run is linked with.
type RunLinks struct {
	Source *host.Source `json:"source,omitempty"`
	Links  []Link       `json:"links"`
}

// issuesOf are the issues a run is linked with by itself: the one it came
// from and its pull request.
func issuesOf(r *host.Run) []Link {
	var out []Link
	if r.Source != nil && r.Source.URL != "" {
		for _, ref := range mention.Find(r.Source.URL, "", r.ID) {
			if ref.Kind == "issue" {
				out = append(out, Link{Ref: ref, How: "source", Time: r.Created})
			}
		}
	}
	if r.Repo != nil && r.Repo.PullRequest != nil {
		pr := r.Repo.PullRequest
		out = append(out, Link{Ref: mention.Ref{Kind: "issue", Repo: r.Repo.Name, Number: pr.Number}, How: "pull", Time: pr.Opened})
	}
	return out
}

// linksOf gathers a run's links, without the issues' titles. Runs the
// person behind req may not see are left out.
func (s *Server) linksOf(req *http.Request, run *host.Run) []Link {
	all, _ := s.visibleRuns(req)
	runs := map[string]*host.Run{}
	for _, r := range all {
		runs[r.ID] = r
	}
	x := s.mentions()
	var out []Link
	seen := map[string]bool{}
	add := func(l Link) {
		key := l.How + " " + l.Ref.Key()
		if seen[key] {
			return
		}
		if l.Ref.Kind == "run" {
			r := runs[l.Ref.Run]
			if r == nil {
				return
			}
			b := brief(r)
			l.Run = &b
		}
		seen[key] = true
		out = append(out, l)
	}
	own := issuesOf(run)
	for _, l := range own {
		add(l)
	}
	for _, m := range x.Of(run.ID) {
		add(Link{Ref: m.Ref, How: "mentions", Time: m.Time})
		if m.Ref.Kind == "issue" {
			own = append(own, Link{Ref: m.Ref})
		}
	}
	for _, m := range x.To(mention.Ref{Kind: "run", Run: run.ID}.Key()) {
		add(Link{Ref: mention.Ref{Kind: "run", Run: m.From}, How: "mentioned", Time: m.Time})
	}
	// Other runs linked with one of this run's issues.
	for _, l := range own {
		via := l.Ref
		for _, m := range x.To(via.Key()) {
			if m.From != run.ID {
				add(Link{Ref: mention.Ref{Kind: "run", Run: m.From}, How: "shares", Via: &via, Time: m.Time})
			}
		}
		for _, r := range all {
			if r.ID == run.ID {
				continue
			}
			for _, theirs := range issuesOf(r) {
				if theirs.Ref == via {
					add(Link{Ref: mention.Ref{Kind: "run", Run: r.ID}, How: "shares", Via: &via, Time: theirs.Time})
				}
			}
		}
	}
	if out == nil {
		out = []Link{}
	}
	return out
}

// withIssues fills in the issues' titles and states from GitHub, with the
// run's token, as far as it answers within a moment; what it does not
// answer stays a number.
func (s *Server) withIssues(ctx context.Context, runID string, links []Link) {
	gh, _, err := s.runGH(runID)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for i := range links {
		ref := links[i].Ref
		if ref.Kind != "issue" {
			continue
		}
		key := ref.Key()
		s.links.mu.Lock()
		if s.links.issues == nil {
			s.links.issues = map[string]issueSeen{}
		}
		seen, ok := s.links.issues[key]
		s.links.mu.Unlock()
		if ok && time.Since(seen.at) < 5*time.Minute {
			links[i].Issue = seen.issue
			continue
		}
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			is, err := gh.GetIssue(ctx, ref.Repo, ref.Number)
			if err != nil {
				return
			}
			s.links.mu.Lock()
			s.links.issues[key] = issueSeen{&is, time.Now()}
			s.links.mu.Unlock()
			links[i].Issue = &is
		}(i)
	}
	wg.Wait()
}

// runLinks answers GET /api/runs/{id}/links.
func (s *Server) runLinks(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	run, err := s.Store.Load(id)
	if err != nil {
		fail(w, http.StatusNotFound, "no such run")
		return
	}
	out := RunLinks{Source: run.Source, Links: s.linksOf(r, run)}
	s.withIssues(r.Context(), id, out.Links)
	writeJSON(w, http.StatusOK, out)
}

// RefRuns is which runs are linked with a run or an issue, for other
// systems: a tracker that shows the runs of its issue.
type RefRuns struct {
	Ref  mention.Ref `json:"ref"`
	Runs []Link      `json:"runs"`
}

// refRuns finds the runs linked with a ref: the runs that name it, and,
// for an issue, the runs that came from it or opened it as their pull
// request. Runs the person behind req may not see are left out.
func (s *Server) refRuns(req *http.Request, ref mention.Ref) RefRuns {
	all, _ := s.visibleRuns(req)
	runs := map[string]*host.Run{}
	for _, r := range all {
		runs[r.ID] = r
	}
	out := RefRuns{Ref: ref, Runs: []Link{}}
	seen := map[string]bool{}
	add := func(id, how string, at time.Time) {
		r := runs[id]
		if r == nil || seen[how+" "+id] {
			return
		}
		seen[how+" "+id] = true
		b := brief(r)
		out.Runs = append(out.Runs, Link{Ref: mention.Ref{Kind: "run", Run: id}, How: how, Time: at, Run: &b})
	}
	for _, m := range s.mentions().To(ref.Key()) {
		add(m.From, "mentions", m.Time)
	}
	if ref.Kind == "issue" {
		for _, r := range all {
			for _, l := range issuesOf(r) {
				if l.Ref == ref {
					add(r.ID, l.How, l.Time)
				}
			}
		}
	}
	sort.SliceStable(out.Runs, func(i, j int) bool { return out.Runs[i].Time.Before(out.Runs[j].Time) })
	return out
}

// getLinks answers GET /api/links?ref=issue:owner/name%2312 or ref=run:<id>.
func (s *Server) getLinks(w http.ResponseWriter, r *http.Request) {
	ref, ok := mention.ParseKey(r.URL.Query().Get("ref"))
	if !ok {
		fail(w, http.StatusBadRequest, `ref must be "run:<id>" or "issue:owner/name#number"`)
		return
	}
	writeJSON(w, http.StatusOK, s.refRuns(r, ref))
}

// listIssues answers GET /api/git/repos/{owner}/{name}/issues?q=…: a
// repository's issues and pull requests, to name in a message.
func (s *Server) listIssues(w http.ResponseWriter, r *http.Request) {
	name, err := repo.Parse(r.PathValue("owner") + "/" + r.PathValue("name"))
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	gh, _, err := s.gh(s.Config.Get().Git.Credential)
	if err != nil {
		fail(w, http.StatusNotFound, err.Error())
		return
	}
	max := 20
	if n, err := strconv.Atoi(r.URL.Query().Get("max")); err == nil && n > 0 && n <= 50 {
		max = n
	}
	list, err := gh.Issues(r.Context(), name, r.URL.Query().Get("q"), max)
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}
