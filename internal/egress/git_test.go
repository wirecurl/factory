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
	"testing"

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
	if status, _ := ch.git(t, "GET", "acme/shop.git/HEAD", ""); status != 404 {
		t.Fatalf("a path Git does not use: %d", status)
	}
	entries, _ := ch.exit.Recent(10, "")
	if len(entries) == 0 || entries[0].Kind != "git" || entries[0].Decision != Denied {
		t.Fatalf("log: %+v", entries)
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
	body := push("refs/heads/factory/1234")
	status, text := ch.git(t, "POST", "acme/shop.git/git-receive-pack", body)
	if status != 200 || <-bodies != body {
		t.Fatalf("push own branch: %d %s", status, text)
	}
	for _, refs := range [][]string{{"refs/heads/main"}, {"refs/heads/factory/1234", "refs/tags/v1"}} {
		if status, text := ch.git(t, "POST", "acme/shop.git/git-receive-pack", push(refs...)); status != 403 || !strings.Contains(text, "only to its branch factory/1234") {
			t.Fatalf("push %v: %d %s", refs, status, text)
		}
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
