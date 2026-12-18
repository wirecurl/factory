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
	"time"

	"factory/internal/event"
	"factory/internal/host"
	"factory/internal/vault"
)

// Fake tokens, named for how the fake GitHub below treats them.
const (
	goodRunToken  = "ghs_fakeGoodRunToken0001"
	goodRunToken2 = "ghs_fakeGoodRunToken0002"
	otherOrgToken = "ghs_fakeOtherOrgToken0003"
	revokedToken  = "ghs_fakeRevokedToken0004"
	noAccessToken = "ghs_fakeNoAccessToken0005"
	personalToken = "github_pat_fakePersonToken0006"
)

// runGitHub answers like GitHub for the tokens above and the server's
// github_pat_good…, and passes on the token of every pull request opened.
func runGitHub(t *testing.T) (*httptest.Server, chan string) {
	opened := make(chan string, 8)
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		switch {
		case strings.Contains(token, "Revoked"):
			w.WriteHeader(401)
			io.WriteString(w, `{"message":"Bad credentials"}`)
			return
		case strings.Contains(token, "NoAccess"):
			w.WriteHeader(403)
			io.WriteString(w, `{"message":"Resource not accessible by integration"}`)
			return
		case strings.Contains(token, "OtherOrg") && strings.HasPrefix(r.URL.Path, "/repos/octo/shop"):
			w.WriteHeader(404)
			io.WriteString(w, `{"message":"Not Found"}`)
			return
		}
		switch {
		case r.URL.Path == "/user" && token == personalToken:
			io.WriteString(w, `{"login":"ada","id":7,"name":"Ada Lovelace"}`)
		case r.URL.Path == "/user" && strings.HasPrefix(token, "github_pat_good"):
			io.WriteString(w, `{"login":"octo","id":42,"name":"Octo Cat"}`)
		case r.URL.Path == "/user":
			w.WriteHeader(403)
			io.WriteString(w, `{"message":"Resource not accessible by integration"}`)
		case r.URL.Path == "/repos/octo/shop":
			io.WriteString(w, `{"full_name":"octo/shop","default_branch":"trunk","permissions":{"push":true}}`)
		case r.URL.Path == "/repos/octo/shop/pulls" && r.Method == "GET":
			io.WriteString(w, `[]`)
		case r.URL.Path == "/repos/octo/shop/pulls":
			opened <- token
			w.WriteHeader(201)
			io.WriteString(w, `{"number":7,"html_url":"https://github.com/octo/shop/pull/7","title":"x","state":"open","draft":true}`)
		default:
			w.WriteHeader(404)
			io.WriteString(w, `{"message":"Not Found"}`)
		}
	}))
	t.Cleanup(gh.Close)
	return gh, opened
}

// tokenEnv is a server with a vault, the fake GitHub above and the
// server's own token connected.
func tokenEnv(t *testing.T) (*env, *vault.Vault, chan string) {
	e := newEnv(t)
	v, err := vault.Open(t.TempDir(), filepath.Join(t.TempDir(), "key"))
	if err != nil {
		t.Fatal(err)
	}
	gh, opened := runGitHub(t)
	e.srv.Vault, e.srv.GitHubAPI = v, gh.URL
	if status, text := do(t, "PUT", e.ts.URL+"/api/git", `{"token":"github_pat_good1"}`); status != 200 {
		t.Fatalf("server token: %d %s", status, text)
	}
	return e, v, opened
}

// mirror puts a run on the test host and waits until the server has it.
func (e *env) mirror(t *testing.T, run *host.Run) {
	t.Helper()
	os.MkdirAll(filepath.Dir(e.hostStore.EventsPath(run.ID)), 0o700)
	os.WriteFile(e.hostStore.EventsPath(run.ID), []byte(`{"seq":0,"run":"`+run.ID+`","time":"2026-01-01T00:00:00Z","type":"user.message","data":{"text":"fix it"}}`+"\n"), 0o600)
	if err := e.hostStore.Save(run); err != nil {
		t.Fatal(err)
	}
	e.waitFor(t, "the run is mirrored", func() bool {
		r, err := e.central.Load(run.ID)
		return err == nil && r.State == run.State && e.central.NextSeq(run.ID) >= 1
	})
	c, _ := e.central.Load(run.ID)
	c.Host = e.fleet.Hosts()[0].ID
	e.central.Put(c)
}

// events are the run's events of the github.token kinds, as the server
// has them.
func (e *env) tokenEvents(t *testing.T, id string) []event.Event {
	t.Helper()
	b, _ := os.ReadFile(e.central.EventsPath(id))
	var out []event.Event
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var ev event.Event
		if json.Unmarshal([]byte(line), &ev) == nil && strings.HasPrefix(ev.Type, "github.token") {
			out = append(out, ev)
		}
	}
	return out
}

func noSecrets(t *testing.T, what, text string) {
	t.Helper()
	if strings.Contains(text, "fake") || strings.Contains(text, "github_pat_good") {
		t.Fatalf("%s holds a token: %s", what, text)
	}
}

func TestARunsOwnTokenIsCheckedWhenItStarts(t *testing.T) {
	e, v, _ := tokenEnv(t)
	in := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	start := func(github string) (int, string) {
		return do(t, "POST", e.ts.URL+"/api/runs", `{"prompt":"x","owner":"ada","host":"nowhere","repo":"octo/shop","github":`+github+`}`)
	}
	for github, want := range map[string]string{
		`{"token":"nope"}`: "starts with ghs_",
		`{"token":"` + goodRunToken + `","expiresAt":"2020-01-01T00:00:00Z"}`:         "expired already",
		`{"token":"` + revokedToken + `"}`:                                            "github_token_refused",
		`{"token":"` + noAccessToken + `"}`:                                           "github_token_refused",
		`{"token":"` + otherOrgToken + `"}`:                                           "no repository octo/shop",
		`{"token":"` + goodRunToken + `","author":{"name":"Bot"}}`:                    "both a name and an address",
		`{"token":"` + goodRunToken + `","author":{"name":"Bot\nx","email":"b@x.y"}}`: "line breaks",
	} {
		status, text := start(github)
		if status != 400 || !strings.Contains(text, want) {
			t.Errorf("%s: %d %s", github, status, text)
		}
		noSecrets(t, "the answer", text)
	}
	if status, text := do(t, "POST", e.ts.URL+"/api/runs", `{"prompt":"x","owner":"ada","github":{"token":"`+goodRunToken+`"}}`); status != 400 || !strings.Contains(text, "needs a repo") {
		t.Fatalf("without a repo: %d %s", status, text)
	}
	e.stored(t, "20260101-000000-abcdef")
	if status, text := do(t, "POST", e.ts.URL+"/api/runs/20260101-000000-abcdef/turns", `{"prompt":"x","repo":"octo/shop","github":{"token":"`+goodRunToken+`"}}`); status != 400 || !strings.Contains(text, "github-token") {
		t.Fatalf("on a turn: %d %s", status, text)
	}
	// A run that cannot start keeps no token.
	if status, text := start(`{"token":"` + goodRunToken + `","expiresAt":"` + in + `"}`); status == 202 || !strings.Contains(text, "nowhere") {
		t.Fatalf("no such host: %d %s", status, text)
	}
	if n := len(v.RunTokens()); n != 0 {
		t.Fatalf("%d tokens kept", n)
	}
}

func TestARunsOwnTokenDecidesItsRepositoryAndAuthor(t *testing.T) {
	e, _, _ := tokenEnv(t)
	srv := e.srv
	// The token is asked about the repository; the server's is not.
	r, err := srv.newRepo(t.Context(), "octo/shop", "", &GitHubTokenRequest{Token: goodRunToken})
	if err != nil || r.Base != "trunk" || r.Branch != "factory/{run}" {
		t.Fatalf("newRepo: %+v %v", r, err)
	}
	// An installation token has no account: not the server token's either.
	if r.Author.Name != "Factory" || r.Author.Email != "factory@localhost" {
		t.Fatalf("installation author: %+v", r.Author)
	}
	if r, _ := srv.newRepo(t.Context(), "octo/shop", "", &GitHubTokenRequest{Token: personalToken}); r.Author.Email != "7+ada@users.noreply.github.com" {
		t.Fatalf("personal author: %+v", r.Author)
	}
	bot := &host.Author{Name: "workbench[bot]", Email: "1+workbench[bot]@users.noreply.github.com"}
	if r, _ := srv.newRepo(t.Context(), "octo/shop", "", &GitHubTokenRequest{Token: goodRunToken, Author: bot}); *r.Author != *bot {
		t.Fatalf("named author: %+v", r.Author)
	}
	// Without a token of its own, as before: the server token's account.
	if r, _ := srv.newRepo(t.Context(), "octo/shop", "", nil); r.Author.Name != "Octo Cat" {
		t.Fatalf("server author: %+v", r.Author)
	}
}

func TestARunsTokenIsRenewed(t *testing.T) {
	e, v, _ := tokenEnv(t)
	run := &host.Run{ID: "20260101-000000-aaaaaa", Owner: "Ada", State: host.StateIdle,
		Repo: &host.Repo{Name: "octo/shop", Base: "trunk", Branch: "factory/r1"}}
	e.mirror(t, run)
	url := e.ts.URL + "/api/runs/" + run.ID + "/github-token"
	exp := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	body := func(token string) string {
		return `{"token":"` + token + `","expiresAt":"` + exp.Format(time.RFC3339) + `"}`
	}
	for _, c := range []struct {
		body   string
		status int
		want   string
	}{
		{`nope`, 400, "JSON"},
		{`{"token":"` + goodRunToken + `","author":{"name":"a","email":"a@b"}}`, 400, "when the run starts"},
		{body(revokedToken), 400, `"code":"github_token_refused"`},
		{body(otherOrgToken), 400, "no repository octo/shop"},
		{`{"token":"` + goodRunToken + `","expiresAt":"2020-01-01T00:00:00Z"}`, 400, "expired already"},
	} {
		status, text := do(t, "PUT", url, c.body)
		if status != c.status || !strings.Contains(text, c.want) {
			t.Errorf("%s: %d %s", c.body, status, text)
		}
		noSecrets(t, "the answer", text)
	}
	if _, ok := v.RunToken(run.ID); ok {
		t.Fatal("a refused token was kept")
	}
	status, text := do(t, "PUT", url, body(goodRunToken))
	var view host.GitHubToken
	json.Unmarshal([]byte(text), &view)
	if status != 200 || view.Kind != "installation" || view.ExpiresAt == nil || !view.ExpiresAt.Equal(exp) || view.Expired {
		t.Fatalf("renew: %d %s", status, text)
	}
	noSecrets(t, "the answer", text)
	if a, err := v.GitHub(run.ID, ""); err != nil || a.Secret != goodRunToken {
		t.Fatalf("kept: %+v %v", a, err)
	}
	// The run shows it, without the token, and its log has the renewal.
	_, text = do(t, "GET", e.ts.URL+"/api/runs/"+run.ID, "")
	if !strings.Contains(text, `"githubToken":{"kind":"installation"`) {
		t.Fatalf("run: %s", text)
	}
	noSecrets(t, "the run", text)
	e.waitFor(t, "the renewal is logged", func() bool { return len(e.tokenEvents(t, run.ID)) == 1 })
	ev := e.tokenEvents(t, run.ID)[0]
	if ev.Type != event.GitHubTokenRenewed || !strings.Contains(string(ev.Data), `"kind":"installation"`) {
		t.Fatalf("event: %+v", ev)
	}
	noSecrets(t, "the event", string(ev.Data))

	// Neither runs without a repository nor runs whose work state is gone.
	bare := &host.Run{ID: "20260101-000000-bbbbbb", Owner: "Ada", State: host.StateIdle}
	e.mirror(t, bare)
	if status, text := do(t, "PUT", e.ts.URL+"/api/runs/"+bare.ID+"/github-token", body(goodRunToken)); status != 409 || !strings.Contains(text, "no repository") {
		t.Fatalf("no repository: %d %s", status, text)
	}
	if status, _ := do(t, "PUT", e.ts.URL+"/api/runs/20260101-000000-cccccc/github-token", body(goodRunToken)); status != 404 {
		t.Fatalf("unknown run: %d", status)
	}
	// Deleting the run forgets its token; so does cleanup once it expired.
	gone := &host.Run{ID: "20260101-000000-dddddd", Owner: "Ada", State: host.StateExpired, Repo: run.Repo}
	e.mirror(t, gone)
	if status, _ := do(t, "PUT", e.ts.URL+"/api/runs/"+gone.ID+"/github-token", body(goodRunToken)); status != 409 {
		t.Fatalf("expired run: %d", status)
	}
	v.SetRunToken(gone.ID, goodRunToken, nil)
	v.SetRunToken("20260101-000000-eeeeee", goodRunToken, nil) // starting: no record yet
	e.srv.dropRunSecrets()
	if _, ok := v.RunToken(gone.ID); ok {
		t.Fatal("cleanup kept the token of an expired run")
	}
	if _, ok := v.RunToken("20260101-000000-eeeeee"); !ok {
		t.Fatal("cleanup dropped the token of a run that is starting")
	}
	if _, ok := v.RunToken(run.ID); !ok {
		t.Fatal("cleanup dropped a live run's token")
	}
	// The server adds only its own kinds of event to a run's log.
	if err := e.fleet.Note(t.Context(), run.ID, event.New(event.TurnCompleted, nil)); err == nil || !strings.Contains(err.Error(), "cannot add") {
		t.Fatalf("a turn event from the server: %v", err)
	}
}

func TestPullRequestsUseTheRunsOwnToken(t *testing.T) {
	e, v, opened := tokenEnv(t)
	// Work states that are gone: opening the pull request needs no push.
	mine := &host.Run{ID: "20260101-000000-aaaaaa", Owner: "Ada", Title: "Fix", State: host.StateExpired,
		Repo: &host.Repo{Name: "octo/shop", Base: "trunk", Branch: "factory/r1"}}
	theirs := &host.Run{ID: "20260101-000000-bbbbbb", Owner: "Bob", Title: "Other", State: host.StateExpired,
		Repo: &host.Repo{Name: "octo/shop", Base: "trunk", Branch: "factory/r2"}}
	plain := &host.Run{ID: "20260101-000000-cccccc", Owner: "Cy", Title: "Plain", State: host.StateExpired,
		Repo: &host.Repo{Name: "octo/shop", Base: "trunk", Branch: "factory/r3"}}
	for _, r := range []*host.Run{mine, theirs, plain} {
		e.mirror(t, r)
	}
	soon := time.Now().Add(300 * time.Millisecond)
	v.SetRunToken(mine.ID, goodRunToken, &soon)
	v.SetRunToken(theirs.ID, goodRunToken2, nil)
	open := func(id string) (int, string) {
		return do(t, "POST", e.ts.URL+"/api/runs/"+id+"/pull-request", `{}`)
	}
	// Each run's own token, never another run's; without one, the server's.
	for id, want := range map[string]string{mine.ID: goodRunToken, theirs.ID: goodRunToken2, plain.ID: "github_pat_good1"} {
		if status, text := open(id); status != 200 {
			t.Fatalf("%s: %d %s", id, status, text)
		}
		if got := <-opened; got != want {
			t.Fatalf("%s opened with %s", id, got)
		}
	}
	// Expired: a clear, typed answer, the event once, and no fallback.
	time.Sleep(350 * time.Millisecond)
	for range 2 {
		status, text := open(mine.ID)
		if status != 409 || !strings.Contains(text, `"code":"github_token_expired"`) {
			t.Fatalf("expired: %d %s", status, text)
		}
	}
	if status, text := do(t, "GET", e.ts.URL+"/api/runs/"+mine.ID+"/git", ""); status != 200 || !strings.Contains(text, `"canPush":true`) {
		t.Fatalf("git view of an expired token: %d %s", status, text)
	}
	select {
	case got := <-opened:
		t.Fatalf("opened with %s after the token expired", got)
	default:
	}
	e.waitFor(t, "the expiry is logged", func() bool { return len(e.tokenEvents(t, mine.ID)) == 1 })
	time.Sleep(50 * time.Millisecond)
	evs := e.tokenEvents(t, mine.ID)
	if len(evs) != 1 || evs[0].Type != event.GitHubTokenExpired || !strings.Contains(string(evs[0].Data), `"use":"pull_request"`) {
		t.Fatalf("events: %+v", evs)
	}
	// Refused by GitHub: typed as well, with GitHub's status.
	v.SetRunToken(mine.ID, revokedToken, nil)
	if status, text := open(mine.ID); status != 409 || !strings.Contains(text, `"code":"github_token_refused"`) {
		t.Fatalf("revoked: %d %s", status, text)
	}
	v.SetRunToken(mine.ID, noAccessToken, nil)
	if status, text := open(mine.ID); status != 409 || !strings.Contains(text, `"code":"github_token_refused"`) {
		t.Fatalf("no access: %d %s", status, text)
	}
	e.waitFor(t, "the refusals are logged", func() bool { return len(e.tokenEvents(t, mine.ID)) == 3 })
	evs = e.tokenEvents(t, mine.ID)
	if !strings.Contains(string(evs[1].Data), `"status":401`) || !strings.Contains(string(evs[2].Data), `"status":403`) {
		t.Fatalf("events: %s %s", evs[1].Data, evs[2].Data)
	}
	for _, ev := range evs {
		noSecrets(t, "the event", string(ev.Data))
	}
}

func TestAPushWaitsOnARenewalNotOnTheServer(t *testing.T) {
	e, v, _ := tokenEnv(t)
	run := &host.Run{ID: "20260101-000000-aaaaaa", Owner: "Ada", State: host.StateIdle,
		Repo: &host.Repo{Name: "octo/shop", Base: "trunk", Branch: "factory/r1"}}
	e.mirror(t, run)
	soon := time.Now().Add(50 * time.Millisecond)
	v.SetRunToken(run.ID, goodRunToken, &soon)
	time.Sleep(80 * time.Millisecond)
	// Refused before the sandbox wakes for it.
	status, text := do(t, "POST", e.ts.URL+"/api/runs/"+run.ID+"/git/push", "")
	if status != 409 || !strings.Contains(text, `"code":"github_token_expired"`) {
		t.Fatalf("push: %d %s", status, text)
	}
	e.waitFor(t, "the expiry is logged", func() bool { return len(e.tokenEvents(t, run.ID)) == 1 })
	if !strings.Contains(string(e.tokenEvents(t, run.ID)[0].Data), `"use":"push"`) {
		t.Fatalf("event: %s", e.tokenEvents(t, run.ID)[0].Data)
	}
}
