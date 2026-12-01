package runner

import (
	"bufio"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"factory/internal/event"
)

// The host reaches ports inside the sandbox through the runner. It connects
// to the forward listener, sends "<key> <port>\n", and gets "ok\n" or
// "error <why>\n". After ok the connection is spliced to that port on
// localhost, so servers that listen on localhost only, as dev servers often
// do, can be published too. Only the host knows the key.

// forward accepts the host's connections on ln until ctx ends.
func forward(ctx context.Context, ln net.Listener, key string, logs *logBook) {
	go func() {
		<-ctx.Done()
		ln.Close()
	}()
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go serveForward(ctx, c, key, logs)
	}
}

func serveForward(ctx context.Context, c net.Conn, key string, logs *logBook) {
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	line, err := readLine(c, 256)
	_ = c.SetReadDeadline(time.Time{})
	fields := strings.Fields(line)
	if err != nil || len(fields) < 2 || subtle.ConstantTimeCompare([]byte(fields[0]), []byte(key)) != 1 {
		c.Close()
		return
	}
	if fields[1] == "logs" && len(fields) == 3 && logs != nil {
		serveLogs(ctx, c, logs, fields[2])
		return
	}
	if len(fields) != 2 {
		c.Close()
		return
	}
	port, err := strconv.Atoi(fields[1])
	if err != nil || port < 1 || port > 65535 || port == event.ForwardPort {
		fmt.Fprintf(c, "error invalid port\n")
		c.Close()
		return
	}
	target, err := dialLocal(port)
	if err != nil {
		fmt.Fprintf(c, "error nothing is listening on port %d\n", port)
		c.Close()
		return
	}
	if _, err := io.WriteString(c, "ok\n"); err != nil {
		c.Close()
		target.Close()
		return
	}
	splice(c, target)
}

// serveLogs answers "ok" and a source's log, or the list of sources, and
// closes the connection.
func serveLogs(ctx context.Context, c net.Conn, logs *logBook, source string) {
	defer c.Close()
	_ = c.SetWriteDeadline(time.Now().Add(30 * time.Second))
	if source == "list" {
		b, _ := json.Marshal(logs.sources(ctx))
		_, _ = io.WriteString(c, "ok\n")
		_, _ = c.Write(b)
		return
	}
	b, ok := logs.read(ctx, source)
	if !ok {
		_, _ = io.WriteString(c, "error no log for "+source+"\n")
		return
	}
	_, _ = io.WriteString(c, "ok\n")
	_, _ = c.Write(b)
}

// readLine reads up to a newline one byte at a time, so nothing after it is
// consumed.
func readLine(r io.Reader, max int) (string, error) {
	var b []byte
	one := make([]byte, 1)
	for len(b) < max {
		if _, err := io.ReadFull(r, one); err != nil {
			return "", err
		}
		if one[0] == '\n' {
			return string(b), nil
		}
		b = append(b, one[0])
	}
	return "", errors.New("line too long")
}

func dialLocal(port int) (net.Conn, error) {
	var err error
	for _, host := range []string{"127.0.0.1", "::1"} {
		var c net.Conn
		if c, err = net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), 3*time.Second); err == nil {
			return c, nil
		}
	}
	return nil, err
}

// splice copies both ways until both sides are done.
func splice(a, b net.Conn) {
	done := make(chan struct{}, 2)
	cp := func(dst, src net.Conn) {
		_, _ = io.Copy(dst, src)
		if tc, ok := dst.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		} else {
			dst.Close()
		}
		done <- struct{}{}
	}
	go cp(a, b)
	go cp(b, a)
	<-done
	<-done
	a.Close()
	b.Close()
}

// watchPorts reports the ports something listens on in the sandbox whenever
// they change, each with the command that started its server when that can
// be told.
func watchPorts(ctx context.Context, em *emitter, every time.Duration, proc procFS, agents *pidSet, envs serviceEnv) {
	var last []int
	commands := map[int][2]string{} // port to command and directory, while it listens
	reach := reachable{dial: listening}
	self := os.Getpid()
	var published map[int]bool
	web := dockerWeb{
		fromDocker: func(port int) bool { return proc.fromDockerPort(port, self) },
		published:  func(port int) bool { return published[port] },
		speaksHTTP: speaksHTTP,
		now:        time.Now,
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		published = dockerPublished(ctx, dockerSocket)
		now := web.filter(reach.filter(listeningPorts()))
		if !slices.Equal(now, last) {
			ports := make([]event.Port, 0, len(now))
			seen := map[int][2]string{}
			for _, p := range now {
				if web.docker(p) {
					ports = append(ports, event.Port{Port: p, Docker: true})
					continue
				}
				cmd, ok := commands[p]
				if !ok {
					c, dir, pid := proc.starter(p, agents.snapshot(), self)
					cmd = [2]string{c, dir}
					if c != "" {
						_ = envs.save(p, c, dir, envBeyond(proc.environ(pid), os.Environ()))
					}
				}
				seen[p] = cmd
				ports = append(ports, event.Port{Port: p, Command: cmd[0], Dir: cmd[1]})
			}
			commands = seen
			em.emit(event.PreviewPorts, map[string]any{"ports": ports})
			last = now
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// listeningPorts reads the sandbox's listening TCP sockets from /proc. The
// sandbox has its own network namespace, so these are its ports only.
func listeningPorts() []int {
	var ports []int
	for _, name := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		f, err := os.Open(name)
		if err != nil {
			continue
		}
		ports = append(ports, parseListening(f)...)
		f.Close()
	}
	slices.Sort(ports)
	ports = slices.Compact(ports)
	return slices.DeleteFunc(ports, func(p int) bool { return p == event.ForwardPort })
}

// parseListening reads one /proc/net/tcp table and returns the ports in
// state LISTEN.
func parseListening(r io.Reader) []int {
	var ports []int
	sc := bufio.NewScanner(r)
	sc.Scan() // header
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 4 || f[3] != "0A" {
			continue
		}
		i := strings.LastIndexByte(f[1], ':')
		if i < 0 {
			continue
		}
		if p, err := strconv.ParseUint(f[1][i+1:], 16, 16); err == nil && p > 0 {
			ports = append(ports, int(p))
		}
	}
	return ports
}

// reachable keeps the listening ports that answer on localhost. Under
// gVisor the sandbox's socket tables also hold the sockets of containers
// its own Docker runs, which listen in their own network: only the ports
// Docker publishes reach them from here. A port is tried when it first
// shows, and again while it does not answer.
type reachable struct {
	dial func(port int) bool
	ok   map[int]bool
}

func (r *reachable) filter(ports []int) []int {
	if r.ok == nil {
		r.ok = map[int]bool{}
	}
	seen := make(map[int]bool, len(ports))
	out := ports[:0:0]
	for _, p := range ports {
		seen[p] = true
		if !r.ok[p] && r.dial(p) {
			r.ok[p] = true
		}
		if r.ok[p] {
			out = append(out, p)
		}
	}
	for p := range r.ok {
		if !seen[p] {
			delete(r.ok, p)
		}
	}
	return out
}

// dockerWeb keeps, of the ports the sandbox's Docker publishes, those that
// answer HTTP: a database or a cache has nothing to show in the preview.
// Docker's proxy listens before the container's server is up, so a port
// that does not answer yet is tried again, less often each time, until
// dockerProbeFor has passed since it showed. Other ports pass as they are.
type dockerWeb struct {
	fromDocker func(port int) bool
	// published tells the ports Docker says it publishes. The runner runs
	// as the image's user and cannot see who owns the sockets of Docker's
	// processes, which belong to root and the containers' users; and a
	// port may show before Docker lists it, so it is asked again while
	// the port is new.
	published  func(port int) bool
	speaksHTTP func(port int) bool
	now        func() time.Time
	ports      map[int]*dockerPort
}

type dockerPort struct {
	docker, http bool
	first, next  time.Time
	wait         time.Duration
}

// dockerProbeFor bounds how long a port of Docker's is tried for HTTP.
const dockerProbeFor = 3 * time.Minute

func (w *dockerWeb) filter(ports []int) []int {
	if w.ports == nil {
		w.ports = map[int]*dockerPort{}
	}
	now := w.now()
	seen := make(map[int]bool, len(ports))
	out := ports[:0:0]
	for _, p := range ports {
		seen[p] = true
		st := w.ports[p]
		if st == nil {
			st = &dockerPort{docker: w.fromDocker(p), first: now, next: now, wait: 2 * time.Second}
			w.ports[p] = st
		}
		if !st.docker && w.published != nil && now.Sub(st.first) <= dockerProbeFor && w.published(p) {
			st.docker, st.first, st.next = true, now, now
		}
		if st.docker && !st.http && !now.Before(st.next) && now.Sub(st.first) <= dockerProbeFor {
			st.http = w.speaksHTTP(p)
			st.next, st.wait = now.Add(st.wait), st.wait*2
		}
		if !st.docker || st.http {
			out = append(out, p)
		}
	}
	for p := range w.ports {
		if !seen[p] {
			delete(w.ports, p)
		}
	}
	return out
}

// docker tells whether the sandbox's Docker holds port, as last filtered.
func (w *dockerWeb) docker(port int) bool {
	st := w.ports[port]
	return st != nil && st.docker
}

// dockerPublished asks the sandbox's Docker which ports its running
// containers publish; none when there is no Docker or it does not answer.
func dockerPublished(ctx context.Context, socket string) map[int]bool {
	if _, err := os.Stat(socket); err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	client := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		},
	}}
	defer client.CloseIdleConnections()
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://docker/containers/json", nil)
	res, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	var containers []struct {
		Ports []struct {
			PublicPort int    `json:"PublicPort"`
			Type       string `json:"Type"`
		} `json:"Ports"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&containers) != nil {
		return nil
	}
	out := map[int]bool{}
	for _, c := range containers {
		for _, p := range c.Ports {
			if p.PublicPort > 0 && p.Type == "tcp" {
				out[p.PublicPort] = true
			}
		}
	}
	return out
}

// speaksHTTP asks the server on port for its front page and tells whether
// the answer is HTTP.
func speaksHTTP(port int) bool {
	c, err := dialLocal(port)
	if err != nil {
		return false
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := io.WriteString(c, "HEAD / HTTP/1.0\r\nHost: localhost\r\n\r\n"); err != nil {
		return false
	}
	b := make([]byte, 5)
	_, err = io.ReadFull(c, b)
	return err == nil && string(b) == "HTTP/"
}
