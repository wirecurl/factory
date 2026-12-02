package server

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"factory/internal/host"
	"factory/internal/vault"
)

func TestLinksBetweenRunsAndIssues(t *testing.T) {
	central := host.Store{Dir: t.TempDir()}
	v, err := vault.Open(t.TempDir(), filepath.Join(t.TempDir(), "key"))
	if err != nil {
		t.Fatal(err)
	}
	srv := &Server{Store: central, Vault: v, GitHubAPI: fakeGitHub(t).URL,
		Config: LoadConfig(filepath.Join(t.TempDir(), "server.json"), Config{LinkPublic: "x:1", PreviewScheme: "http"})}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	if status, text := do(t, "PUT", ts.URL+"/api/git", `{"token":"github_pat_good1"}`); status != 200 {
		t.Fatalf("token: %d %s", status, text)
	}

	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	shop := func(branch string) *host.Repo { return &host.Repo{Name: "octo/shop", Branch: branch} }
	// a came from issue 12; b names a and issue 12; c opened pull request 7.
	a := &host.Run{ID: "20261201-100000-aaaaaa", Owner: "Ada", Title: "Fix the cart", State: "idle", Created: t0, Repo: shop("factory/a"),
		Source: &host.Source{Name: "GitHub", Ref: "#12", URL: "https://github.com/octo/shop/issues/12"}}
	b := &host.Run{ID: "20261201-110000-bbbbbb", Owner: "Bo", Title: "Check the totals", State: "idle", Created: t0, Repo: shop("factory/b")}
	c := &host.Run{ID: "20261201-120000-cccccc", Owner: "Cy", Title: "Open the PR", State: "idle", Created: t0,
		Repo: &host.Repo{Name: "octo/shop", Branch: "factory/c", PullRequest: &host.PullRequest{Number: 7, Opened: t0.Add(time.Hour)}}}
	for _, r := range []*host.Run{a, b, c} {
		if err := central.Put(r); err != nil {
			t.Fatal(err)
		}
	}
	say := func(run, text string, at time.Time) {
		line, _ := json.Marshal(map[string]any{"seq": 0, "run": run, "time": at, "type": "user.message", "data": map[string]any{"text": text}})
		os.MkdirAll(filepath.Dir(central.EventsPath(run)), 0o700)
		f, _ := os.OpenFile(central.EventsPath(run), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		f.Write(append(line, '\n'))
		f.Close()
	}
	say(b.ID, "Like [Fix the cart](/runs/"+a.ID+") for #12, and see #7.", t0.Add(2*time.Hour))

	var links RunLinks
	status, text := do(t, "GET", ts.URL+"/api/runs/"+a.ID+"/links", "")
	if status != 200 || json.Unmarshal([]byte(text), &links) != nil {
		t.Fatalf("links of a: %d %s", status, text)
	}
	got := map[string]Link{}
	for _, l := range links.Links {
		got[l.How+" "+l.Ref.Key()] = l
	}
	src, ok := got["source issue:octo/shop#12"]
	if !ok || src.Issue == nil || src.Issue.Title != "Cart total is wrong" {
		t.Fatalf("a's issue: %s", text)
	}
	if l, ok := got["mentioned run:"+b.ID]; !ok || l.Run == nil || l.Run.Title != "Check the totals" || !l.Time.Equal(t0.Add(2*time.Hour)) {
		t.Fatalf("b names a: %s", text)
	}
	if l, ok := got["shares run:"+b.ID]; !ok || l.Via == nil || l.Via.Number != 12 {
		t.Fatalf("b shares issue 12: %s", text)
	}
	if len(links.Links) != 3 || links.Source == nil || links.Source.Ref != "#12" {
		t.Fatalf("a has three links and its source: %s", text)
	}

	// b names a run and two issues; c shares pull request 7 with it.
	status, text = do(t, "GET", ts.URL+"/api/runs/"+b.ID+"/links", "")
	links = RunLinks{}
	json.Unmarshal([]byte(text), &links)
	got = map[string]Link{}
	for _, l := range links.Links {
		got[l.How+" "+l.Ref.Key()] = l
	}
	for _, want := range []string{"mentions run:" + a.ID, "mentions issue:octo/shop#12", "mentions issue:octo/shop#7", "shares run:" + a.ID, "shares run:" + c.ID} {
		if _, ok := got[want]; !ok {
			t.Fatalf("b lacks %q: %d %s", want, status, text)
		}
	}

	// Another system asks which runs belong to issue 12.
	var refRuns RefRuns
	status, text = do(t, "GET", ts.URL+"/api/links?ref="+url.QueryEscape("issue:octo/shop#12"), "")
	if status != 200 || json.Unmarshal([]byte(text), &refRuns) != nil || len(refRuns.Runs) != 2 ||
		refRuns.Runs[0].Run.ID != a.ID || refRuns.Runs[0].How != "source" || refRuns.Runs[1].Run.ID != b.ID || refRuns.Runs[1].How != "mentions" {
		t.Fatalf("runs of issue 12: %d %s", status, text)
	}
	if status, _ := do(t, "GET", ts.URL+"/api/links?ref=nonsense", ""); status != 400 {
		t.Fatalf("a bad ref: %d", status)
	}

	// The issues to name in a message.
	status, text = do(t, "GET", ts.URL+"/api/git/repos/octo/shop/issues", "")
	if status != 200 || !json.Valid([]byte(text)) || len(text) < 10 {
		t.Fatalf("issues: %d %s", status, text)
	}
	var issues []map[string]any
	json.Unmarshal([]byte(text), &issues)
	if len(issues) != 2 || issues[1]["pull"] != true {
		t.Fatalf("issues: %s", text)
	}
}
