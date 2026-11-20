package runner

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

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
	go forward(ctx, ln, "secret")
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
