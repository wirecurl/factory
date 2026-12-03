package runner

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// People read what the sandbox's servers print through the host, which
// asks the runner on its forward listener with "<key> logs <source>". A
// source is "list", for what there is to read, "port:<n>" for the server
// on a port, "compose:<service>" for a Compose service, "compose" for how
// the runner started the Compose services, "app:setup" for the app's setup
// and "app:<n>" for its n-th start command.

// LogSource is something whose output can be read.
type LogSource struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Ended marks the log of a server that no longer runs.
	Ended bool `json:"ended,omitempty"`
}

// logTail is how much of a log is read: its end.
const logTail = 128 << 10

// logBook finds the logs of the sandbox's servers.
type logBook struct {
	proc       procFS
	self       int
	serviceDir string // where the servers the runner starts write
	socket     string // the Docker engine's, "" without one
	listening  func() []int
}

func newLogBook(serviceDir string) *logBook {
	return &logBook{proc: procFS{root: "/proc"}, self: os.Getpid(), serviceDir: serviceDir, socket: dockerSocket, listening: listeningPorts}
}

// sources lists the servers that have something to read, ports first.
func (b *logBook) sources(ctx context.Context) []LogSource {
	var out []LogSource
	seen := map[int]bool{}
	for _, port := range b.listening() {
		if port == 0 || seen[port] || b.portFile(port) == "" {
			continue
		}
		seen[port] = true
		out = append(out, LogSource{ID: "port:" + strconv.Itoa(port), Label: "Port " + strconv.Itoa(port)})
	}
	// Servers the runner started that do not listen: still starting while
	// something writes their log, ended when nothing does.
	if entries, err := os.ReadDir(b.serviceDir); err == nil {
		for _, e := range entries {
			port, err := strconv.Atoi(strings.TrimSuffix(e.Name(), ".log"))
			if err != nil || !strings.HasSuffix(e.Name(), ".log") || seen[port] {
				continue
			}
			seen[port] = true
			ended := !b.writing(filepath.Join(b.serviceDir, e.Name()))
			out = append(out, LogSource{ID: "port:" + strconv.Itoa(port), Label: "Port " + strconv.Itoa(port), Ended: ended})
		}
	}
	slices.SortStableFunc(out, func(a, c LogSource) int { return strings.Compare(a.ID, c.ID) })
	out = append(out, b.appSources()...)
	for _, c := range b.composeContainers(ctx) {
		out = append(out, LogSource{ID: "compose:" + c.service, Label: c.service, Ended: c.state != "running"})
	}
	if _, err := os.Stat(filepath.Join(b.serviceDir, "compose.log")); err == nil {
		out = append(out, LogSource{ID: "compose", Label: "Compose start"})
	}
	return out
}

// appSources are the logs of the app's setup and start commands.
func (b *logBook) appSources() []LogSource {
	var out []LogSource
	path := filepath.Join(b.serviceDir, "app-setup.log")
	if _, err := os.Stat(path); err == nil {
		out = append(out, LogSource{ID: "app:setup", Label: "App setup", Ended: !b.writing(path)})
	}
	for n := 1; ; n++ {
		path := filepath.Join(b.serviceDir, "app-"+strconv.Itoa(n)+".log")
		if _, err := os.Stat(path); err != nil {
			break
		}
		out = append(out, LogSource{ID: "app:" + strconv.Itoa(n), Label: "App start " + strconv.Itoa(n), Ended: !b.writing(path)})
	}
	return out
}

// read returns the end of a source's log.
func (b *logBook) read(ctx context.Context, source string) ([]byte, bool) {
	switch kind, arg, _ := strings.Cut(source, ":"); kind {
	case "port":
		port, err := strconv.Atoi(arg)
		if err != nil || port < 1 || port > 65535 {
			return nil, false
		}
		if path := b.portFile(port); path != "" {
			return []byte(tail(path, logTail)), true
		}
		path := filepath.Join(b.serviceDir, strconv.Itoa(port)+".log")
		if _, err := os.Stat(path); err != nil {
			return nil, false
		}
		return []byte(tail(path, logTail)), true
	case "app":
		if n, err := strconv.Atoi(arg); arg != "setup" && (err != nil || n < 1) {
			return nil, false
		}
		path := filepath.Join(b.serviceDir, "app-"+arg+".log")
		if _, err := os.Stat(path); err != nil {
			return nil, false
		}
		return []byte(tail(path, logTail)), true
	case "compose":
		if arg == "" {
			path := filepath.Join(b.serviceDir, "compose.log")
			if _, err := os.Stat(path); err != nil {
				return nil, false
			}
			return []byte(tail(path, logTail)), true
		}
		for _, c := range b.composeContainers(ctx) {
			if c.service == arg {
				return b.containerLog(ctx, c.id), true
			}
		}
	}
	return nil, false
}

// portFile is the file the server on port writes its output to, found
// from the socket's owner up to what started it; "" when it writes to
// none, as when its output went to the agent's tool and so is gone.
func (b *logBook) portFile(port int) string {
	for _, pid := range b.proc.ownerChain(port, b.self) {
		for _, fd := range []string{"1", "2"} {
			target, err := os.Readlink(b.proc.path(strconv.Itoa(pid), "fd", fd))
			if err != nil || !filepath.IsAbs(target) || strings.HasPrefix(target, "/dev/") {
				continue
			}
			if st, err := os.Stat(target); err == nil && st.Mode().IsRegular() {
				return target
			}
		}
	}
	return ""
}

// writing says whether a process has path open for its output.
func (b *logBook) writing(path string) bool {
	for _, pid := range b.proc.pids() {
		for _, fd := range []string{"1", "2"} {
			if t, err := os.Readlink(b.proc.path(strconv.Itoa(pid), "fd", fd)); err == nil && t == path {
				return true
			}
		}
	}
	return false
}

type composeContainer struct{ id, service, state string }

// composeContainers asks the sandbox's Docker for the containers of
// Compose services, running or not.
func (b *logBook) composeContainers(ctx context.Context) []composeContainer {
	if b.socket == "" {
		return nil
	}
	if _, err := os.Stat(b.socket); err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	client := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", b.socket)
		},
	}}
	defer client.CloseIdleConnections()
	req, _ := http.NewRequestWithContext(ctx, "GET", `http://docker/containers/json?all=1&filters={"label":["com.docker.compose.service"]}`, nil)
	res, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	var list []struct {
		ID     string            `json:"Id"`
		State  string            `json:"State"`
		Labels map[string]string `json:"Labels"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(res.Body).Decode(&list) != nil {
		return nil
	}
	var out []composeContainer
	for _, c := range list {
		if s := c.Labels["com.docker.compose.service"]; s != "" {
			out = append(out, composeContainer{id: c.ID, service: s, state: c.State})
		}
	}
	slices.SortFunc(out, func(a, c composeContainer) int { return strings.Compare(a.service, c.service) })
	return out
}

// containerLog is the end of what a container printed, as docker logs
// shows it.
func (b *logBook) containerLog(ctx context.Context, id string) []byte {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "docker", "logs", "--tail", "500", id).CombinedOutput()
	if err != nil && len(out) == 0 {
		return []byte(err.Error())
	}
	if len(out) > logTail {
		out = out[len(out)-logTail:]
	}
	return out
}
