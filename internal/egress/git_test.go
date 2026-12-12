package egress

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"factory/internal/event"
	"factory/internal/vault"
)

const ghToken = "github_pat_realrealrealreal1234"

// gitChain is a chain whose run 1234-abcd works in acme/shop on the
// branch factory/1234, with a fake GitHub that records what reaches it.
func gitChain(t *testing.T, policy Policy) (*chain, chan *http.Request, chan string) {
	ch := newChain(t, policy)
	seen := make(chan *http.Request, 10)
	bodies := make(chan string, 10)
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		seen <- r.Clone(r.Context())
		bodies <- string(b)
		// Tokens named so are refused, as GitHub refuses a revoked token
		// (401) or one without access to the repository (403).
		switch token := tokenOf(r); {
		case strings.Contains(token, "Revoked"):
			w.WriteHeader(http.StatusUnauthorized)
		case strings.Contains(token, "NoAccess"):
			w.WriteHeader(http.StatusForbidden)
		}
		io.WriteString(w, "github: "+r.URL.Path)
	}))
	t.Cleanup(gh.Close)
	ch.exit.GitHubURL = gh.URL
	// The chain's dialer sends unknown addresses to its web server.
	dial := ch.exit.Dial
	ch.exit.Dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr == gh.Listener.Addr().String() {
			var d net.Dialer
			return d.DialContext(ctx, network, addr)
		}
		return dial(ctx, network, addr)
	}
	ch.exit.Repo = func(id string) (string, string) { return "acme/shop", "factory/1234" }
	ch.exit.Git = func() (string, bool) { return "", false }
	if _, err := ch.vault.Add("", vault.GitHubToken, "", ghToken); err != nil {
		t.Fatal(err)
	}
	return ch, seen, bodies
}

// tokenOf is the token in a request's basic authorization, "" for none.
func tokenOf(r *http.Request) string {
	_, token, _ := r.BasicAuth()
	return token
}

func pkt(s string) string { return fmt.Sprintf("%04x%s", len(s)+4, s) }

func (ch *chain) git(t *testing.T, method, path, body string, header ...string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, "http://"+ch.gateway+"/git/github.com/"+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Basic c29tZW9uZTplbHNl")
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func TestGitGetsTheTokenForTheRunsRepositoryOnly(t *testing.T) {
	ch, seen, _ := gitChain(t, Policy{Allow: []string{"github.com"}})
	status, body := ch.git(t, "GET", "acme/shop.git/info/refs?service=git-upload-pack", "")
	if status != 200 || body != "github: /acme/shop.git/info/refs" {
		t.Fatalf("fetch own: %d %s", status, body)
	}
	r := <-seen
	if r.URL.Query().Get("service") != "git-upload-pack" || !strings.HasPrefix(r.Header.Get("Authorization"), "Basic ") ||
		r.Header.Get("Authorization") == "Basic c29tZW9uZTplbHNl" || r.Header.Get(HeaderRun) != "" {
		t.Fatalf("own repository: %v %v", r.URL, r.Header)
	}
	// Another repository is fetched without the token.
	if status, _ := ch.git(t, "GET", "other/lib/info/refs?service=git-upload-pack", ""); status != 200 {
		t.Fatalf("fetch other: %d", status)
	}
	if r := <-seen; r.Header.Get("Authorization") != "" || r.URL.Path != "/other/lib.git/info/refs" {
		t.Fatalf("other repository got %q at %s", r.Header.Get("Authorization"), r.URL.Path)
	}
	// Pushing to it is refused at once.
	if status, body := ch.git(t, "GET", "other/lib.git/info/refs?service=git-receive-pack", ""); status != 403 || !strings.Contains(body, "own repository") {
		t.Fatalf("push other: %d %s", status, body)
	}
	for _, p := range []string{"acme/shop.git/HEAD", "acme/shop.git/info/lfs/../../../other/x.git/git-receive-pack",
		"acme/shop.git/info/lfs/objects/../../x", "acme/../other/lib.git/info/refs", "acme/shop.git/info/lfs/objects/batch/../../../../evil/x.git/info/refs"} {
		if status, _ := ch.git(t, "GET", p, ""); status != 404 {
			t.Fatalf("%s: %d", p, status)
		}
	}
	if status, _ := ch.git(t, "POST", "acme/shop.git/info/lfs/objects/batch", "{}"); status != 200 {
		t.Fatalf("lfs batch: %d", status)
	}
	if r := <-seen; r.URL.Path != "/acme/shop.git/info/lfs/objects/batch" || r.Header.Get("Authorization") == "" {
		t.Fatalf("lfs batch went to %s", r.URL.Path)
	}
	entries, _ := ch.exit.Recent(20, "")
	denied := 0
	for _, e := range entries {
		if e.Kind == "git" && e.Decision == Denied {
			denied++
		}
	}
	if denied != 6 {
		t.Fatalf("log: %d denied of %+v", denied, entries)
	}
}

func TestOtherRepositoriesFollowTheAllowlist(t *testing.T) {
	ch, _, _ := gitChain(t, Policy{Allow: []string{"example.org"}})
	if status, body := ch.git(t, "GET", "other/lib.git/info/refs?service=git-upload-pack", ""); status != 403 || !strings.Contains(body, "allowlist") {
		t.Fatalf("fetch other without github.com allowed: %d %s", status, body)
	}
	// The run's own repository is always reachable.
	if status, _ := ch.git(t, "GET", "acme/shop.git/info/refs?service=git-upload-pack", ""); status != 200 {
		t.Fatalf("fetch own: %d", status)
	}
}

func TestPushesReachOnlyTheRunsBranch(t *testing.T) {
	ch, _, bodies := gitChain(t, Policy{})
	z := strings.Repeat("0", 40)
	one := strings.Repeat("1", 40)
	push := func(refs ...string) string {
		var b strings.Builder
		for i, ref := range refs {
			line := z + " " + one + " " + ref
			if i == 0 {
				line += "\x00report-status side-band-64k"
			}
			b.WriteString(pkt(line + "\n"))
		}
		b.WriteString("0000PACKDATA")
		return b.String()
	}
	// OnPush runs in the exit's handler, while the test reads what it noted.
	var mu sync.Mutex
	var noted []string
	ch.exit.OnPush = func(run string, branches []string) {
		mu.Lock()
		defer mu.Unlock()
		noted = append(noted, run+" "+strings.Join(branches, ","))
	}
	pushes := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), noted...)
	}
	body := push("refs/heads/factory/1234")
	status, text := ch.git(t, "POST", "acme/shop.git/git-receive-pack", body)
	if status != 200 || <-bodies != body {
		t.Fatalf("push own branch: %d %s", status, text)
	}
	if noted := pushes(); len(noted) != 1 || noted[0] != "1234-abcd factory/1234" {
		t.Fatalf("pushes noted: %v", noted)
	}
	for _, refs := range [][]string{{"refs/heads/main"}, {"refs/heads/factory/1234", "refs/tags/v1"}} {
		if status, text := ch.git(t, "POST", "acme/shop.git/git-receive-pack", push(refs...)); status != 403 || !strings.Contains(text, "only to its branch factory/1234") {
			t.Fatalf("push %v: %d %s", refs, status, text)
		}
	}
	// A signed push hides its commands in the certificate; it is refused,
	// as is a push of no command at all.
	cert := pkt("push-cert\x00report-status\n") + pkt("certificate version 0.1\n") + pkt("\n") +
		pkt(z+" "+one+" refs/heads/main\n") + pkt("push-cert-end\n") + "0000PACK"
	if status, text := ch.git(t, "POST", "acme/shop.git/git-receive-pack", cert); status != 403 || !strings.Contains(text, "signed") {
		t.Fatalf("signed push: %d %s", status, text)
	}
	if status, _ := ch.git(t, "POST", "acme/shop.git/git-receive-pack", "0000PACK"); status != 403 {
		t.Fatalf("empty push: %d", status)
	}
	// A compressed push is read the same way and sent on plain.
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	zw.Write([]byte(body))
	zw.Close()
	if status, text := ch.git(t, "POST", "acme/shop.git/git-receive-pack", gz.String(), "Content-Encoding", "gzip"); status != 200 || <-bodies != body {
		t.Fatalf("gzip push: %d %s", status, text)
	}
	var mgz bytes.Buffer
	zw = gzip.NewWriter(&mgz)
	zw.Write([]byte(push("refs/heads/main")))
	zw.Close()
	if status, _ := ch.git(t, "POST", "acme/shop.git/git-receive-pack", mgz.String(), "Content-Encoding", "gzip"); status != 403 {
		t.Fatalf("gzip push to main: %d", status)
	}
	if noted := pushes(); len(noted) != 2 {
		t.Fatalf("refused pushes were noted: %v", noted)
	}
	// The server may allow any branch.
	ch.exit.Git = func() (string, bool) { return "", true }
	if status, _ := ch.git(t, "POST", "acme/shop.git/git-receive-pack", push("refs/heads/main")); status != 200 {
		t.Fatalf("push main when allowed: %d", status)
	}
}

func TestPushWithoutATokenSaysSo(t *testing.T) {
	ch, _, _ := gitChain(t, Policy{})
	for _, c := range ch.vault.List() {
		if c.Provider == "github" {
			ch.vault.Remove(c.ID)
		}
	}
	if status, text := ch.git(t, "GET", "acme/shop.git/info/refs?service=git-receive-pack", ""); status != 403 || !strings.Contains(text, "Settings, Git") {
		t.Fatalf("%d %s", status, text)
	}
}

// tokenNotes records what the exit tells of runs' own tokens.
type tokenNotes struct {
	mu   sync.Mutex
	list []string
}

func (n *tokenNotes) note(run, typ string, d event.GitHubToken) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.list = append(n.list, fmt.Sprintf("%s %s %s %s %d", run, typ, d.Use, d.Repo, d.Status))
}

func (n *tokenNotes) all() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]string(nil), n.list...)
}

// Fake tokens, shaped like GitHub's installation tokens.
const (
	runToken      = "ghs_fakeRunTokenOne0001"
	renewedToken  = "ghs_fakeRunTokenTwo0002"
	otherRunToken = "ghs_fakeOtherRunsToken0003"
)

func TestGitUsesTheRunsOwnTokenAndNoOtherRunsToken(t *testing.T) {
	ch, seen, _ := gitChain(t, Policy{})
	// Another run's token is never this run's: it goes on with the server's.
	if _, err := ch.vault.SetRunToken("other-run", otherRunToken, nil); err != nil {
		t.Fatal(err)
	}
	if status, _ := ch.git(t, "GET", "acme/shop.git/info/refs?service=git-upload-pack", ""); status != 200 {
		t.Fatalf("fetch: %d", status)
	}
	if got := tokenOf(<-seen); got != ghToken {
		t.Fatalf("a run without a token of its own used %q", got)
	}
	exp := time.Now().Add(time.Hour)
	if _, err := ch.vault.SetRunToken("1234-abcd", runToken, &exp); err != nil {
		t.Fatal(err)
	}
	if status, _ := ch.git(t, "GET", "acme/shop.git/info/refs?service=git-upload-pack", ""); status != 200 {
		t.Fatalf("fetch: %d", status)
	}
	if r := <-seen; tokenOf(r) != runToken {
		t.Fatalf("the run's own token was not used: %q", tokenOf(r))
	}
	// Other repositories still get no token at all.
	ch.exit.Policy = func() Policy { return Policy{Allow: []string{"github.com"}} }
	if status, _ := ch.git(t, "GET", "other/lib.git/info/refs?service=git-upload-pack", ""); status != 200 {
		t.Fatalf("fetch other: %d", status)
	}
	if r := <-seen; r.Header.Get("Authorization") != "" {
		t.Fatal("another repository got a token")
	}
	entries, _ := ch.exit.Recent(10, "1234-abcd")
	if entries[1].Credential != vault.RunTokenName {
		t.Fatalf("the log names %q", entries[1].Credential)
	}
	for _, e := range entries {
		if strings.Contains(fmt.Sprint(e), "fakeRunToken") {
			t.Fatalf("the log holds the token: %+v", e)
		}
	}
}

func TestARenewedTokenTakesOverWithinAPush(t *testing.T) {
	ch, seen, _ := gitChain(t, Policy{})
	exp := time.Now().Add(time.Hour)
	if _, err := ch.vault.SetRunToken("1234-abcd", runToken, &exp); err != nil {
		t.Fatal(err)
	}
	// A push is two requests; the token is looked up for each.
	if status, _ := ch.git(t, "GET", "acme/shop.git/info/refs?service=git-receive-pack", ""); status != 200 {
		t.Fatalf("refs: %d", status)
	}
	if got := tokenOf(<-seen); got != runToken {
		t.Fatalf("refs went with %q", got)
	}
	if _, err := ch.vault.SetRunToken("1234-abcd", renewedToken, &exp); err != nil {
		t.Fatal(err)
	}
	body := pkt(strings.Repeat("0", 40)+" "+strings.Repeat("1", 40)+" refs/heads/factory/1234\x00report-status\n") + "0000PACK"
	if status, text := ch.git(t, "POST", "acme/shop.git/git-receive-pack", body); status != 200 {
		t.Fatalf("pack: %d %s", status, text)
	}
	if got := tokenOf(<-seen); got != renewedToken {
		t.Fatalf("the pack went with %q", got)
	}
}

func TestAnExpiredTokenWaitsForItsRenewal(t *testing.T) {
	ch, seen, _ := gitChain(t, Policy{})
	notes := &tokenNotes{}
	ch.exit.OnGitHubToken = notes.note
	ch.exit.RenewWait = 5 * time.Second
	soon := time.Now().Add(100 * time.Millisecond)
	if _, err := ch.vault.SetRunToken("1234-abcd", runToken, &soon); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	type answer struct {
		status int
		body   string
	}
	done := make(chan answer, 1)
	go func() {
		status, body := ch.git(t, "GET", "acme/shop.git/info/refs?service=git-receive-pack", "")
		done <- answer{status, body}
	}()
	deadline := time.Now().Add(2 * time.Second)
	for len(notes.all()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := notes.all(); len(got) != 1 || got[0] != "1234-abcd github.token_expired push acme/shop 0" {
		t.Fatalf("notes: %v", got)
	}
	select {
	case a := <-done:
		t.Fatalf("answered before the renewal: %d %s", a.status, a.body)
	case <-time.After(50 * time.Millisecond):
	}
	later := time.Now().Add(time.Hour)
	if _, err := ch.vault.SetRunToken("1234-abcd", renewedToken, &later); err != nil {
		t.Fatal(err)
	}
	if a := <-done; a.status != 200 {
		t.Fatalf("after the renewal: %d %s", a.status, a.body)
	}
	if got := tokenOf(<-seen); got != renewedToken {
		t.Fatalf("went with %q", got)
	}
}

func TestAnExpiredTokenIsRefusedClearlyAndNotReplaced(t *testing.T) {
	ch, seen, _ := gitChain(t, Policy{})
	notes := &tokenNotes{}
	ch.exit.OnGitHubToken = notes.note
	ch.exit.RenewWait = 20 * time.Millisecond
	soon := time.Now().Add(50 * time.Millisecond)
	if _, err := ch.vault.SetRunToken("1234-abcd", runToken, &soon); err != nil {
		t.Fatal(err)
	}
	time.Sleep(80 * time.Millisecond)
	// Fetch and push alike, and the server's token does not stand in.
	for _, q := range []string{"git-upload-pack", "git-receive-pack"} {
		status, text := ch.git(t, "GET", "acme/shop.git/info/refs?service="+q, "")
		if status != 403 || !strings.Contains(text, "GitHub token expired at") || !strings.Contains(text, "commits are safe") {
			t.Fatalf("%s: %d %s", q, status, text)
		}
	}
	select {
	case r := <-seen:
		t.Fatalf("GitHub was asked with %q", tokenOf(r))
	default:
	}
	if got := notes.all(); len(got) != 2 || !strings.Contains(got[0], "token_expired fetch") || !strings.Contains(got[1], "token_expired push") {
		t.Fatalf("notes: %v", got)
	}
}

func TestARefusedRunTokenIsTold(t *testing.T) {
	ch, seen, _ := gitChain(t, Policy{})
	notes := &tokenNotes{}
	ch.exit.OnGitHubToken = notes.note
	if _, err := ch.vault.SetRunToken("1234-abcd", "ghs_fakeRevoked0004", nil); err != nil {
		t.Fatal(err)
	}
	status, text := ch.git(t, "GET", "acme/shop.git/info/refs?service=git-upload-pack", "")
	if status != 403 || !strings.Contains(text, "refused this run's GitHub token") || strings.Contains(text, "fakeRevoked") {
		t.Fatalf("revoked: %d %s", status, text)
	}
	<-seen
	if _, err := ch.vault.SetRunToken("1234-abcd", "ghs_fakeNoAccess0005", nil); err != nil {
		t.Fatal(err)
	}
	if status, _ := ch.git(t, "GET", "acme/shop.git/info/refs?service=git-receive-pack", ""); status != 403 {
		t.Fatalf("no access: %d", status)
	}
	<-seen
	if got := notes.all(); len(got) != 2 || got[0] != "1234-abcd github.token_refused fetch acme/shop 401" || got[1] != "1234-abcd github.token_refused push acme/shop 403" {
		t.Fatalf("notes: %v", got)
	}
	// The server's own token is not told about: it is no caller's.
	if err := ch.vault.RemoveRunToken("1234-abcd"); err != nil {
		t.Fatal(err)
	}
	c, err := ch.vault.Add("", vault.GitHubToken, "", "github_pat_fakeRevoked0006")
	if err != nil {
		t.Fatal(err)
	}
	ch.vault.Update(c.ID, nil, true)
	if status, text := ch.git(t, "GET", "acme/shop.git/info/refs?service=git-upload-pack", ""); status != 403 || !strings.Contains(text, "check that it may reach") {
		t.Fatalf("server token refused: %d %s", status, text)
	}
	<-seen
	if got := notes.all(); len(got) != 2 {
		t.Fatalf("notes: %v", got)
	}
}
