// Command factory is one binary with several roles. This first slice has:
//
//	factory run     start or continue a run on this machine and stream its events
//	factory ps      list runs and their state
//	factory gc      clean up sandboxes, volumes and expired runs
//	factory serve   run as a service: HTTP API, event streams, web page, periodic cleanup
//	factory runner  the in-sandbox side; started by the host, not by people
//	factory inspect the in-sandbox side of the file tree, file and diff views
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"os/user"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"factory/internal/host"
	"factory/internal/inspect"
	"factory/internal/runner"
	"factory/internal/server"
)

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: factory <run|serve|ps|gc|runner|inspect> [flags]")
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
	case "run":
		err = cmdRun(ctx, store, os.Args[2:])
	case "serve":
		err = cmdServe(ctx, store, os.Args[2:])
	case "ps":
		err = cmdPs(store)
	case "gc":
		err = cmdGC(ctx, store, os.Args[2:])
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "factory:", err)
		os.Exit(1)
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
	fs.StringVar(&o.Image, "image", env("FACTORY_IMAGE", "factory-sandbox"), "sandbox image")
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
	_ = fs.Parse(args)
	if o.Prompt == "" {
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
	mgr := &host.Manager{Store: store, Settings: store.LoadSettings}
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

func cmdServe(ctx context.Context, store host.Store, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	d := host.TurnOptions{}
	addr := fs.String("addr", "127.0.0.1:8080", "listen address; there is no authentication yet, keep it on localhost")
	gcEvery := fs.Duration("gc-interval", time.Minute, "how often to clean up")
	fs.StringVar(&d.Image, "image", env("FACTORY_IMAGE", "factory-sandbox"), "sandbox image")
	fs.StringVar(&d.Runtime, "runtime", "", "container runtime (default: runsc if installed, else runc)")
	fs.StringVar(&d.Credentials, "credentials", env("FACTORY_CREDENTIALS", ""), "env file with the agent credentials")
	fs.StringVar(&d.Memory, "memory", "2g", "memory limit per sandbox")
	fs.StringVar(&d.CPUs, "cpus", "2", "cpu limit per sandbox")
	_ = fs.Parse(args)
	if d.Runtime == "" {
		d.Runtime = host.DefaultRuntime(ctx)
	}
	if h, _, err := net.SplitHostPort(*addr); err == nil && h != "127.0.0.1" && h != "localhost" && h != "::1" {
		log.Printf("warning: listening on %s without authentication", *addr)
	}

	// Lifetimes are host settings, changed through the API or the web page.
	mgr := &host.Manager{Store: store, Settings: store.LoadSettings}
	defer mgr.Shutdown("factory service stopped")
	srv := &server.Server{Manager: mgr, Store: store, Defaults: d, Ctx: ctx,
		GC: host.GCOptions{Grace: 2 * time.Minute, DockerRoot: "/var/lib/docker"}}
	go srv.RunGCLoop(*gcEvery)
	httpSrv := &http.Server{Addr: *addr, Handler: srv.Handler()}
	go func() {
		<-ctx.Done()
		_ = httpSrv.Close()
	}()
	log.Printf("factory serving on http://%s (runtime %s, image %s)", *addr, d.Runtime, d.Image)
	if err := httpSrv.ListenAndServe(); err != http.ErrServerClosed {
		return err
	}
	return nil
}
