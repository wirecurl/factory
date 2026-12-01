package runner

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"factory/internal/event"
)

func TestListeningPortsAreReadFromProc(t *testing.T) {
	// As gVisor shows a server on 127.0.0.1:3000, one on [::]:5173, and a
	// connection that is not listening.
	tcp := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   1: 0100007F:0BB8 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0        2 1 0000000000000000 0 0 0 0 -1
   2: 0100007F:9C40 0100007F:0BB8 01 00000000:00000000 00:00000000 00000000  1000        0        3 1 0000000000000000 0 0 0 0 -1
`
	tcp6 := `  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000000000000000000000000000:1435 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0        1 1 0000000000000000 0 0 0 0 -1
`
	got := append(parseListening(strings.NewReader(tcp)), parseListening(strings.NewReader(tcp6))...)
	if !slices.Equal(got, []int{3000, 5173}) {
		t.Fatalf("ports = %v", got)
	}
}

func dialForward(t *testing.T, addr, line string) (net.Conn, string) {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprint(c, line)
	reply, err := readLine(c, 256)
	if err != nil {
		reply = "closed"
	}
	return c, reply
}

func TestForwardReachesALocalhostServer(t *testing.T) {
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "hello from "+r.Host)
	}))
	defer app.Close()
	port := app.Listener.Addr().(*net.TCPAddr).Port

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go forward(ctx, ln, "secret", nil)
	addr := ln.Addr().String()

	c, reply := dialForward(t, addr, fmt.Sprintf("secret %d\n", port))
	if reply != "ok" {
		t.Fatalf("reply = %q", reply)
	}
	fmt.Fprintf(c, "GET / HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n")
	res, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	c.Close()
	if string(body) != "hello from localhost" {
		t.Fatalf("body = %q", body)
	}

	if c, reply := dialForward(t, addr, fmt.Sprintf("wrong %d\n", port)); reply != "closed" {
		t.Fatalf("a wrong key got %q", reply)
	} else {
		c.Close()
	}
	if c, reply := dialForward(t, addr, fmt.Sprintf("secret %d\n", event.ForwardPort)); reply != "error invalid port" {
		t.Fatalf("the forward port itself got %q", reply)
	} else {
		c.Close()
	}
	app.Close()
	if c, reply := dialForward(t, addr, fmt.Sprintf("secret %d\n", port)); !strings.HasPrefix(reply, "error nothing is listening") {
		t.Fatalf("a closed port got %q", reply)
	} else {
		c.Close()
	}
}

func TestPromptPutsPicturesBeforeTheText(t *testing.T) {
	got := promptBlocks(event.Command{Text: "what is this?", Images: []event.Image{{MimeType: "image/png", Data: "AAAA"}}})
	if len(got) != 2 || got[0]["type"] != "image" || got[0]["data"] != "AAAA" || got[1]["text"] != "what is this?" {
		t.Fatalf("blocks = %v", got)
	}
	if got := promptBlocks(event.Command{Images: []event.Image{{MimeType: "image/png", Data: "AAAA"}}}); len(got) != 1 {
		t.Fatalf("a picture alone gave %v", got)
	}
}

func TestReachableKeepsPortsThatAnswerOnLocalhost(t *testing.T) {
	answers := map[int]bool{3000: true, 7777: false}
	dials := map[int]int{}
	r := reachable{dial: func(p int) bool { dials[p]++; return answers[p] }}

	if got := r.filter([]int{3000, 7777}); !slices.Equal(got, []int{3000}) {
		t.Fatalf("first = %v, want [3000]", got)
	}
	// A port that answered is not tried again while it shows; one that did
	// not is, and counts once it answers.
	answers[7777] = true
	if got := r.filter([]int{3000, 7777}); !slices.Equal(got, []int{3000, 7777}) {
		t.Fatalf("second = %v, want both", got)
	}
	if dials[3000] != 1 || dials[7777] != 2 {
		t.Fatalf("dials = %v, want 3000 once and 7777 twice", dials)
	}
	// A port that went away is tried again when it shows again.
	r.filter([]int{7777})
	answers[3000] = false
	if got := r.filter([]int{3000, 7777}); !slices.Equal(got, []int{7777}) {
		t.Fatalf("third = %v, want [7777]", got)
	}
}

func TestDockerPortsShowOnlyWhenTheyAnswerHTTP(t *testing.T) {
	clock := time.Unix(0, 0)
	web := map[int]bool{}
	probes := map[int]int{}
	w := dockerWeb{
		fromDocker: func(p int) bool { return p != 3000 },
		speaksHTTP: func(p int) bool { probes[p]++; return web[p] },
		now:        func() time.Time { return clock },
	}
	// The agent's dev server passes; Postgres does not; Mailpit's web
	// interface is not up yet behind Docker's proxy.
	if got := w.filter([]int{3000, 5432, 8025}); !slices.Equal(got, []int{3000}) {
		t.Fatalf("got %v", got)
	}
	if !w.docker(5432) || w.docker(3000) {
		t.Fatal("docker() is wrong")
	}
	// Tried again after a while, not on every look.
	clock = clock.Add(time.Second)
	w.filter([]int{3000, 5432, 8025})
	if probes[8025] != 1 || probes[3000] != 0 {
		t.Fatalf("probes %v", probes)
	}
	web[8025] = true
	clock = clock.Add(2 * time.Second)
	if got := w.filter([]int{3000, 5432, 8025}); !slices.Equal(got, []int{3000, 8025}) {
		t.Fatalf("got %v", got)
	}
	// Once it answered HTTP, it is not asked again.
	clock = clock.Add(time.Minute)
	w.filter([]int{3000, 5432, 8025})
	if probes[8025] != 2 {
		t.Fatalf("probes %v", probes)
	}
	// A port that never answers HTTP is given up on.
	clock = clock.Add(dockerProbeFor)
	n := probes[5432]
	w.filter([]int{3000, 5432, 8025})
	if probes[5432] != n {
		t.Fatal("still asking Postgres for HTTP")
	}
	// A port that goes away is forgotten.
	w.filter([]int{3000})
	if w.docker(5432) {
		t.Fatal("kept a port that went away")
	}
}

func TestSpeaksHTTP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_, _ = io.WriteString(c, "HTTP/1.0 200 OK\r\n\r\n")
			c.Close()
		}
	}()
	if !speaksHTTP(ln.Addr().(*net.TCPAddr).Port) {
		t.Fatal("an HTTP server does not speak HTTP")
	}
	other, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	defer other.Close()
	go func() {
		for {
			c, err := other.Accept()
			if err != nil {
				return
			}
			_, _ = io.WriteString(c, "-ERR wrong\r\n")
			c.Close()
		}
	}()
	if speaksHTTP(other.Addr().(*net.TCPAddr).Port) {
		t.Fatal("a Redis-like server speaks HTTP")
	}
}

func TestDockerPortsAreKnownByWhatDockerPublishes(t *testing.T) {
	clock := time.Unix(0, 0)
	published := map[int]bool{}
	w := dockerWeb{
		// The runner cannot see who owns Docker's sockets.
		fromDocker: func(int) bool { return false },
		published:  func(p int) bool { return published[p] },
		speaksHTTP: func(p int) bool { return p == 8025 },
		now:        func() time.Time { return clock },
	}
	// Postgres listens a moment before Docker lists its container.
	if got := w.filter([]int{3000, 5432}); !slices.Equal(got, []int{3000, 5432}) {
		t.Fatalf("got %v", got)
	}
	published[5432], published[8025] = true, true
	clock = clock.Add(2 * time.Second)
	if got := w.filter([]int{3000, 5432, 8025}); !slices.Equal(got, []int{3000, 8025}) {
		t.Fatalf("got %v", got)
	}
	if !w.docker(5432) || !w.docker(8025) || w.docker(3000) {
		t.Fatal("docker() is wrong")
	}
}

func TestDockerPublishedAsksTheEngine(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "docker.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/containers/json" {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, `[{"Ports":[{"PrivatePort":5432,"PublicPort":5432,"Type":"tcp"},{"PrivatePort":5432,"PublicPort":5432,"Type":"tcp"}]},
			{"Ports":[{"PrivatePort":6379,"Type":"tcp"},{"PrivatePort":53,"PublicPort":1053,"Type":"udp"}]}]`)
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	got := dockerPublished(context.Background(), sock)
	if len(got) != 1 || !got[5432] {
		t.Fatalf("published %v", got)
	}
	if got := dockerPublished(context.Background(), filepath.Join(t.TempDir(), "none.sock")); got != nil {
		t.Fatalf("without Docker: %v", got)
	}
}
