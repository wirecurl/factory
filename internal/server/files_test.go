package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"factory/internal/auth"
	"factory/internal/host"
	"factory/internal/inspect"
)

// TestMain lets the test binary stand in for Docker: see useFakeDocker.
func TestMain(m *testing.M) {
	if os.Getenv("FACTORY_FAKE_DOCKER") != "" {
		os.Exit(fakeDocker(os.Args[1:]))
	}
	os.Exit(m.Run())
}

// fakeDocker notes its call and runs "factory inspect" on FACTORY_WORK, as
// the sandbox would. Everything else fails.
func fakeDocker(args []string) int {
	if f, err := os.OpenFile(os.Getenv("FACTORY_FAKE_DOCKER"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		fmt.Fprintln(f, strings.Join(args, " "))
		f.Close()
	}
	i := slices.Index(args, "/factory/factory")
	if i < 0 || i+1 >= len(args) || args[i+1] != "inspect" {
		fmt.Fprintln(os.Stderr, "fake docker: not supported")
		return 1
	}
	if err := inspect.Main(args[i+2:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "factory:", err)
		return inspect.ExitCode(err)
	}
	return 0
}

// useFakeDocker makes the host's Docker this test binary, with work as the
// sandbox's /work. It returns the file that lists Docker's calls.
func useFakeDocker(t *testing.T, work string) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Symlink(exe, filepath.Join(dir, "docker")); err != nil {
		t.Fatal(err)
	}
	calls := filepath.Join(dir, "calls")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FACTORY_FAKE_DOCKER", calls)
	t.Setenv("FACTORY_WORK", work)
	return calls
}

// sleepingRun puts a run that sleeps on the env's host.
func (e *env) sleepingRun(t *testing.T, id, state string) {
	t.Helper()
	run := &host.Run{ID: id, Owner: "ada", State: state, Image: "factory-sandbox", Runtime: "runc",
		WorkVolume: "factory-" + id + "-work", HomeVolume: "factory-" + id + "-home"}
	if err := e.hostStore.Save(run); err != nil {
		t.Fatal(err)
	}
	e.waitFor(t, "the run is mirrored", func() bool {
		r, err := e.central.Load(id)
		return err == nil && r.Host == "local" && r.State == state
	})
}

func getRaw(t *testing.T, url string, set func(*http.Request)) (*http.Response, []byte) {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	if set != nil {
		set(req)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, b
}

func writeWork(t *testing.T, work, rel string, b []byte) {
	t.Helper()
	p := filepath.Join(work, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRawFileComesAsItIs(t *testing.T) {
	e := newEnv(t)
	work := t.TempDir()
	calls := useFakeDocker(t, work)
	id := "20261212-000000-abcdef"
	e.sleepingRun(t, id, host.StateIdle)

	// Trailing white space and NUL bytes must survive the way out of the sandbox.
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01 \n\t \n")
	writeWork(t, work, ".workbench/shot.png", png)
	jpeg := []byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00")
	writeWork(t, work, ".workbench/shot.jpg", jpeg)
	writeWork(t, work, ".workbench/result.json", []byte(`{"passed":true}`+"\n"))
	writeWork(t, work, "notes.txt", []byte("hello\n"))
	writeWork(t, work, "page.html", []byte("<!DOCTYPE html><script>alert(1)</script>"))
	writeWork(t, work, "Bild ü.png", png)

	for _, c := range []struct {
		path, typ, disposition string
		body                   []byte
	}{
		{".workbench/shot.png", "image/png", "attachment; filename=shot.png", png},
		{".workbench/shot.jpg", "image/jpeg", "attachment; filename=shot.jpg", jpeg},
		{".workbench/result.json", "application/json", "attachment; filename=result.json", []byte(`{"passed":true}` + "\n")},
		{"notes.txt", "text/plain; charset=utf-8", "attachment; filename=notes.txt", []byte("hello\n")},
		{"page.html", "application/octet-stream", "attachment; filename=page.html", []byte("<!DOCTYPE html><script>alert(1)</script>")},
		{"Bild%20%C3%BC.png", "image/png", "attachment; filename*=utf-8''Bild%20%C3%BC.png", png},
	} {
		res, b := getRaw(t, e.ts.URL+"/api/runs/"+id+"/files/"+c.path+"?raw=1", nil)
		h := res.Header
		if res.StatusCode != 200 || string(b) != string(c.body) {
			t.Errorf("%s = %d %q, want %q", c.path, res.StatusCode, b, c.body)
			continue
		}
		for k, want := range map[string]string{
			"Content-Type":            c.typ,
			"Content-Length":          fmt.Sprint(len(c.body)),
			"Content-Disposition":     c.disposition,
			"X-Content-Type-Options":  "nosniff",
			"Content-Security-Policy": "default-src 'none'; sandbox",
		} {
			if got := h.Get(k); got != want {
				t.Errorf("%s: %s = %q, want %q", c.path, k, got, want)
			}
		}
	}

	// Without raw, the file still comes as JSON.
	if res, b := getRaw(t, e.ts.URL+"/api/runs/"+id+"/files/notes.txt", nil); res.StatusCode != 200 || !strings.Contains(string(b), `"text":"hello\n"`) {
		t.Errorf("JSON read = %d %s", res.StatusCode, b)
	}

	// The run went on sleeping: every read was a helper container that
	// mounts the volumes read-only and has no network.
	if r, err := e.hostStore.Load(id); err != nil || r.State != host.StateIdle {
		t.Errorf("run after the reads = %+v, %v", r, err)
	}
	log, _ := os.ReadFile(calls)
	reads := 0
	for _, l := range strings.Split(string(log), "\n") {
		if !strings.Contains(l, "/factory/factory inspect") {
			continue
		}
		reads++
		if !strings.HasPrefix(l, "run --rm --network none ") || !strings.Contains(l, ":/work:ro ") {
			t.Errorf("docker %s", l)
		}
	}
	if reads != 7 {
		t.Errorf("the sandbox was asked %d times, want once per read", reads)
	}
}

func TestRawFileRefusals(t *testing.T) {
	e := newEnv(t)
	work, outside := t.TempDir(), t.TempDir()
	useFakeDocker(t, work)
	id := "20261212-000000-abcdef"
	e.sleepingRun(t, id, host.StateIdle)
	expired := "20261212-000000-aaaaaa"
	e.sleepingRun(t, expired, host.StateExpired)

	writeWork(t, outside, "secret", []byte("token"))
	writeWork(t, work, "at-limit", []byte(strings.Repeat("x", inspect.MaxRawBytes)))
	writeWork(t, work, "above-limit", []byte(strings.Repeat("x", inspect.MaxRawBytes+1)))
	writeWork(t, work, "dir/a.txt", []byte("a"))
	if err := os.Symlink(filepath.Join(outside, "secret"), filepath.Join(work, "out")); err != nil {
		t.Fatal(err)
	}

	res, b := getRaw(t, e.ts.URL+"/api/runs/"+id+"/files/at-limit?raw=1", nil)
	if res.StatusCode != 200 || len(b) != inspect.MaxRawBytes || res.Header.Get("Content-Length") != fmt.Sprint(inspect.MaxRawBytes) {
		t.Errorf("a file of exactly the limit = %d, %d bytes", res.StatusCode, len(b))
	}

	for _, c := range []struct {
		name, path string
		status     int
		code       string
		mention    string
	}{
		{"above the limit", "above-limit?raw=1", 413, "file_too_large", fmt.Sprint(inspect.MaxRawBytes + 1)},
		{"dot-dot", "%2e%2e/secret?raw=1", 400, "bad_path", "without . or .."},
		{"dot-dot inside", "dir/..%2fat-limit?raw=1", 400, "bad_path", "without . or .."},
		{"an absolute path", "%2fetc%2fpasswd?raw=1", 400, "bad_path", "relative"},
		{"a NUL byte", "a%00b?raw=1", 400, "bad_path", "relative"},
		{"a link out of the work copy", "out?raw=1", 400, "bad_path", "outside the work directory"},
		{"a directory", "dir?raw=1", 400, "not_a_file", "dir"},
		{"a missing file", "missing.png?raw=1", 404, "no_file", "missing.png"},
		{"raw other than 1", "dir/a.txt?raw=true", 400, "", "raw must be 1"},
	} {
		res, b := getRaw(t, e.ts.URL+"/api/runs/"+id+"/files/"+c.path, nil)
		var body struct{ Error, Code string }
		_ = json.Unmarshal(b, &body)
		if res.StatusCode != c.status || body.Code != c.code || !strings.Contains(body.Error, c.mention) {
			t.Errorf("%s = %d %s, want %d %q mentioning %q", c.name, res.StatusCode, b, c.status, c.code, c.mention)
		}
		if strings.Contains(string(b), "token") {
			t.Errorf("%s gave away the secret", c.name)
		}
	}

	for _, c := range []struct {
		name, url string
		status    int
		mention   string
	}{
		{"a run whose work copy is gone", "/api/runs/" + expired + "/files/dir/a.txt?raw=1", 409, "its work state is gone"},
		{"no such run", "/api/runs/20261212-000000-ffffff/files/dir/a.txt?raw=1", 404, "no such run"},
	} {
		if res, b := getRaw(t, e.ts.URL+c.url, nil); res.StatusCode != c.status || !strings.Contains(string(b), c.mention) {
			t.Errorf("%s = %d %s, want %d mentioning %q", c.name, res.StatusCode, b, c.status, c.mention)
		}
	}
}

func TestRawFileNeedsTheSameRightsAsTheFiles(t *testing.T) {
	st, err := auth.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ada, _ := st.AddUser(auth.NewHandle(), "Ada", auth.Member, auth.Passkey{ID: "a"})
	bob, _ := st.AddUser(auth.NewHandle(), "Bob", auth.Member, auth.Passkey{ID: "b"})
	_, adaKey, _ := st.NewKey(ada.ID, "workbench")
	_, bobKey, _ := st.NewKey(bob.ID, "workbench")
	e := newEnv(t, func(s *Server) { s.Auth = &auth.Passkeys{Store: st} })
	work := t.TempDir()
	useFakeDocker(t, work)
	id := "20261212-000000-abcdef" // Ada's
	e.sleepingRun(t, id, host.StateIdle)
	writeWork(t, work, "shot.png", []byte("\x89PNG\r\n\x1a\n"))

	for _, c := range []struct {
		name string
		set  func(*http.Request)
		want int
	}{
		{"nobody", nil, 401},
		{"a wrong key", func(r *http.Request) { r.Header.Set("Authorization", "Bearer fx_nope") }, 401},
		{"the owner's key", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+adaKey) }, 200},
		{"another member's key", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+bobKey) }, 404},
	} {
		files, _ := getRaw(t, e.ts.URL+"/api/runs/"+id+"/files/shot.png", c.set)
		raw, _ := getRaw(t, e.ts.URL+"/api/runs/"+id+"/files/shot.png?raw=1", c.set)
		if files.StatusCode != c.want || raw.StatusCode != c.want {
			t.Errorf("%s: files %d, raw %d, want %d", c.name, files.StatusCode, raw.StatusCode, c.want)
		}
	}
}
