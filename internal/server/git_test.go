package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"factory/internal/host"
	"factory/internal/vault"
)

// fakeGitHub answers like GitHub's API for a token "github_pat_good…".
var pulls = make(chan map[string]any, 4)

func fakeGitHub(t *testing.T) *httptest.Server {
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer github_pat_good") {
			w.WriteHeader(401)
			io.WriteString(w, `{"message":"Bad credentials"}`)
			return
		}
		switch r.URL.Path {
		case "/user":
			io.WriteString(w, `{"login":"octo","id":42,"name":"Octo Cat"}`)
		case "/user/repos":
			io.WriteString(w, `[{"full_name":"octo/shop","default_branch":"main","permissions":{"push":true}},
				{"full_name":"octo/old","archived":true,"permissions":{"push":true}},
				{"full_name":"else/read","permissions":{"push":false}}]`)
		case "/repos/octo/shop":
			io.WriteString(w, `{"full_name":"octo/shop","default_branch":"trunk","permissions":{"push":true}}`)
		case "/repos/octo/shop/contents/mise.toml":
			// "[tools]\nnode = \"22\"\n[hooks]\nx = \"y\"\n", as GitHub sends it.
			io.WriteString(w, `{"type":"file","encoding":"base64","content":"W3Rvb2xzXQpub2RlID0gIjIyIgpbaG9va3NdCnggPSAi\neSIK\n"}`)
		case "/repos/octo/shop/pulls":
			if r.Method == "GET" {
				if r.URL.Query().Get("head") != "octo:factory/r1" {
					t.Errorf("looked for pulls from %q", r.URL.Query().Get("head"))
				}
				io.WriteString(w, `[]`)
				return
			}
			var p map[string]any
			json.NewDecoder(r.Body).Decode(&p)
			pulls <- p
			w.WriteHeader(201)
			io.WriteString(w, `{"number":7,"html_url":"https://github.com/octo/shop/pull/7","title":"`+p["title"].(string)+`","state":"open","draft":true}`)
		case "/repos/octo/shop/issues/12":
			io.WriteString(w, `{"number":12,"title":"Cart total is wrong","state":"open","html_url":"https://github.com/octo/shop/issues/12"}`)
		case "/repos/octo/shop/issues":
			io.WriteString(w, `[{"number":12,"title":"Cart total is wrong","state":"open"},{"number":7,"title":"Fix the cart","state":"open","pull_request":{}}]`)
		default:
			w.WriteHeader(404)
			io.WriteString(w, `{"message":"Not Found"}`)
		}
	}))
	t.Cleanup(gh.Close)
	return gh
}

func TestGitSettingsKeepTheTokenInTheVault(t *testing.T) {
	v, err := vault.Open(t.TempDir(), filepath.Join(t.TempDir(), "key"))
	if err != nil {
		t.Fatal(err)
	}
	gh := fakeGitHub(t)
	srv := &Server{Config: LoadConfig(filepath.Join(t.TempDir(), "server.json"), Config{LinkPublic: "x:1", PreviewScheme: "http"}),
		Vault: v, GitHubAPI: gh.URL}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	put := func(body string) (int, GitView, string) {
		status, text := do(t, "PUT", ts.URL+"/api/git", body)
		var view GitView
		_ = json.Unmarshal([]byte(text), &view)
		return status, view, text
	}

	if status, _, text := put(`{"token":"not-a-token"}`); status != 400 || !strings.Contains(text, "github_pat_") {
		t.Fatalf("not a token: %d %s", status, text)
	}
	if status, _, text := put(`{"token":"github_pat_wrong"}`); status != 400 || !strings.Contains(text, "does not accept") || len(v.List()) != 0 {
		t.Fatalf("a wrong token: %d %s", status, text)
	}
	status, view, text := put(`{"token":" github_pat_good1234 ","branchPrefix":"agent/"}`)
	if status != 200 || view.Token == nil || view.Git.Login != "octo" || strings.Contains(text, "github_pat_good") ||
		view.Author.Name != "Octo Cat" || view.Author.Email != "42+octo@users.noreply.github.com" || view.Branch != "agent/a1b2c3" {
		t.Fatalf("a good token: %d %s", status, text)
	}
	// It is not an agent credential.
	if _, text := do(t, "GET", ts.URL+"/api/credentials", ""); strings.Contains(text, view.Token.ID) {
		t.Fatalf("credentials list shows the GitHub token: %s", text)
	}
	// Repositories it may push to, live ones only.
	status, text = do(t, "GET", ts.URL+"/api/git/repos", "")
	if status != 200 || !strings.Contains(text, "octo/shop") || strings.Contains(text, "octo/old") || strings.Contains(text, "else/read") {
		t.Fatalf("repos: %d %s", status, text)
	}
	// A new run's repository is checked and gets the default branch.
	r, err := srv.newRepo(t.Context(), "https://github.com/octo/shop.git", "", nil)
	if err != nil || r.Name != "octo/shop" || r.Base != "trunk" || r.Branch != "agent/{run}" || r.Author.Name != "Octo Cat" {
		t.Fatalf("newRepo: %+v %v", r, err)
	}
	if _, err := srv.newRepo(t.Context(), "octo/missing", "", nil); err == nil || !strings.Contains(err.Error(), "no repository") {
		t.Fatalf("missing repo: %v", err)
	}
	if _, err := srv.newRepo(t.Context(), "octo/shop", "bad..branch", nil); err == nil {
		t.Fatal("bad base branch accepted")
	}
	// A set author wins; a half one is refused.
	if status, _, text := put(`{"authorName":"Bot"}`); status != 400 || !strings.Contains(text, "both") {
		t.Fatalf("half author: %d %s", status, text)
	}
	if status, view, _ := put(`{"authorName":"Bot","authorEmail":"bot@example.com"}`); status != 200 || view.Author.Email != "bot@example.com" || view.Token == nil {
		t.Fatalf("author: %d %+v", status, view)
	}
	// Disconnecting removes it.
	if status, view, _ := put(`{"removeToken":true}`); status != 200 || view.Token != nil || len(v.List()) != 0 {
		t.Fatalf("remove: %d %+v %v", status, view, v.List())
	}
	if status, _ := do(t, "GET", ts.URL+"/api/git/repos", ""); status != 404 {
		t.Fatalf("repos without a token: %d", status)
	}
}

func TestPullFooterSaysWhereItComesFrom(t *testing.T) {
	srv := &Server{}
	run := &host.Run{ID: "abc123", Owner: "Ada", Source: &host.Source{Name: "Tracker", Ref: "OP-1", URL: "https://t.example/OP-1"}}
	got := srv.pullFooter(run, Config{Web: WebConfig{HTTPS: true, Domain: "factory.example.com"}})
	if !strings.Contains(got, "(https://factory.example.com/runs/abc123)") || !strings.Contains(got, "Ada") || !strings.Contains(got, "[Tracker OP-1](https://t.example/OP-1)") {
		t.Fatal(got)
	}
}

func TestPullRequestsAreOpenedAndRecorded(t *testing.T) {
	e := newEnv(t)
	v, err := vault.Open(t.TempDir(), filepath.Join(t.TempDir(), "key"))
	if err != nil {
		t.Fatal(err)
	}
	e.srv.Vault, e.srv.GitHubAPI = v, fakeGitHub(t).URL
	if status, text := do(t, "PUT", e.ts.URL+"/api/git", `{"token":"github_pat_good1"}`); status != 200 {
		t.Fatalf("token: %d %s", status, text)
	}
	// A run whose work state is gone: what it pushed is still there.
	hostID := e.fleet.Hosts()[0].ID
	run := &host.Run{ID: "20260101-000000-abcdef", Owner: "Ada", Title: "Fix the cart", State: host.StateExpired,
		Repo: &host.Repo{Name: "octo/shop", Base: "trunk", Branch: "factory/r1"}}
	os.MkdirAll(filepath.Dir(e.hostStore.EventsPath(run.ID)), 0o700)
	os.WriteFile(e.hostStore.EventsPath(run.ID), []byte(`{"seq":0,"run":"20260101-000000-abcdef","time":"2026-01-01T00:00:00Z","type":"user.message","data":{"text":"fix it"}}
{"seq":1,"run":"20260101-000000-abcdef","time":"2026-01-01T00:00:00Z","type":"agent.message.delta","data":{"text":"Looking."}}
{"seq":2,"run":"20260101-000000-abcdef","time":"2026-01-01T00:00:00Z","type":"tool.started","data":{"id":"t"}}
{"seq":3,"run":"20260101-000000-abcdef","time":"2026-01-01T00:00:00Z","type":"agent.message.delta","data":{"text":"Fixed the total. "}}
{"seq":4,"run":"20260101-000000-abcdef","time":"2026-01-01T00:00:00Z","type":"agent.message.delta","data":{"text":"Tested with npm test."}}
`), 0o600)
	// The record last: saving it tells the server.
	if err := e.hostStore.Save(run); err != nil {
		t.Fatal(err)
	}
	e.waitFor(t, "the run is mirrored", func() bool {
		r, err := e.central.Load(run.ID)
		return err == nil && r.Repo != nil && e.central.EventCount(run.ID) == 5
	})
	c, _ := e.central.Load(run.ID)
	c.Host = hostID
	e.central.Put(c)

	status, text := do(t, "POST", e.ts.URL+"/api/runs/"+run.ID+"/pull-request", `{}`)
	if status != 200 || !strings.Contains(text, `"number":7`) {
		t.Fatalf("open: %d %s", status, text)
	}
	p := <-pulls
	if p["title"] != "Fix the cart" || p["head"] != "factory/r1" || p["base"] != "trunk" || p["draft"] != true ||
		!strings.HasPrefix(p["body"].(string), "Fixed the total. Tested with npm test.") || !strings.Contains(p["body"].(string), "started by Ada") {
		t.Fatalf("opened with %v", p)
	}
	e.waitFor(t, "the pull request is recorded", func() bool {
		r, err := e.central.Load(run.ID)
		return err == nil && r.Repo.PullRequest != nil && r.Repo.PullRequest.Number == 7 && e.central.EventCount(run.ID) == 6
	})
}
