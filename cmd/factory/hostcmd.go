package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"factory/internal/egress"
	"factory/internal/host"
	"factory/internal/hostapi"
	"factory/internal/images"
	"factory/internal/link"
	"factory/internal/update"
)

// buildVersion is set at build time with -ldflags "-X main.buildVersion=...".
var buildVersion string

func version() string {
	if buildVersion != "" {
		return buildVersion
	}
	if bi, ok := debug.ReadBuildInfo(); ok {
		rev, dirty := "", false
		for _, s := range bi.Settings {
			switch s.Key {
			case "vcs.revision":
				rev = s.Value
			case "vcs.modified":
				dirty = s.Value == "true"
			}
		}
		if len(rev) > 12 {
			rev = rev[:12]
		}
		if rev != "" {
			if dirty {
				rev += "+"
			}
			return rev
		}
	}
	return "dev"
}

// memoryReserve is what the machine keeps for itself, not for sandboxes.
var memoryReserve string

// hostFlags are the sandbox defaults of a host.
func hostFlags(fs *flag.FlagSet, d *host.TurnOptions) {
	fs.StringVar(&memoryReserve, "memory-reserve", env("FACTORY_MEMORY_RESERVE", ""), "memory the machine keeps for the system and Factory, not for sandboxes, e.g. 1g (default: an eighth, at least 768m)")
	fs.StringVar(&d.Image, "image", env("FACTORY_IMAGE", defaultImage), "sandbox image")
	fs.StringVar(&d.Runtime, "runtime", "", "container runtime (default: runsc if installed, else runc)")
	fs.StringVar(&d.Credentials, "credentials", env("FACTORY_CREDENTIALS", ""), "env file with agent credentials; ignored once the host is joined, the server lends credentials then")
	fs.StringVar(&d.Memory, "memory", "2g", "memory limit per sandbox")
	fs.StringVar(&d.CPUs, "cpus", "2", "cpu limit per sandbox")
}

type localHost struct {
	*hostapi.Host
	dialer  *link.Dialer
	gateway *egress.Gateway
}

// hostIdentity is the id this machine's sandboxes are labelled with: the
// one from joining a server, or "local" on the server's own machine, which
// also claims objects from before hosts had ids.
func hostIdentity(store host.Store) (id string, claimUnlabeled bool) {
	if ident, err := link.LoadIdentity(filepath.Join(store.Dir, "link")); err == nil {
		return ident.HostID, false
	}
	return "local", true
}

// newHost builds a host on this machine's store.
func newHost(ctx context.Context, store host.Store, d host.TurnOptions, name string) *localHost {
	hostID, claim := hostIdentity(store)
	if d.Runtime == "" {
		d.Runtime = host.DefaultRuntime(ctx)
	}
	h := &localHost{}
	reserve, err := hostapi.ParseBytes(memoryReserve)
	if memoryReserve != "" && err != nil {
		log.Printf("--memory-reserve %q: %v; using the default", memoryReserve, err)
	}
	h.Host = &hostapi.Host{Defaults: d, Name: name, Version: version(), Ctx: ctx, MemoryReserve: reserve,
		GC: host.GCOptions{Grace: 2 * time.Minute, DockerRoot: "/var/lib/docker", HostID: hostID, ClaimUnlabeled: claim,
			RepoImages: hostID != "local"}}
	store.Changed = h.Host.Changed
	h.Store = store
	h.Manager = &host.Manager{Store: store, Settings: store.LoadSettings, HostID: hostID}
	h.Status = func() map[string]any {
		if h.dialer == nil {
			return nil
		}
		return map[string]any{"link": h.dialer.State()}
	}
	h.Host.Egress = func() *hostapi.EgressInfo {
		e := h.Manager.Egress
		switch {
		case e == nil:
			return nil
		case e.Gateway == "" || h.gateway == nil:
			return &hostapi.EgressInfo{Problem: e.Problem}
		}
		st := h.gateway.Stats()
		return &hostapi.EgressInfo{Network: e.Network, Gateway: e.Proxy(), Firewall: e.Firewall,
			Requests: st.Requests, Denied: st.Denied, Failed: st.Failed, Active: st.Active}
	}
	return h
}

// dial keeps the host's connections to the server, and gives its sandboxes
// their way out through the server. With u, the host also follows the
// server's binary.
func (h *localHost) dial(ctx context.Context, id *link.Identity, u *update.Updater) {
	h.dialer = &link.Dialer{ID: id, Version: version(), Handler: h.Handler(), Logf: log.Printf}
	if err := h.startEgress(ctx); err != nil {
		log.Printf("egress: %v; sandboxes cannot start until this is fixed", err)
	}
	// The sandbox image comes from the server, over the same connection.
	y := &images.Syncer{Name: h.Defaults.Image, Fetch: h.dialer.Egress()}
	h.Host.Image, h.Host.ImageKick, h.Manager.ImageProblem = y.State, y.Kick, y.Problem
	h.Host.LoadRepoImage = y.LoadRepo
	go y.Run(ctx, 10*time.Minute)
	// So is the server's binary, for hosts on machines of their own.
	if u != nil {
		u.Fetch, u.Busy = h.dialer.Egress(), h.Manager.Busy
		h.Host.Update = u.State
		go u.Run(ctx, 5*time.Minute)
	}
	h.dialer.Run(ctx)
}

// startEgress sets up the sandboxes' network and the gateway on it.
// Without it, sandboxes would not start: they get no credential any other
// way.
func (h *localHost) startEgress(ctx context.Context) error {
	if h.Defaults.Credentials != "" {
		log.Printf("egress: ignoring the credentials file %s; the server lends credentials now", h.Defaults.Credentials)
		h.Defaults.Credentials = ""
	}
	// Until it is set up, sandboxes refuse to start.
	h.Manager.Egress = &host.Egress{Problem: "setting up"}
	e, err := host.SetupEgress(ctx, h.Manager.HostID)
	if err != nil {
		h.Manager.Egress = &host.Egress{Problem: err.Error()}
		return err
	}
	if e.Firewall != "active" {
		log.Printf("egress: firewall %s", e.Firewall)
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(e.Gateway, strconv.Itoa(host.EgressPort)))
	if err != nil {
		h.Manager.Egress = &host.Egress{Problem: "gateway: " + err.Error()}
		return fmt.Errorf("gateway: %w", err)
	}
	context.AfterFunc(ctx, func() { ln.Close() })
	h.gateway = &egress.Gateway{Link: h.dialer.Egress(), RunFor: h.Manager.RunForIP}
	go func() { _ = h.gateway.Serve(ln) }()
	h.Manager.Egress = e
	log.Printf("egress: sandboxes on %s reach out through %s", e.Network, e.Proxy())
	return nil
}

// errUpdated ends a server or host whose binary was replaced with a new
// version. It is an error so that systemd starts the process again, also
// with Restart=on-failure.
var errUpdated = errors.New("restarting with the new version")

func cmdHost(ctx context.Context, store host.Store, args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "join":
			_, err := hostJoin(ctx, store, args[1:], false)
			return err
		case "install":
			_, err := hostJoin(ctx, store, args[1:], true)
			return err
		}
	}
	fs := flag.NewFlagSet("host", flag.ExitOnError)
	d := host.TurnOptions{}
	hostFlags(fs, &d)
	_ = fs.Parse(args)
	id, err := link.LoadIdentity(filepath.Join(store.Dir, "link"))
	if err != nil {
		return fmt.Errorf("this machine has not joined a server yet (factory host join): %w", err)
	}
	// The host follows the server's version. Only under systemd does it
	// come back after ending for an update; by hand, it only says so.
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	u := &update.Updater{Version: version()}
	if os.Getenv("INVOCATION_ID") != "" {
		u.Restart = func() { cancel(errUpdated) }
	}
	h := newHost(ctx, store, d, id.Name)
	defer h.Manager.Shutdown("factory host stopped")
	log.Printf("factory host %s %s (%s) connecting to %s", id.Name, version(), id.HostID, id.Server)
	h.dial(ctx, id, u)
	if errors.Is(context.Cause(ctx), errUpdated) {
		// Not zero, so that systemd starts it again also with
		// Restart=on-failure.
		return errUpdated
	}
	return nil
}

// hostJoin joins a server. With install it also sets the host up as a
// systemd service and starts it.
func hostJoin(ctx context.Context, store host.Store, args []string, install bool) (*link.Identity, error) {
	fs := flag.NewFlagSet("host join", flag.ExitOnError)
	server := fs.String("server", "", "address of the server's link port, host:port")
	fp := fs.String("fingerprint", "", "fingerprint of the server's authority, from the join command")
	token := fs.String("token", "", "one-time join token")
	name, _ := os.Hostname()
	fs.StringVar(&name, "name", name, "name of this host")
	_ = fs.Parse(args)
	if *server == "" || *fp == "" || *token == "" {
		return nil, errors.New("host join: --server, --fingerprint and --token are required; the web interface shows the full command")
	}
	if install {
		if _, err := exec.LookPath("docker"); err != nil {
			return nil, errors.New("Docker is not installed on this machine; install it first (https://docs.docker.com/engine/install/)")
		}
	}
	dir := filepath.Join(store.Dir, "link")
	if _, err := link.LoadIdentity(dir); err == nil {
		return nil, fmt.Errorf("this machine has joined a server already; remove %s to join again", dir)
	}
	id, err := link.Join(ctx, *server, *fp, *token, name, dir)
	if err != nil {
		return nil, err
	}
	fmt.Printf("joined %s as %s (%s)\n", *server, id.Name, id.HostID)
	if !install {
		fmt.Println("start the host with: factory host")
		return id, nil
	}
	self, _ := os.Executable()
	unit := fmt.Sprintf(`[Unit]
Description=Factory host
After=docker.service network-online.target
Requires=docker.service

[Service]
Environment=FACTORY_STATE=%s
ExecStart=%s host
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
`, store.Dir, self)
	if err := os.WriteFile("/etc/systemd/system/factory-host.service", []byte(unit), 0o644); err != nil {
		return nil, err
	}
	for _, c := range [][]string{{"daemon-reload"}, {"enable", "--now", "factory-host"}} {
		if out, err := exec.Command("systemctl", c...).CombinedOutput(); err != nil {
			return nil, fmt.Errorf("systemctl %s: %v: %s", strings.Join(c, " "), err, out)
		}
	}
	fmt.Println("the host runs as the systemd service factory-host")
	return id, nil
}
