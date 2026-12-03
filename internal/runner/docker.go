package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"factory/internal/event"
)

// A sandbox on the host's Docker runtime has a Docker engine of its own, so
// a repository's Compose services run beside the agent as on a developer's
// machine: their published ports are on the sandbox's localhost, where the
// preview finds them. The host starts such a sandbox as root; the runner
// waits until the host has locked the sandbox's network, starts the engine,
// and goes on as the image's user, who may use the engine.

const (
	dockerSocket = "/var/run/docker.sock"
	dockerLog    = "/tmp/factory-dockerd.log"
	// sandboxUser is the image's user the agent runs as.
	sandboxUser = "node"
)

// dockerWanted tells whether this sandbox is to have Docker inside.
func dockerWanted() bool {
	return os.Getenv("FACTORY_DOCKER") == "1" && os.Geteuid() == 0
}

// awaitNetwork reads commands until the host says the network is locked
// and returns the ones that came before, to be handled after.
func awaitNetwork(cmds <-chan event.Command, timeout time.Duration) ([]event.Command, error) {
	var early []event.Command
	deadline := time.After(timeout)
	for {
		select {
		case c, ok := <-cmds:
			if !ok {
				return early, errors.New("the host went away before the sandbox's network was ready")
			}
			if c.Type == "network" {
				return early, nil
			}
			early = append(early, c)
		case <-deadline:
			return early, fmt.Errorf("the host did not ready the sandbox's network within %s", timeout)
		}
	}
}

// prepend yields first the given commands, then the rest of cmds.
func prepend(first []event.Command, cmds <-chan event.Command) <-chan event.Command {
	if len(first) == 0 {
		return cmds
	}
	out := make(chan event.Command)
	go func() {
		defer close(out)
		for _, c := range first {
			out <- c
		}
		for c := range cmds {
			out <- c
		}
	}()
	return out
}

// startDockerd starts the sandbox's Docker engine in the background. It
// takes the sandbox's proxy settings from the environment for pulling
// images. Its output goes where the agent can read it.
func startDockerd() error {
	logf, err := os.OpenFile(dockerLog, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	cmd := exec.Command("dockerd")
	cmd.Stdout, cmd.Stderr = logf, logf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		logf.Close()
		return fmt.Errorf("start dockerd: %w", err)
	}
	go func() {
		_ = cmd.Wait()
		logf.Close()
	}()
	return nil
}

// dropToUser makes the runner and all it starts from now on run as the
// image's user, with that user's groups, among them the one that may use
// the Docker socket.
func dropToUser(name string) error {
	u, err := user.Lookup(name)
	if err != nil {
		return err
	}
	uid, err := strconv.Atoi(u.Uid)
	if err != nil {
		return err
	}
	gid, err := strconv.Atoi(u.Gid)
	if err != nil {
		return err
	}
	var groups []int
	if ids, err := u.GroupIds(); err == nil {
		for _, s := range ids {
			if g, err := strconv.Atoi(s); err == nil {
				groups = append(groups, g)
			}
		}
	}
	if err := syscall.Setgroups(groups); err != nil {
		return fmt.Errorf("setgroups: %w", err)
	}
	if err := syscall.Setgid(gid); err != nil {
		return fmt.Errorf("setgid: %w", err)
	}
	if err := syscall.Setuid(uid); err != nil {
		return fmt.Errorf("setuid: %w", err)
	}
	for k, v := range map[string]string{"HOME": u.HomeDir, "USER": u.Username, "LOGNAME": u.Username} {
		_ = os.Setenv(k, v)
	}
	return nil
}

// waitDocker waits until the engine answers on its socket.
func waitDocker(ctx context.Context, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		if c, err := net.Dial("unix", dockerSocket); err == nil {
			c.Close()
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("Docker did not start within %s, see %s", timeout, dockerLog)
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// writeDockerProxies tells the Docker client in home to hand the sandbox's
// proxy to containers and builds, which reach the outside only through it.
// Other settings in the client's configuration stay.
func writeDockerProxies(home string, env func(string) string) error {
	proxy := env("HTTPS_PROXY")
	if proxy == "" {
		return nil
	}
	path := filepath.Join(home, ".docker", "config.json")
	conf := map[string]any{}
	if b, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(b, &conf); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	proxies, _ := conf["proxies"].(map[string]any)
	if proxies == nil {
		proxies = map[string]any{}
	}
	proxies["default"] = map[string]string{
		"httpProxy":  env("HTTP_PROXY"),
		"httpsProxy": proxy,
		"noProxy":    env("NO_PROXY"),
	}
	conf["proxies"] = proxies
	b, err := json.MarshalIndent(conf, "", "\t")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o600)
}

// composeFiles are the names Docker Compose looks for, in its order.
var composeFiles = []string{"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"}

// composeFile returns the Compose file in dir, or "".
func composeFile(dir string) string {
	for _, name := range composeFiles {
		if st, err := os.Stat(filepath.Join(dir, name)); err == nil && !st.IsDir() {
			return name
		}
	}
	return ""
}

// envTemplates are the names under which repositories ship a template of
// their .env, in the order they are looked for.
var envTemplates = []string{".env.example", ".env.sample", ".env.dist", ".env.template"}

// seedEnv does what a repository's setup notes ask of a developer before
// "docker compose up": copy the template of .env to .env. It does so only
// when there is no .env and Git ignores it, so the copy never shows up as a
// change. It returns the template it copied, or "".
func seedEnv(dir string) (string, error) {
	env := filepath.Join(dir, ".env")
	if _, err := os.Lstat(env); !os.IsNotExist(err) {
		return "", nil
	}
	for _, name := range envTemplates {
		st, err := os.Lstat(filepath.Join(dir, name))
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		if exec.Command("git", "-C", dir, "check-ignore", "-q", ".env").Run() != nil {
			return "", nil
		}
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(env, b, 0o600); err != nil {
			return "", err
		}
		return name, nil
	}
	return "", nil
}

// composeTimeout bounds the first start, which pulls or builds images.
const composeTimeout = 15 * time.Minute

// composeProject is what "docker compose config" says of a project, as far
// as the start needs it.
type composeProject struct {
	Services map[string]composeService `json:"services"`
}

type composeService struct {
	Image     string          `json:"image"`
	Build     json.RawMessage `json:"build"`
	DependsOn map[string]any  `json:"depends_on"`
	Volumes   []struct {
		Type   string `json:"type"`
		Source string `json:"source"`
	} `json:"volumes"`
}

// composeServices splits a project's services into those the sandbox
// starts and those it leaves to the agent. It starts the services that run
// from an image, such as a database, a cache or a mail catcher: what a
// developer starts with Compose to run the application from its sources.
// Services built from the repository are the application itself; they
// stay with the agent, as does a service that depends on one.
func composeServices(p composeProject) (start, left []string) {
	ok := map[string]bool{}
	for name, s := range p.Services {
		ok[name] = len(s.Build) == 0 || string(s.Build) == "null"
	}
	for changed := true; changed; {
		changed = false
		for name, s := range p.Services {
			if !ok[name] {
				continue
			}
			for dep := range s.DependsOn {
				if !ok[dep] {
					ok[name], changed = false, true
					break
				}
			}
		}
	}
	for name := range p.Services {
		if ok[name] {
			start = append(start, name)
		} else {
			left = append(left, name)
		}
	}
	slices.Sort(start)
	slices.Sort(left)
	return start, left
}

// bindSources returns the directories that services bind-mount from inside
// dir and that do not exist yet. Docker would create them as root, so that
// the agent could not write there; the runner creates them first.
func bindSources(p composeProject, services []string, dir string) []string {
	var out []string
	for _, name := range services {
		for _, v := range p.Services[name].Volumes {
			if v.Type != "bind" || v.Source == "" {
				continue
			}
			rel, err := filepath.Rel(dir, v.Source)
			if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
				continue
			}
			if _, err := os.Lstat(v.Source); os.IsNotExist(err) && !slices.Contains(out, v.Source) {
				out = append(out, v.Source)
			}
		}
	}
	slices.Sort(out)
	return out
}

// composer starts the repository's Compose services: when the sandbox
// starts, and again when the host says the sandbox may reach more, if the
// last start failed.
type composer struct {
	ctx                 context.Context
	em                  *emitter
	dir, file, logDir   string
	mu                  sync.Mutex
	started, inProgress bool
	// halted: stopping the app stopped the services.
	halted bool
}

func (c *composer) start() {
	c.mu.Lock()
	if c.inProgress {
		c.mu.Unlock()
		return
	}
	c.inProgress = true
	c.mu.Unlock()
	ok := startCompose(c.ctx, c.em, c.dir, c.file, c.logDir)
	c.mu.Lock()
	c.inProgress, c.started = false, ok
	c.mu.Unlock()
}

// retry starts the services again unless they are up or starting.
func (c *composer) retry() {
	c.mu.Lock()
	skip := c.started || c.inProgress
	c.mu.Unlock()
	if !skip {
		c.start()
	}
}

// startCompose brings up the Compose services in dir that run from images,
// as a developer would with "docker compose up", and waits until they run
// and are healthy. It reports the outcome; servers started for the
// preview wait for it.
func startCompose(ctx context.Context, em *emitter, dir, file string, logDir string) bool {
	began := time.Now()
	if err := waitDocker(ctx, time.Minute); err != nil {
		em.emit(event.ComposeFailed, event.Compose{File: file, Output: err.Error()})
		return false
	}
	if err := os.MkdirAll(logDir, 0o700); err != nil {
		em.emit(event.ComposeFailed, event.Compose{File: file, Output: err.Error()})
		return false
	}
	logPath := filepath.Join(logDir, "compose.log")
	logf, err := os.OpenFile(logPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		em.emit(event.ComposeFailed, event.Compose{File: file, Output: err.Error()})
		return false
	}
	defer logf.Close()
	envFrom, err := seedEnv(dir)
	if err != nil {
		fmt.Fprintln(logf, "factory: .env:", err)
	} else if envFrom != "" {
		fmt.Fprintf(logf, "factory: copied %s to .env\n", envFrom)
	}
	ctx, cancel := context.WithTimeout(ctx, composeTimeout)
	defer cancel()
	fail := func() {
		if errors.Is(ctx.Err(), context.Canceled) {
			return // the sandbox is going to sleep
		}
		em.emit(event.ComposeFailed, event.Compose{File: file, EnvFrom: envFrom, Output: tail(logPath, outputTail)})
	}

	config := exec.CommandContext(ctx, "docker", "compose", "-f", file, "config", "--format", "json")
	config.Dir, config.Stderr = dir, logf
	out, err := config.Output()
	var project composeProject
	if err == nil {
		err = json.Unmarshal(out, &project)
	}
	if err != nil {
		fmt.Fprintln(logf, "factory: read the Compose file:", err)
		fail()
		return false
	}
	start, left := composeServices(project)
	for _, src := range bindSources(project, start, dir) {
		if err := os.MkdirAll(src, 0o755); err != nil {
			fmt.Fprintln(logf, "factory:", err)
		}
	}
	if len(start) > 0 {
		fmt.Fprintf(logf, "factory: starting %s\n", strings.Join(start, ", "))
		if len(left) > 0 {
			fmt.Fprintf(logf, "factory: not starting %s, built from the repository\n", strings.Join(left, ", "))
		}
		cmd := exec.CommandContext(ctx, "docker", append([]string{"compose", "-f", file, "up", "--detach", "--wait"}, start...)...)
		cmd.Dir = dir
		cmd.Stdout, cmd.Stderr = logf, logf
		if err := cmd.Run(); err != nil {
			fail()
			return false
		}
	}
	em.emit(event.ComposeStarted, event.Compose{
		File: file, EnvFrom: envFrom, Services: start, Left: left,
		Seconds: int(time.Since(began).Seconds()),
	})
	return true
}

// setupDocker runs in a sandbox with Docker inside, still as root, before
// anything else: it starts the engine and gives up root. Without the engine
// the sandbox still works, only without Docker.
func setupDocker(errw io.Writer) error {
	if err := startDockerd(); err != nil {
		fmt.Fprintln(errw, "runner: Docker:", err)
	}
	if err := dropToUser(sandboxUser); err != nil {
		return fmt.Errorf("switch to the user %s: %w", sandboxUser, err)
	}
	if home, err := os.UserHomeDir(); err == nil {
		if err := writeDockerProxies(home, os.Getenv); err != nil {
			fmt.Fprintln(errw, "runner: Docker proxy settings:", err)
		}
	}
	return nil
}

// realRunc is the runc that the image's Docker packages bring.
const realRunc = "/usr/bin/runc"

// Runc stands in for runc in the sandbox's Docker: the image links runc on
// the PATH to Factory's binary. gVisor has no session keyrings and does not
// allow pivot_root, so containers are created without both. Docker's own
// runtime settings could say so too, but its builder calls runc directly.
func Runc(args []string) error {
	return syscall.Exec(realRunc, append([]string{"runc"}, runcArgs(args)...), os.Environ())
}

// runcArgs adds the flags gVisor needs to runc's "create" and "run", which
// come after runc's global flags.
func runcArgs(args []string) []string {
	out := make([]string, 0, len(args)+2)
	added := false
	for _, a := range args {
		out = append(out, a)
		if !added && (a == "create" || a == "run") {
			out = append(out, "--no-new-keyring", "--no-pivot")
			added = true
		}
	}
	return out
}
