package runner

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"factory/internal/event"
)

func TestAwaitNetworkKeepsWhatCameBefore(t *testing.T) {
	cmds := make(chan event.Command, 4)
	cmds <- event.Command{Type: "prompt", Text: "hi"}
	cmds <- event.Command{Type: "network"}
	cmds <- event.Command{Type: "close"}
	close(cmds)

	early, err := awaitNetwork(cmds, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for c := range prepend(early, cmds) {
		got = append(got, c.Type)
	}
	if !slices.Equal(got, []string{"prompt", "close"}) {
		t.Fatalf("commands after the network = %v", got)
	}
}

func TestAwaitNetworkGivesUp(t *testing.T) {
	cmds := make(chan event.Command)
	if _, err := awaitNetwork(cmds, 10*time.Millisecond); err == nil {
		t.Fatal("no error without the host's word")
	}
	close(cmds)
	if _, err := awaitNetwork(cmds, time.Second); err == nil {
		t.Fatal("no error when the host went away")
	}
}

func TestComposeFileInDockersOrder(t *testing.T) {
	dir := t.TempDir()
	if got := composeFile(dir); got != "" {
		t.Fatalf("empty directory: %q", got)
	}
	must(t, os.WriteFile(filepath.Join(dir, "docker-compose.yml"), nil, 0o644))
	if got := composeFile(dir); got != "docker-compose.yml" {
		t.Fatalf("got %q", got)
	}
	must(t, os.WriteFile(filepath.Join(dir, "compose.yaml"), nil, 0o644))
	if got := composeFile(dir); got != "compose.yaml" {
		t.Fatalf("compose.yaml should come first, got %q", got)
	}
	// A directory of that name is no Compose file.
	other := t.TempDir()
	must(t, os.Mkdir(filepath.Join(other, "compose.yml"), 0o755))
	if got := composeFile(other); got != "" {
		t.Fatalf("directory taken as Compose file: %q", got)
	}
}

func TestWriteDockerProxiesKeepsOtherSettings(t *testing.T) {
	home := t.TempDir()
	env := map[string]string{"HTTP_PROXY": "http://10.0.0.1:47200", "HTTPS_PROXY": "http://10.0.0.1:47200", "NO_PROXY": "localhost,10.0.0.1"}
	must(t, os.MkdirAll(filepath.Join(home, ".docker"), 0o700))
	must(t, os.WriteFile(filepath.Join(home, ".docker", "config.json"), []byte(`{"auths":{"ghcr.io":{}},"proxies":{"other":{"httpProxy":"x"}}}`), 0o600))

	if err := writeDockerProxies(home, func(k string) string { return env[k] }); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(home, ".docker", "config.json"))
	must(t, err)
	var conf struct {
		Auths   map[string]any               `json:"auths"`
		Proxies map[string]map[string]string `json:"proxies"`
	}
	must(t, json.Unmarshal(b, &conf))
	if _, ok := conf.Auths["ghcr.io"]; !ok {
		t.Fatalf("auths lost: %s", b)
	}
	if conf.Proxies["other"]["httpProxy"] != "x" {
		t.Fatalf("other proxies lost: %s", b)
	}
	if d := conf.Proxies["default"]; d["httpsProxy"] != env["HTTPS_PROXY"] || d["noProxy"] != env["NO_PROXY"] {
		t.Fatalf("default proxy = %v", d)
	}
}

func TestWriteDockerProxiesWithoutProxyLeavesAll(t *testing.T) {
	home := t.TempDir()
	if err := writeDockerProxies(home, func(string) string { return "" }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".docker")); !os.IsNotExist(err) {
		t.Fatalf("wrote a configuration without a proxy: %v", err)
	}
}

func TestRuncArgsAfterTheGlobalFlags(t *testing.T) {
	for _, tc := range []struct{ in, want []string }{
		{
			[]string{"--root", "/run/containerd/runc/moby", "--log", "/x/log.json", "--log-format", "json", "create", "--bundle", "/b", "id"},
			[]string{"--root", "/run/containerd/runc/moby", "--log", "/x/log.json", "--log-format", "json", "create", "--no-new-keyring", "--no-pivot", "--bundle", "/b", "id"},
		},
		{[]string{"run", "--bundle", "/b", "run"}, []string{"run", "--no-new-keyring", "--no-pivot", "--bundle", "/b", "run"}},
		{[]string{"--root", "/r", "start", "id"}, []string{"--root", "/r", "start", "id"}},
		{[]string{"--version"}, []string{"--version"}},
	} {
		if got := runcArgs(tc.in); !slices.Equal(got, tc.want) {
			t.Errorf("runcArgs(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestServicesWaitForCompose(t *testing.T) {
	after := make(chan struct{})
	rec := &recorder{}
	em := &emitter{enc: json.NewEncoder(rec)}
	s := &serviceSet{ctx: t.Context(), em: em, cwd: t.TempDir(), logDir: t.TempDir(), after: after}
	// An invalid service ends at once with an event, which shows when it
	// was handled.
	s.start(event.Command{Type: "service", Port: 0, Text: "true"})
	time.Sleep(50 * time.Millisecond)
	if evs := rec.events(t); len(evs) != 0 {
		t.Fatalf("service handled before Compose was up: %v", evs)
	}
	close(after)
	rec.waitFor(t, event.ServiceExited)
}

func TestSeedEnvCopiesTheTemplateGitIgnores(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	must(t, os.WriteFile(filepath.Join(dir, ".env.example"), []byte("DB_USER=app\n"), 0o644))

	// Without the ignore, the copy would be a change of the repository.
	if got, err := seedEnv(dir); err != nil || got != "" {
		t.Fatalf("seeded a .env Git does not ignore: %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".env")); !os.IsNotExist(err) {
		t.Fatal("wrote .env")
	}

	must(t, os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(".env\n"), 0o644))
	if got, err := seedEnv(dir); err != nil || got != ".env.example" {
		t.Fatalf("got %q, %v", got, err)
	}
	b, err := os.ReadFile(filepath.Join(dir, ".env"))
	must(t, err)
	if string(b) != "DB_USER=app\n" {
		t.Fatalf(".env = %q", b)
	}

	// An existing .env stays as it is.
	must(t, os.WriteFile(filepath.Join(dir, ".env"), []byte("DB_USER=mine\n"), 0o600))
	if got, err := seedEnv(dir); err != nil || got != "" {
		t.Fatalf("got %q, %v", got, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, ".env")); string(b) != "DB_USER=mine\n" {
		t.Fatalf(".env overwritten: %q", b)
	}
}

func TestComposeStartsTheServicesThatRunFromImages(t *testing.T) {
	var p composeProject
	must(t, json.Unmarshal([]byte(`{"services": {
		"appserver": {"build": {"context": "/work"}, "depends_on": {"postgres": {}, "redis": {}}},
		"appclient": {"build": {"context": "/work/app_client"}, "depends_on": {"appserver": {}}},
		"postgres": {"image": "pgvector/pgvector:pg18"},
		"redis": {"image": "redis:alpine"},
		"adminer": {"image": "adminer", "depends_on": {"postgres": {}}},
		"worker": {"image": "shop-worker", "depends_on": {"appserver": {}}}
	}}`), &p))
	start, left := composeServices(p)
	if !slices.Equal(start, []string{"adminer", "postgres", "redis"}) || !slices.Equal(left, []string{"appclient", "appserver", "worker"}) {
		t.Fatalf("start %v, left %v", start, left)
	}
}

func TestBindSourcesInsideTheRepositoryThatAreMissing(t *testing.T) {
	dir := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(dir, "docker", "init"), 0o755))
	var p composeProject
	must(t, json.Unmarshal([]byte(`{"services": {
		"postgres": {"volumes": [
			{"type": "bind", "source": "`+dir+`/data/postgres"},
			{"type": "bind", "source": "`+dir+`/docker/init"},
			{"type": "volume", "source": "pgdata"},
			{"type": "bind", "source": "/var/run/docker.sock"},
			{"type": "bind", "source": "`+dir+`/../elsewhere"}
		]},
		"redis": {"volumes": [{"type": "bind", "source": "`+dir+`/data/redis"}, {"type": "bind", "source": "`+dir+`/data/redis"}]},
		"app": {"volumes": [{"type": "bind", "source": "`+dir+`/data/app"}]}
	}}`), &p))
	got := bindSources(p, []string{"postgres", "redis"}, dir)
	want := []string{filepath.Join(dir, "data/postgres"), filepath.Join(dir, "data/redis")}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
