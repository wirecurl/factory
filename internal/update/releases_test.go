package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeGitHub serves one release of Factory with its binary and checksums.
func fakeGitHub(t *testing.T, tag string, binary []byte, sum string) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/acme/factory/releases/latest":
			fmt.Fprintf(w, `{"tag_name":%q,"html_url":"https://github.com/acme/factory/releases/tag/%s","published_at":"2026-11-30T12:00:00Z",
				"assets":[{"name":"SHA256SUMS","browser_download_url":"%s/sums"},{"name":"factory-linux-amd64","browser_download_url":"%s/bin"}]}`,
				tag, tag, srv.URL, srv.URL)
		case "/sums":
			fmt.Fprintf(w, "%s  factory-linux-amd64\n%s  install.sh\n", sum, strings.Repeat("0", 64))
		case "/bin":
			_, _ = w.Write(binary)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func hexSum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func waitFor(t *testing.T, r *Releases, state string) ReleaseState {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if st := r.State(); st.Updating == state {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("the update did not reach %q: %+v", state, r.State())
	return ReleaseState{}
}

func TestReleasesUpdateTheServer(t *testing.T) {
	next := []byte("factory v0.2.0")
	gh := fakeGitHub(t, "v0.2.0", next, hexSum(next))
	path := filepath.Join(t.TempDir(), "factory")
	if err := os.WriteFile(path, []byte("factory v0.1.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	restarted := make(chan struct{})
	r := &Releases{Repo: "acme/factory", Version: "v0.1.0", Path: path, API: gh.URL, Client: gh.Client(),
		Restart: func() { close(restarted) }}
	if err := r.Update(); err == nil {
		t.Fatal("an update without a known release was started")
	}
	if err := r.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	st := r.State()
	if !st.Newer || st.Latest == nil || st.Latest.Version != "v0.2.0" || st.Manual != "" {
		t.Fatalf("state after the check: %+v", st)
	}
	if err := r.Update(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-restarted:
	case <-time.After(5 * time.Second):
		t.Fatalf("no restart: %+v", r.State())
	}
	if b, _ := os.ReadFile(path); string(b) != string(next) {
		t.Fatalf("the binary holds %q", b)
	}
	if st := r.State(); st.Updating != "restarting" {
		t.Fatalf("state after the update: %+v", st)
	}
}

func TestReleasesRefuseAWrongChecksum(t *testing.T) {
	gh := fakeGitHub(t, "v0.2.0", []byte("tampered"), hexSum([]byte("the real one")))
	path := filepath.Join(t.TempDir(), "factory")
	if err := os.WriteFile(path, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := &Releases{Repo: "acme/factory", Version: "v0.1.0", Path: path, API: gh.URL, Client: gh.Client(),
		Restart: func() { t.Error("restarted after a failed update") }}
	if err := r.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := r.Update(); err != nil {
		t.Fatal(err)
	}
	st := waitFor(t, r, "failed")
	if !strings.Contains(st.UpdateError, "checksum") {
		t.Fatalf("error: %q", st.UpdateError)
	}
	if b, _ := os.ReadFile(path); string(b) != "old" {
		t.Fatalf("the binary was replaced: %q", b)
	}
}

func TestReleasesWithoutRestartAreManual(t *testing.T) {
	r := &Releases{Repo: "acme/factory", Version: "v0.1.0"}
	if r.State().Manual == "" || r.Update() == nil {
		t.Fatal("a server that cannot restart itself offered to update")
	}
}

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"v0.2.0", "v0.1.0", true},
		{"v0.10.0", "v0.9.3", true},
		{"v1.0.0", "v0.99.99", true},
		{"v0.1.0", "v0.1.0", false},
		{"v0.1.0", "v0.2.0", false},
		{"v0.2.0", "3843859abcde", false}, // a development build
		{"v0.2.0-rc1", "v0.1.0", false},
	} {
		if got := newer(c.a, c.b); got != c.want {
			t.Errorf("newer(%q, %q) = %v", c.a, c.b, got)
		}
	}
}
