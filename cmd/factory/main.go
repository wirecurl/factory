// Command factory is one binary with several roles. This first slice has:
//
//	factory run     start or continue a run on this machine and stream its events
//	factory ps      list runs and their state
//	factory gc      clean up sandboxes, volumes and expired runs
//	factory serve   run as a service: HTTP API, event streams, web page, periodic cleanup,
//	                the link hosts connect to, and a host of its own
//	factory host    join a server as a host, and run as one
//	factory runner  the in-sandbox side; started by the host, not by people
//	factory inspect the in-sandbox side of the file tree, file and diff views
//	factory auth    make a setup link, to sign in for the first time or again
//	factory install set this machine up as a server, or update it
//	factory version print the version
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"text/tabwriter"
	"time"

	"factory/internal/auth"
	"factory/internal/certs"
	"factory/internal/egress"
	"factory/internal/event"
	"factory/internal/fleet"
	"factory/internal/hooks"
	"factory/internal/host"
	"factory/internal/images"
	"factory/internal/inspect"
	"factory/internal/library"
	"factory/internal/link"
	"factory/internal/meter"
	"factory/internal/profile"
	"factory/internal/project"
	"factory/internal/repo"
	"factory/internal/runner"
	"factory/internal/server"
	"factory/internal/update"
	"factory/internal/vault"
	"factory/sandbox"
)

// defaultImage is the sandbox image built from the shipped Dockerfile.
const defaultImage = "factory-sandbox"

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	// In a sandbox with Docker inside, runc is a link to this binary.
	if filepath.Base(os.Args[0]) == "runc" {
		err := runner.Runc(os.Args[1:])
		fmt.Fprintln(os.Stderr, "factory runc:", err)
		os.Exit(1)
	}
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: factory <install|serve|host|run|ps|gc|auth|version|runner|inspect|git|app|terminal> [flags]")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	store := host.Store{Dir: env("FACTORY_STATE", "/var/lib/factory")}

	var err error
	switch os.Args[1] {
	case "runner":
		err = runner.Run(ctx, os.Stdin, os.Stdout, os.Stderr)
	case "inspect":
		err = inspect.Main(os.Args[2:], os.Stdout)
	case "git":
		err = repo.Main(ctx, os.Args[2:], os.Stdout)
	case "app":
		err = runner.AppMain(ctx, os.Args[2:], os.Stdout)
	case "terminal":
		err = runner.TerminalMain(ctx, os.Stdin, os.Stdout)
	case "run":
		err = cmdRun(ctx, store, os.Args[2:])
	case "serve":
		err = cmdServe(ctx, store, os.Args[2:])
	case "host":
		err = cmdHost(ctx, store, os.Args[2:])
	case "ps":
		err = cmdPs(store)
	case "gc":
		err = cmdGC(ctx, store, os.Args[2:])
	case "auth":
		err = cmdAuth(store, os.Args[2:])
	case "install":
		err = cmdInstall(ctx, store, os.Args[2:])
	case "version", "--version", "-v":
		fmt.Println(version())
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "factory:", err)
		os.Exit(inspect.ExitCode(err))
	}
}

func cmdRun(ctx context.Context, store host.Store, args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	o := host.TurnOptions{}
	who := "unknown"
	if u, err := user.Current(); err == nil {
		who = u.Username
	}
	fs.StringVar(&o.RunID, "run", "", "continue this run instead of starting a new one")
	fs.StringVar(&o.Prompt, "prompt", "", "what the agent should do")
	fs.StringVar(&o.Owner, "owner", who, "person who triggers the run")
	fs.StringVar(&o.Image, "image", env("FACTORY_IMAGE", defaultImage), "sandbox image")
	fs.StringVar(&o.Runtime, "runtime", "", "container runtime (default: runsc if installed, else runc)")
	fs.StringVar(&o.Credentials, "credentials", env("FACTORY_CREDENTIALS", ""), "env file with the owner's agent credentials")
	keep := fs.String("keep", "", "keep work state this long after the last turn, e.g. 7d (default: host setting)")
	fs.DurationVar(&o.MaxRuntime, "max-runtime", 0, "hard limit for this turn (default: host setting)")
	fs.StringVar(&o.Memory, "memory", "2g", "memory limit")
	fs.StringVar(&o.CPUs, "cpus", "2", "cpu limit")
	fs.Func("set", "agent option as id=value, e.g. model=opus or mode=bypassPermissions; repeatable", func(v string) error {
		k, val, ok := strings.Cut(v, "=")
		if !ok || k == "" {
			return fmt.Errorf("want id=value")
		}
		if o.Config == nil {
			o.Config = map[string]string{}
		}
		o.Config[k] = val
		return nil
	})
	fs.Func("attach", "picture to send with the prompt (PNG, JPEG, GIF, WebP); repeatable", func(p string) error {
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		o.Images = append(o.Images, host.Upload{MimeType: http.DetectContentType(b), Name: filepath.Base(p), Data: b})
		return nil
	})
	_ = fs.Parse(args)
	if o.Prompt == "" && len(o.Images) == 0 {
		return fmt.Errorf("run: --prompt is required")
	}
	if *keep != "" {
		d, err := host.ParseDuration(*keep)
		if err != nil {
			return err
		}
		o.Keep = &d
	}
	if o.RunID == "" && o.Runtime == "" {
		o.Runtime = host.DefaultRuntime(ctx)
	}
	// On the command line a sandbox lives for exactly one turn: no service
	// stays behind that could put it to sleep later.
	o.Out = os.Stdout
	hostID, _ := hostIdentity(store)
	mgr := &host.Manager{Store: store, Settings: store.LoadSettings, HostID: hostID}
	run, done, err := mgr.Prompt(ctx, o)
	if err != nil {
		return err
	}
	select {
	case err = <-done:
		mgr.Stop(run.ID, "turn finished")
	case <-ctx.Done():
		mgr.Stop(run.ID, "turn cancelled by the caller")
		err = ctx.Err()
	}
	return err
}

func cmdPs(store host.Store) error {
	runs, err := store.List()
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "RUN\tSTATE\tSANDBOX\tAFTER TURN\tOWNER\tTURNS\tRUNTIME\tEXPIRES\tTITLE")
	for _, r := range runs {
		exp := "-"
		if r.ExpiresAt != nil {
			exp = time.Until(*r.ExpiresAt).Round(time.Minute).String()
		}
		sandbox := "-"
		if r.Container != "" {
			sandbox = "live"
		}
		after := "default"
		if r.IdleTimeout != nil {
			after = r.IdleTimeout.String()
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%d\t%s\t%s\t%s\n", r.ID, r.State, sandbox, after, r.Owner, r.Turns, r.Runtime, exp, r.Title)
	}
	return w.Flush()
}

func cmdGC(ctx context.Context, store host.Store, args []string) error {
	fs := flag.NewFlagSet("gc", flag.ExitOnError)
	o := host.GCOptions{}
	o.HostID, o.ClaimUnlabeled = hostIdentity(store)
	var minFreeGB float64
	fs.BoolVar(&o.DryRun, "dry-run", false, "report what would be cleaned up without doing it")
	fs.DurationVar(&o.Grace, "grace", 2*time.Minute, "leave objects younger than this alone")
	fs.Float64Var(&minFreeGB, "min-free-gb", 0, "expire idle runs, oldest first, until this much disk is free")
	fs.StringVar(&o.DockerRoot, "docker-root", "/var/lib/docker", "where Docker keeps its data")
	_ = fs.Parse(args)
	o.MinFree = uint64(minFreeGB * (1 << 30))
	actions, err := host.GC(ctx, store, o)
	enc := json.NewEncoder(os.Stdout)
	for _, a := range actions {
		_ = enc.Encode(a)
	}
	if len(actions) == 0 {
		fmt.Fprintln(os.Stderr, "nothing to clean up")
	}
	return err
}

// previewHost is the host part of the published addresses: the domain, and
// the listener's port unless it is the scheme's default. Without a domain it
// uses sslip.io, which resolves a-b-c-d.sslip.io and its subdomains to the
// address a.b.c.d, so no DNS setup is needed.
func previewHost(addr, domain, scheme string) (string, error) {
	if domain == "" {
		ip := publicIPv4()
		if ip == nil {
			return "", fmt.Errorf("serve: no public IPv4 address found; set --preview-domain")
		}
		domain = strings.ReplaceAll(ip.String(), ".", "-") + ".sslip.io"
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", fmt.Errorf("serve: --preview-addr: %w", err)
	}
	// Behind a TLS proxy (https) the proxy's own port is the public one.
	if scheme == "http" && port != "80" {
		domain += ":" + port
	}
	return domain, nil
}

func publicIPv4() net.IP {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok {
			if ip := n.IP.To4(); ip != nil && ip.IsGlobalUnicast() && !ip.IsPrivate() {
				return ip
			}
		}
	}
	return nil
}

func cmdServe(ctx context.Context, store host.Store, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	d := host.TurnOptions{}
	addr := fs.String("addr", "127.0.0.1:8080", "listen address of the API and web interface; for access from outside, set a domain in Settings, Domains and HTTPS")
	linkListen := fs.String("link-addr", ":7443", "where hosts connect; this port must be reachable from the hosts")
	linkPublic := fs.String("link-public", "", "address hosts use to reach the link port, written into join commands (default: <public IPv4>:<port>)")
	localHost := fs.Bool("local-host", true, "run a host in this process, so this machine runs sandboxes too")
	gcEvery := fs.Duration("gc-interval", time.Minute, "how often to clean up")
	hostFlags(fs, &d)
	previewAddr := fs.String("preview-addr", "", "publish the sandboxes' ports on this address, e.g. :80; it may be public (default: off)")
	previewDomain := fs.String("preview-domain", "", "domain whose subdomains point at this machine (default: <public IPv4>.sslip.io)")
	previewScheme := fs.String("preview-scheme", "http", "scheme of the published addresses; https when a TLS proxy is in front")
	domain := fs.String("domain", "", "domain of the interface; Factory serves HTTPS for it on ports 443 and 80 until changed in Settings, Domains and HTTPS")
	email := fs.String("email", "", "address for Let's Encrypt, with --domain")
	vaultKey := fs.String("vault-key", env("FACTORY_VAULT_KEY", filepath.Join(store.Dir, "vault.key")), "file with the key the stored credentials are encrypted with; keep it apart from backups of the data")
	releases := fs.String("releases", env("FACTORY_RELEASES", "wirecurl/factory"), "GitHub repository whose releases the server offers to update to; \"\" to never look")
	_ = fs.Parse(args)

	// An update from the interface ends the server so that systemd starts
	// the new binary.
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	// The server's own copy of runs and events lives apart from the local
	// host's work records.
	central := host.Store{Dir: filepath.Join(store.Dir, "central")}
	if _, err := os.Stat(filepath.Join(central.Dir, "settings.json")); err != nil {
		_ = central.SaveSettings(store.LoadSettings()) // first start: keep this machine's settings
	}
	fl, err := fleet.Open(ctx, central, filepath.Join(central.Dir, "fleet"))
	if err != nil {
		return err
	}
	vlt, err := vault.Open(filepath.Join(central.Dir, "vault"), *vaultKey)
	if err != nil {
		return err
	}
	defer vlt.Flush()
	people, err := auth.Open(filepath.Join(central.Dir, "auth"))
	if err != nil {
		return err
	}
	ledger, err := meter.Open(central.Dir)
	if err != nil {
		return err
	}
	defer ledger.Flush()
	profiles, err := profile.Open(filepath.Join(central.Dir, "profiles.json"))
	if err != nil {
		return err
	}
	lib, err := library.Open(filepath.Join(central.Dir, "library.json"))
	if err != nil {
		return err
	}
	// Shipped profiles come with the server and stay current.
	if err := profiles.Seed(lib); err != nil {
		return err
	}
	projects, err := project.Open(filepath.Join(central.Dir, "projects.json"))
	if err != nil {
		return err
	}
	if err := migrateProjects(projects, central, people); err != nil {
		return fmt.Errorf("sorting runs into projects: %w", err)
	}
	fl.Instructions = func(runID string) string {
		p, _ := projects.Get(projects.Run(runID).Project)
		return p.Instructions
	}
	fl.Project = func(runID string) string { return projects.Run(runID).Project }
	// A run's agent gets its role's standing instructions, its profile's
	// own, and the profile's skills, helpers and permission rules.
	fl.Kit = func(id string) map[string]string {
		p, err := profiles.Pick(id, profile.Worker)
		if err != nil {
			if p, err = profiles.Pick("", profile.Worker); err != nil {
				return nil
			}
		}
		in := library.KitInput{Role: p.Role, RoleText: lib.Role(p.Role).Text, Instructions: p.Instructions,
			Allow: p.Allow, Deny: p.Deny, OnlyTheseRules: p.OnlyTheseRules}
		for _, k := range lib.Skills() {
			if slices.Contains(p.Skills, k.ID) {
				in.Skills = append(in.Skills, k)
			}
		}
		for _, h := range lib.Helpers() {
			if slices.Contains(p.Helpers, h.ID) {
				in.Helpers = append(in.Helpers, h)
			}
		}
		return library.Kit(in)
	}
	// An advisor gets its role's standing text and its profile's own as
	// its system prompt, and reviews with the run's credential.
	fl.Advisor = func(id string) *event.Advisor {
		p, err := profiles.Pick(id, profile.Advisor)
		if err != nil || p.Role != profile.Advisor {
			return nil
		}
		text := lib.Role(profile.Advisor).Text
		if p.Instructions != "" {
			text += "\n\n" + p.Instructions
		}
		return &event.Advisor{Profile: p.ID, Name: p.Name, Config: p.Config, Instructions: text, Cadence: p.Cadence, Strictness: p.Strictness}
	}
	// The agent gets a placeholder in the variable its credential's kind
	// uses; the exit puts in the real secret.
	fl.Credentials = func(owner, id string) (string, map[string]string, error) {
		c, _, err := vlt.Lend("anthropic", id, func(c vault.Credential) error { return server.MayLend(people, c, owner) })
		if err != nil {
			return "", nil, err
		}
		info, _ := vault.Info(c.Kind)
		return c.ID, map[string]string{info.Env: vault.Placeholder}, nil
	}
	// A run's MCP servers go to its host by name and address; their headers
	// stay here, for the exit.
	fl.MCP = func(id string) []host.MCPServer {
		var out []host.MCPServer
		for _, m := range vlt.RunMCP(id) {
			out = append(out, host.MCPServer{Name: m.Name, URL: m.URL})
		}
		return out
	}
	ln, err := net.Listen("tcp", *linkListen)
	if err != nil {
		return fmt.Errorf("link: %w", err)
	}
	go func() {
		<-ctx.Done()
		ln.Close()
	}()
	_, linkPort, _ := net.SplitHostPort(ln.Addr().String())
	public := *linkPublic
	if public == "" {
		ip := publicIPv4()
		if ip == nil {
			ip = net.IPv4(127, 0, 0, 1)
		}
		public = net.JoinHostPort(ip.String(), linkPort)
	}

	info := server.ServerInfo{Version: version(), APIAddr: *addr, LinkListen: ln.Addr().String(),
		CAFingerprint: link.Fingerprint(fl.Hub.CA.Cert), DataDir: central.Dir, BinarySum: fleet.BinarySum()}
	initial := server.Config{LinkPublic: public, PreviewScheme: *previewScheme}
	if *domain != "" {
		initial.Web = server.WebConfig{HTTPS: true, Domain: strings.ToLower(*domain), Email: *email}
	}
	if *previewAddr != "" {
		if initial.PreviewDomain, err = previewHost(*previewAddr, *previewDomain, *previewScheme); err != nil {
			return err
		}
	}
	cfg := server.LoadConfig(filepath.Join(central.Dir, "server.json"), initial)
	// A destination the allowlist refused becomes a question in the run,
	// asked of its host once, not on every retry of the sandbox.
	refused := &refusals{note: func(id, target string, port int) {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if err := fl.NoteRefused(ctx, id, target, port); err != nil {
			log.Printf("run %s: noting a refused destination: %v", id, err)
		}
	}}
	// The server, made further below, records what becomes of runs' own
	// GitHub tokens and rebuilds repositories' images.
	var srvRef atomic.Pointer[server.Server]
	exit := &egress.Exit{
		Vault:  vlt,
		Meter:  ledger,
		Policy: func() egress.Policy { return cfg.Get().Egress },
		Run: func(id string) (string, string, bool) {
			run, err := central.Load(id)
			if err != nil {
				return "", "", false
			}
			return run.Host, run.Credential, true
		},
		May: func(id string, c vault.Credential) error {
			run, err := central.Load(id)
			if err != nil {
				return err
			}
			return server.MayLend(people, c, run.Owner)
		},
		Repo: func(id string) (string, string) {
			run, err := central.Load(id)
			if err != nil || run.Repo == nil {
				return "", ""
			}
			return run.Repo.Name, run.Repo.Branch
		},
		Git: func() (string, bool) {
			g := cfg.Get().Git
			return g.Credential, g.AnyBranch
		},
		Reach: func(id string) egress.RunReach {
			run, err := central.Load(id)
			if err != nil || run.Reach == nil {
				return egress.RunReach{}
			}
			return egress.RunReach{Allow: run.Reach.Allow, Asked: run.Reach.Asked, Refused: run.Reach.Refused}
		},
		OnRefused: refused.refused,
		OnGitHubToken: func(id, typ string, d event.GitHubToken) {
			if s := srvRef.Load(); s != nil {
				s.NoteGitHubToken(id, typ, d)
			}
		},
		// A push from the sandbox goes into the run's log, and so to webhooks.
		OnPush: func(id string, branches []string) {
			go func() {
				ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
				defer cancel()
				if err := fl.NotePush(ctx, id, branches); err != nil {
					log.Printf("run %s: noting a push: %v", id, err)
				}
			}()
		},
	}
	// Hosts fetch the sandbox image on their egress connection; requests
	// from sandboxes carry their run and go to the exit.
	// Repositories' images are built on the sandbox image, so they are built
	// again after it; the server that knows them comes below.
	imgs := &images.Server{Name: d.Image, Dockerfile: sandbox.Dockerfile, AfterBuild: func() {
		if s := srvRef.Load(); s != nil {
			s.RebuildRepos()
		}
	}}
	// A new server builds its sandbox image by itself, so the first run
	// does not wait for someone to find the button; an upgraded one builds
	// it again when the shipped Dockerfile changed. Until the build is
	// done, the old image serves. An image of another name is someone's
	// own and only built when missing.
	if why := imgs.Stale(ctx, d.Image == defaultImage); why != "" {
		log.Printf("building the sandbox image %s: %s", d.Image, why)
		if err := imgs.StartBuild(); err != nil {
			log.Printf("sandbox image: %v", err)
		}
	}
	// So do they fetch the server's binary, to follow its version.
	bin := &update.Server{Version: version()}
	fl.Hub.Egress = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get(egress.HeaderRun) != "":
		case strings.HasPrefix(r.URL.Path, images.Path):
			imgs.ServeHTTP(w, r)
			return
		case strings.HasPrefix(r.URL.Path, update.Path):
			bin.ServeHTTP(w, r)
			return
		}
		exit.ServeHTTP(w, r)
	})
	go func() { _ = fl.Hub.Serve(ln) }()

	// Factory's own HTTPS: certificates for the interface's domain and the
	// previews, and the public ports, all from the settings.
	cm := &certs.Manager{Dir: filepath.Join(central.Dir, "certs"), Logf: log.Printf}
	defer cm.Close()
	preview := &server.Preview{DomainFunc: func() string { return cfg.Get().PreviewDomain }, Dial: fl.DialPort, Start: fl.StartPreview,
		WakeLink: func(key string, port int) string { return wakeLink(cfg.Get(), key, port) },
		Framer:   func() string { return framer(cfg.Get()) }}
	web := &server.Web{Ctx: ctx, Config: cfg, Vault: vlt, Certs: cm, PlainPreviews: *previewAddr != ""}
	var site http.Handler // the interface, made below
	front := &server.Front{Web: web, Preview: preview, Site: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { site.ServeHTTP(w, r) })}
	web.Ports = &server.Ports{Handler: front, TLS: cm.TLSConfig()}
	if _, p, err := net.SplitHostPort(*previewAddr); err == nil && p == "80" {
		web.Ports.HTTPAddr = "-" // the preview listener answers there
	}
	defer web.Ports.Close()
	web.Apply()
	fl.PreviewURL = func(key string, port int) string {
		scheme, domain := web.PreviewBase()
		if domain == "" {
			return ""
		}
		return fmt.Sprintf("%s://%d-%s.%s/", scheme, port, key, domain)
	}
	if *previewAddr != "" {
		info.PreviewAddr = *previewAddr
		ps := &http.Server{Addr: *previewAddr, ReadHeaderTimeout: 10 * time.Second, Handler: front}
		go func() {
			<-ctx.Done()
			_ = ps.Close()
		}()
		go func() {
			if err := ps.ListenAndServe(); err != http.ErrServerClosed {
				log.Printf("preview: %v", err)
			}
		}()
		log.Printf("publishing sandbox ports at %s://<port>-<key>.%s", cfg.Get().PreviewScheme, cfg.Get().PreviewDomain)
	}

	// busy counts the sandboxes of this machine that are in a turn; a
	// restart would stop them.
	var busy func() int
	if *localHost {
		name, _ := os.Hostname()
		id, err := fl.AddLocal(name, net.JoinHostPort("127.0.0.1", linkPort), filepath.Join(store.Dir, "link-local"))
		if err != nil {
			return err
		}
		h := newHost(ctx, store, d, name)
		defer h.Manager.Shutdown("factory service stopped")
		go h.dial(ctx, id, nil)
		busy = h.Manager.Busy
	}

	if people.Empty() && !people.HasSetup() {
		token, err := people.NewSetupToken()
		if err != nil {
			return err
		}
		for _, l := range setupLinks(*addr, cfg.Get(), token) {
			log.Printf("nobody can sign in yet: open %s to set up the first account (valid for a day; \"factory auth link\" makes a new one)", l)
		}
	}
	hks, err := hooks.Open(filepath.Join(central.Dir, "webhooks.json"))
	if err != nil {
		return err
	}
	hks.Run = func(id string) map[string]any {
		r, err := central.Load(id)
		if err != nil {
			return map[string]any{"id": id}
		}
		out := map[string]any{"id": r.ID, "title": r.Title, "state": r.State, "owner": r.Owner, "turns": r.Turns}
		if r.Source != nil {
			out["source"] = r.Source
		}
		if r.Repo != nil {
			gr := map[string]any{"name": r.Repo.Name, "base": r.Repo.Base, "branch": r.Repo.Branch}
			if pr := r.Repo.PullRequest; pr != nil {
				gr["pullRequest"] = pr
			}
			out["repo"] = gr
		}
		if c := cfg.Get(); c.Web.HTTPS && c.Web.Domain != "" {
			out["url"] = "https://" + c.Web.Domain + "/runs/" + r.ID
		}
		return out
	}
	fl.OnEvent = func(e event.Event) {
		hks.Event(e)
		if s := srvRef.Load(); s != nil {
			s.OnRunEvent(e)
		}
	}
	// The server looks for new releases a few times a day, or for new
	// development builds every few minutes; admins update from the
	// interface, or let it update by itself. Only under systemd does it
	// come back after ending for the new binary.
	var rel *update.Releases
	if *releases != "" {
		rel = &update.Releases{Repo: *releases, Version: version(), Busy: busy,
			Prefs: func() update.Prefs {
				u := cfg.Get().Updates
				return update.Prefs{Channel: u.Channel, Auto: u.Auto}
			}}
		if os.Getenv("INVOCATION_ID") != "" {
			rel.Restart = func() { cancel(errUpdated) }
		}
		go rel.Run(ctx)
	}
	srv := &server.Server{Fleet: fl, Store: central, Ctx: ctx, Config: cfg, Info: info, Vault: vlt, Egress: exit, Profiles: profiles, Library: lib, Projects: projects,
		Meter: ledger, Web: web, Auth: &auth.Passkeys{Store: people}, Images: imgs, Hooks: hks, Updates: rel,
		Repos: &images.Repos{Base: d.Image}}
	srvRef.Store(srv)
	go srv.RunGCLoop(*gcEvery)
	site = srv.Handler()
	httpSrv := &http.Server{Addr: *addr, Handler: site}
	go func() {
		<-ctx.Done()
		_ = httpSrv.Close()
	}()
	log.Printf("factory serving on http://%s, hosts connect to %s (join address %s)", *addr, ln.Addr(), cfg.Get().LinkPublic)
	if err := httpSrv.ListenAndServe(); err != http.ErrServerClosed {
		return err
	}
	if errors.Is(context.Cause(ctx), errUpdated) {
		return errUpdated
	}
	return nil
}

// setupLinks are the addresses a setup token can be used at: through an
// SSH tunnel at localhost, and at the interface's domain.
// migrateProjects sorts the runs from before projects into projects, once.
func migrateProjects(projects *project.Store, central host.Store, people *auth.Store) error {
	runs, err := central.List()
	if err != nil {
		return err
	}
	var earlier []project.Earlier
	for _, r := range runs {
		e := project.Earlier{ID: r.ID, Created: r.Created}
		if r.Repo != nil {
			e.Repo = r.Repo.Name
		}
		if u, ok := people.ByName(r.Owner); ok {
			e.Owner = u.ID
		}
		earlier = append(earlier, e)
	}
	return projects.Migrate(earlier)
}

// wakeLink is where a person signed in to the interface wakes the run of a
// sleeping preview: only on the interface's own HTTPS domain, since the
// previews' domain is a different site.
func wakeLink(c server.Config, key string, port int) string {
	if !c.Web.HTTPS || c.Web.Domain == "" {
		return ""
	}
	return fmt.Sprintf("https://%s/wake/%s/%d", c.Web.Domain, url.PathEscape(key), port)
}

// framer is the origin of the interface, which shows previews in a frame.
func framer(c server.Config) string {
	if c.Web.Domain == "" {
		return ""
	}
	if c.Web.HTTPS {
		return "https://" + c.Web.Domain
	}
	return "http://" + c.Web.Domain
}

func setupLinks(addr string, c server.Config, token string) []string {
	_, port, _ := net.SplitHostPort(addr)
	links := []string{fmt.Sprintf("http://localhost:%s/setup#%s", port, token)}
	if c.Web.HTTPS && c.Web.Domain != "" {
		links = append(links, fmt.Sprintf("https://%s/setup#%s", c.Web.Domain, token))
	}
	return links
}

// cmdAuth makes a setup link: for the first account, or for an admin who
// lost their passkeys (with their name, it adds a passkey to them).
func cmdAuth(store host.Store, args []string) error {
	if len(args) == 0 || args[0] != "link" {
		return fmt.Errorf("usage: factory auth link [--addr 127.0.0.1:8080]")
	}
	fs := flag.NewFlagSet("auth link", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:8080", "the server's --addr, for the localhost link")
	_ = fs.Parse(args[1:])
	central := filepath.Join(store.Dir, "central")
	people, err := auth.Open(filepath.Join(central, "auth"))
	if err != nil {
		return err
	}
	token, err := people.NewSetupToken()
	if err != nil {
		return err
	}
	c := server.LoadConfig(filepath.Join(central, "server.json"), server.Config{}).Get()
	fmt.Println("Open one of these within a day, then enter a name. A new name becomes a new admin; the name of an existing person gives them another passkey.")
	for _, l := range setupLinks(*addr, c, token) {
		fmt.Println("  " + l)
	}
	return nil
}

// refusals passes destinations the egress refused on to the run's host,
// each run and destination once in a while: a sandbox retries, and many
// connections fail in a moment.
type refusals struct {
	note func(runID, target string, port int)
	mu   sync.Mutex
	seen map[string]time.Time
}

const refusalQuiet = 10 * time.Minute

func (r *refusals) refused(runID, target string, port int) {
	key := runID + " " + target
	now := time.Now()
	r.mu.Lock()
	if r.seen == nil {
		r.seen = map[string]time.Time{}
	}
	if t, ok := r.seen[key]; ok && now.Sub(t) < refusalQuiet {
		r.mu.Unlock()
		return
	}
	r.seen[key] = now
	for k, t := range r.seen {
		if now.Sub(t) >= refusalQuiet {
			delete(r.seen, k)
		}
	}
	r.mu.Unlock()
	go r.note(runID, target, port)
}
