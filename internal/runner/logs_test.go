package runner

import (
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
)

func TestLogsOfServersAreFoundWhereTheyWrite(t *testing.T) {
	p := newFakeProc(t)
	p.agentTree()
	work := t.TempDir()
	// The agent started the server with its output in a file; the shell
	// that did so ended, and the server's own output goes to a pipe.
	logFile := filepath.Join(work, "run_server.log")
	must(t, os.WriteFile(logFile, []byte("ready on :3000\n"), 0o644))
	p.proc(30, runnerPid, "/work", "sh", "-c", "mise run run_server > /tmp/run_server.log 2>&1")
	p.proc(31, 30, "/work", "node", "next", "dev")
	p.listen(31, 3000, 5151)
	must(t, os.Symlink("pipe:[99]", filepath.Join(p.root, "31", "fd", "1")))
	must(t, os.Symlink(logFile, filepath.Join(p.root, "30", "fd", "1")))
	must(t, os.Symlink("/dev/null", filepath.Join(p.root, "30", "fd", "2")))

	services := t.TempDir()
	must(t, os.WriteFile(filepath.Join(services, "8000.log"), []byte("Traceback: boom\n"), 0o600))
	must(t, os.WriteFile(filepath.Join(services, "compose.log"), []byte("pulling postgres\n"), 0o600))
	// A server that still starts writes its log but does not listen yet.
	must(t, os.WriteFile(filepath.Join(services, "4000.log"), []byte("compiling\n"), 0o600))
	p.proc(40, runnerPid, "/work", "sh", "-c", "npm run dev")
	must(t, os.Symlink(filepath.Join(services, "4000.log"), filepath.Join(p.root, "40", "fd", "1")))
	must(t, os.WriteFile(filepath.Join(services, "notes.txt"), nil, 0o600))

	b := &logBook{proc: procFS{p.root}, self: runnerPid, serviceDir: services, listening: func() []int { return []int{3000, 5432} }}
	ctx := context.Background()
	var ids []string
	for _, s := range b.sources(ctx) {
		ids = append(ids, s.ID+" "+strconv.FormatBool(s.Ended))
	}
	if want := []string{"port:3000 false", "port:4000 false", "port:8000 true", "compose false"}; !slices.Equal(ids, want) {
		t.Fatalf("sources %v, want %v", ids, want)
	}
	for source, want := range map[string]string{
		"port:3000": "ready on :3000\n",
		"port:8000": "Traceback: boom\n",
		"compose":   "pulling postgres\n",
	} {
		if got, ok := b.read(ctx, source); !ok || string(got) != want {
			t.Errorf("%s: %q %v", source, got, ok)
		}
	}
	for _, source := range []string{"port:5432", "port:x", "compose:postgres", "../etc/passwd"} {
		if _, ok := b.read(ctx, source); ok {
			t.Errorf("%s has a log", source)
		}
	}
}

func TestTheHostReadsLogsThroughTheForwardListener(t *testing.T) {
	services := t.TempDir()
	must(t, os.WriteFile(filepath.Join(services, "8000.log"), []byte("Traceback: boom\n"), 0o600))
	b := &logBook{proc: procFS{t.TempDir()}, self: runnerPid, serviceDir: services, listening: func() []int { return nil }}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go forward(ctx, ln, "secret", b)
	addr := ln.Addr().String()

	read := func(line string) (string, string) {
		t.Helper()
		c, reply := dialForward(t, addr, line)
		defer c.Close()
		rest, _ := io.ReadAll(c)
		return reply, string(rest)
	}
	if reply, body := read("secret logs list\n"); reply != "ok" || body != `[{"id":"port:8000","label":"Port 8000","ended":true}]` {
		t.Fatalf("list: %q %q", reply, body)
	}
	if reply, body := read("secret logs port:8000\n"); reply != "ok" || body != "Traceback: boom\n" {
		t.Fatalf("port: %q %q", reply, body)
	}
	if reply, _ := read("secret logs port:3000\n"); reply != "error no log for port:3000" {
		t.Fatalf("no log: %q", reply)
	}
	if reply, _ := read("wrong logs list\n"); reply != "closed" {
		t.Fatalf("a wrong key got %q", reply)
	}
}
