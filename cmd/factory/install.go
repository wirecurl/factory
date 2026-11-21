package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"factory/internal/auth"
	"factory/internal/host"
	"factory/internal/server"
)

const (
	serverUnitPath = "/etc/systemd/system/factory.service"
	installedPath  = "/usr/local/bin/factory"
)

// cmdInstall sets this machine up as a Factory server: the binary in
// /usr/local/bin, a systemd service that starts it, and a link to set up
// the first account. Run again, it updates the binary and the service.
func cmdInstall(ctx context.Context, store host.Store, args []string) error {
	fs := flag.NewFlagSet("install", flag.ExitOnError)
	domain := fs.String("domain", "", "domain of the interface, e.g. factory.example.com; Factory gets its certificate and serves HTTPS on ports 443 and 80")
	email := fs.String("email", "", "optional address for Let's Encrypt")
	addr := fs.String("addr", "127.0.0.1:8080", "listen address of the interface without HTTPS, for an SSH tunnel")
	linkAddr := fs.String("link-addr", ":7443", "where hosts connect")
	previewAddr := fs.String("preview-addr", ":80", "where previews are published; \"\" for none")
	_ = fs.Parse(args)

	if os.Geteuid() != 0 {
		return errors.New("install: run as root; Factory manages Docker, networks and the firewall")
	}
	if _, err := exec.LookPath("systemctl"); err != nil {
		return errors.New("install: systemd is needed; see the installation guide for running the server by hand")
	}
	if out, err := exec.CommandContext(ctx, "docker", "info", "--format", "{{json .Runtimes}}").Output(); err != nil {
		return errors.New("install: Docker is not running; install Docker first (https://docs.docker.com/engine/install/)")
	} else if !strings.Contains(string(out), "runsc") {
		fmt.Println("note: gVisor (runsc) is not installed, so sandboxes use Docker's default runtime. For stronger isolation see https://gvisor.dev/docs/user_guide/install/")
	}
	if *domain != "" {
		if strings.Contains(*domain, "/") || strings.Contains(*domain, ":") {
			return fmt.Errorf("install: --domain is a name like factory.example.com, not %q", *domain)
		}
	}

	self, err := os.Executable()
	if err != nil {
		return err
	}
	if self, err = filepath.EvalSymlinks(self); err != nil {
		return err
	}
	if self != installedPath {
		if err := copyFile(self, installedPath); err != nil {
			return fmt.Errorf("install: %w", err)
		}
		fmt.Println("installed", installedPath)
	}

	flags := []string{"serve", "--addr", *addr, "--link-addr", *linkAddr}
	if *previewAddr != "" {
		flags = append(flags, "--preview-addr", *previewAddr)
	}
	if *domain != "" {
		flags = append(flags, "--domain", *domain)
		if *email != "" {
			flags = append(flags, "--email", *email)
		}
	}
	unit := fmt.Sprintf(`[Unit]
Description=Factory
After=docker.service network-online.target
Wants=network-online.target
Requires=docker.service

[Service]
ExecStart=%s %s
Restart=on-failure
RestartSec=3
Environment=FACTORY_STATE=%s

[Install]
WantedBy=multi-user.target
`, installedPath, strings.Join(flags, " "), store.Dir)
	old, _ := os.ReadFile(serverUnitPath)
	if string(old) != unit {
		if err := os.WriteFile(serverUnitPath, []byte(unit), 0o644); err != nil {
			return fmt.Errorf("install: %w", err)
		}
	}
	for _, c := range [][]string{{"daemon-reload"}, {"enable", "factory"}, {"restart", "factory"}} {
		if out, err := exec.CommandContext(ctx, "systemctl", c...).CombinedOutput(); err != nil {
			return fmt.Errorf("systemctl %s: %v: %s", strings.Join(c, " "), err, strings.TrimSpace(string(out)))
		}
	}
	fmt.Println("the server runs as the systemd service factory (journalctl -u factory -f)")

	// Wait until it answers, so the link below works at once.
	_, port, _ := net.SplitHostPort(*addr)
	up := false
	for i := 0; i < 60 && !up; i++ {
		res, err := http.Get("http://127.0.0.1:" + port + "/api/auth/state")
		if err == nil {
			_, _ = io.Copy(io.Discard, res.Body)
			res.Body.Close()
			up = res.StatusCode == http.StatusOK
		}
		if !up {
			time.Sleep(time.Second)
		}
	}
	if !up {
		return errors.New("the service does not answer yet; see journalctl -u factory")
	}

	central := filepath.Join(store.Dir, "central")
	people, err := auth.Open(filepath.Join(central, "auth"))
	if err != nil {
		return err
	}
	fmt.Println()
	if !people.Empty() {
		fmt.Println("Factory is updated. Sign in as before.")
		return nil
	}
	token, err := people.NewSetupToken()
	if err != nil {
		return err
	}
	c := server.LoadConfig(filepath.Join(central, "server.json"), server.Config{}).Get()
	fmt.Println("Set up the first account: open one of these within a day, enter your name, and make a passkey.")
	for _, l := range setupLinks(*addr, c, token) {
		fmt.Println("  " + l)
	}
	if c.Web.Domain == "" {
		fmt.Printf("\nThe localhost link works through an SSH tunnel: ssh -L %s:localhost:%s root@<this server>\n", port, port)
		fmt.Println("For a public address, set a domain in Settings, Domains and HTTPS, or install again with --domain.")
	} else {
		fmt.Printf("\nThe certificate for %s comes in a minute, once its DNS points here and ports 443 and 80 are open.\n", c.Web.Domain)
	}
	fmt.Println("The sandbox image is built in the background; Settings, Sandbox image shows how far it is.")
	return nil
}

// copyFile replaces dst with src, atomically.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".new"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}
