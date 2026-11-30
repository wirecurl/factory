package host

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// A sandbox with Docker inside runs on DockerRuntime, which gives it raw
// sockets. With those it could send frames in another sandbox's name: claim
// its address towards the host and take over the connections the gateway
// lends that run's credentials to. Before such a sandbox does anything, the
// host locks its port on the sandboxes' bridge to its own MAC and IPv4
// address and to IPv4 and ARP, in an nftables table of the bridge family.

// lockTable is the nftables table, family bridge, that holds the locks.
const lockTable = "factory"

// sandboxLink is the host's side of a sandbox's interface on a network.
type sandboxLink struct {
	Veth string // the bridge port on the host
	MAC  string
	IP   string
}

// findLink looks up a container's interface on the network. The container
// may only just have started, so it waits a little for Docker to attach it.
var findLink = func(ctx context.Context, container, network string) (sandboxLink, error) {
	format := fmt.Sprintf(`{{.NetworkSettings.SandboxKey}}|{{with index .NetworkSettings.Networks %q}}{{.IPAddress}}|{{.MacAddress}}{{end}}`, network)
	var last error
	for {
		link, err := inspectLink(ctx, container, format)
		if err == nil {
			return link, nil
		}
		last = err
		select {
		case <-ctx.Done():
			return sandboxLink{}, fmt.Errorf("%w (%v)", last, ctx.Err())
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func inspectLink(ctx context.Context, container, format string) (sandboxLink, error) {
	out, err := docker(ctx, "inspect", "-f", format, container)
	if err != nil {
		return sandboxLink{}, err
	}
	key, ip, mac, err := parseInspectLink(out)
	if err != nil {
		return sandboxLink{}, err
	}
	// The container's end of the pair is eth0 in its network namespace; its
	// name there says which interface on the host is the other end.
	ns, err := exec.CommandContext(ctx, "nsenter", "--net="+key, "ip", "-o", "link", "show", "eth0").Output()
	if err != nil {
		return sandboxLink{}, fmt.Errorf("the sandbox's interface: %w", err)
	}
	index, err := peerIndex(string(ns))
	if err != nil {
		return sandboxLink{}, err
	}
	veth, err := linkByIndex("/sys/class/net", index)
	if err != nil {
		return sandboxLink{}, err
	}
	return sandboxLink{Veth: veth, MAC: mac, IP: ip}, nil
}

// parseInspectLink reads "<netns path>|<ip>|<mac>".
func parseInspectLink(out string) (key, ip, mac string, err error) {
	f := strings.Split(strings.TrimSpace(out), "|")
	if len(f) != 3 || f[0] == "" {
		return "", "", "", errors.New("the sandbox is not on its network yet")
	}
	key, ip, mac = f[0], f[1], strings.ToLower(f[2])
	if p := net.ParseIP(ip); p == nil || p.To4() == nil {
		return "", "", "", errors.New("the sandbox has no IPv4 address yet")
	}
	if _, err := net.ParseMAC(mac); err != nil {
		return "", "", "", errors.New("the sandbox has no MAC address yet")
	}
	return key, ip, mac, nil
}

var peerRE = regexp.MustCompile(`^\d+:\s+eth0@if(\d+):`)

// peerIndex reads the host's interface index from "ip -o link show eth0"
// in the container's namespace: "2: eth0@if41: <...> ...".
func peerIndex(out string) (int, error) {
	m := peerRE.FindStringSubmatch(strings.TrimSpace(out))
	if m == nil {
		return 0, fmt.Errorf("unexpected interface of the sandbox: %.80q", out)
	}
	return strconv.Atoi(m[1])
}

var vethName = regexp.MustCompile(`^[A-Za-z0-9_.]{1,15}$`)

// linkByIndex names the interface with the index below sysfs.
func linkByIndex(sysfs string, index int) (string, error) {
	entries, err := os.ReadDir(sysfs)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(sysfs, e.Name(), "ifindex"))
		if err != nil {
			continue
		}
		if n, _ := strconv.Atoi(strings.TrimSpace(string(b))); n == index {
			if !vethName.MatchString(e.Name()) {
				return "", fmt.Errorf("unexpected interface name %q", e.Name())
			}
			return e.Name(), nil
		}
	}
	return "", fmt.Errorf("no interface %d on the host", index)
}

// lockScript is the nftables script that locks a sandbox's port. It is
// applied as one transaction and may be applied again.
func lockScript(l sandboxLink) string {
	chain := "sb_" + l.Veth
	return strings.Join([]string{
		"add table bridge " + lockTable,
		"add map bridge " + lockTable + " sandboxes { type ifname : verdict ; }",
		"add chain bridge " + lockTable + " prerouting { type filter hook prerouting priority -200 ; policy accept ; }",
		"flush chain bridge " + lockTable + " prerouting",
		"add rule bridge " + lockTable + " prerouting iifname vmap @sandboxes",
		"add chain bridge " + lockTable + " " + chain,
		"flush chain bridge " + lockTable + " " + chain,
		"add rule bridge " + lockTable + " " + chain + " ether saddr != " + l.MAC + " drop",
		"add rule bridge " + lockTable + " " + chain + " arp saddr ether != " + l.MAC + " drop",
		"add rule bridge " + lockTable + " " + chain + " arp saddr ip != " + l.IP + " drop",
		"add rule bridge " + lockTable + " " + chain + " ip saddr != " + l.IP + " drop",
		"add rule bridge " + lockTable + " " + chain + " ether type != { ip, arp } drop",
		fmt.Sprintf("add element bridge %s sandboxes { %q : jump %s }", lockTable, l.Veth, chain),
		"",
	}, "\n")
}

func unlockScript(veth string) string {
	return fmt.Sprintf("delete element bridge %s sandboxes { %q }\ndelete chain bridge %s sb_%s\n", lockTable, veth, lockTable, veth)
}

// nft applies an nftables script.
var nft = func(ctx context.Context, script string) error {
	if _, err := exec.LookPath("nft"); err != nil {
		return errors.New("Docker in sandboxes needs nftables (nft) on the host to keep sandboxes from posing as each other")
	}
	cmd := exec.CommandContext(ctx, "nft", "-f", "-")
	cmd.Stdin = strings.NewReader(script)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("nft: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// lockSandbox locks the port of the container on the sandboxes' network and
// returns the port, to unlock it when the sandbox is gone.
func (e *Egress) lockSandbox(ctx context.Context, container string) (string, error) {
	l, err := findLink(ctx, container, e.Network)
	if err != nil {
		return "", err
	}
	if err := nft(ctx, lockScript(l)); err != nil {
		return "", err
	}
	return l.Veth, nil
}

// unlockSandbox removes a port's lock. The port itself is gone with the
// container by then; what is left of the lock would otherwise pile up.
func unlockSandbox(ctx context.Context, veth string) {
	_ = nft(ctx, unlockScript(veth))
}
