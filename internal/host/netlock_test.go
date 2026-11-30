package host

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestParseInspectLink(t *testing.T) {
	key, ip, mac, err := parseInspectLink("/var/run/docker/netns/987cf7b9d32c|172.18.0.2|5A:04:A1:87:67:D3\n")
	if err != nil || key != "/var/run/docker/netns/987cf7b9d32c" || ip != "172.18.0.2" || mac != "5a:04:a1:87:67:d3" {
		t.Fatalf("got %q %q %q %v", key, ip, mac, err)
	}
	for _, out := range []string{
		"",
		"|172.18.0.2|5a:04:a1:87:67:d3",       // no namespace yet
		"/var/run/docker/netns/x||",           // not attached yet
		"/var/run/docker/netns/x|invalid IP|", // as Docker 29 prints it early
		"/var/run/docker/netns/x|fd00::2|5a:04:a1:87:67:d3", // no IPv4
		"/var/run/docker/netns/x|172.18.0.2|nonsense",
	} {
		if _, _, _, err := parseInspectLink(out); err == nil {
			t.Errorf("parseInspectLink(%q) took it", out)
		}
	}
}

func TestPeerIndex(t *testing.T) {
	out := `2: eth0@if41: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1500 qdisc noqueue state UP mode DEFAULT group default \    link/ether 5a:04:a1:87:67:d3 brd ff:ff:ff:ff:ff:ff link-netnsid 0`
	if n, err := peerIndex(out); err != nil || n != 41 {
		t.Fatalf("got %d, %v", n, err)
	}
	if _, err := peerIndex("2: eth0: <BROADCAST> mtu 1500"); err == nil {
		t.Fatal("took an interface without a peer")
	}
}

func TestLinkByIndex(t *testing.T) {
	sys := t.TempDir()
	for name, index := range map[string]string{"lo": "1", "eth0": "2", "veth1a2b3c4": "41", "bad;name": "42"} {
		must(t, os.MkdirAll(filepath.Join(sys, name), 0o755))
		must(t, os.WriteFile(filepath.Join(sys, name, "ifindex"), []byte(index+"\n"), 0o644))
	}
	if name, err := linkByIndex(sys, 41); err != nil || name != "veth1a2b3c4" {
		t.Fatalf("got %q, %v", name, err)
	}
	if _, err := linkByIndex(sys, 42); err == nil {
		t.Fatal("took a name that does not belong in an nftables script")
	}
	if _, err := linkByIndex(sys, 99); err == nil {
		t.Fatal("found an interface that is not there")
	}
}

func TestLockScriptHoldsThePortToItsAddresses(t *testing.T) {
	s := lockScript(sandboxLink{Veth: "veth1a2b3c4", MAC: "5a:04:a1:87:67:d3", IP: "172.18.0.2"})
	for _, want := range []string{
		"add table bridge factory\n",
		"iifname vmap @sandboxes",
		"sb_veth1a2b3c4 ether saddr != 5a:04:a1:87:67:d3 drop",
		"sb_veth1a2b3c4 arp saddr ether != 5a:04:a1:87:67:d3 drop",
		"sb_veth1a2b3c4 arp saddr ip != 172.18.0.2 drop",
		"sb_veth1a2b3c4 ip saddr != 172.18.0.2 drop",
		"sb_veth1a2b3c4 ether type != { ip, arp } drop",
		`add element bridge factory sandboxes { "veth1a2b3c4" : jump sb_veth1a2b3c4 }`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("script lacks %q:\n%s", want, s)
		}
	}
	// Applying it again starts the chains afresh rather than adding rules.
	if !strings.Contains(s, "flush chain bridge factory sb_veth1a2b3c4\n") || !strings.Contains(s, "flush chain bridge factory prerouting\n") {
		t.Errorf("script does not flush its chains:\n%s", s)
	}
}

func TestLockSandbox(t *testing.T) {
	oldFind, oldNft := findLink, nft
	t.Cleanup(func() { findLink, nft = oldFind, oldNft })
	var scripts []string
	nft = func(_ context.Context, s string) error { scripts = append(scripts, s); return nil }
	findLink = func(_ context.Context, container, network string) (sandboxLink, error) {
		if container != "factory-r1-s1" || network != "factory-sandboxes-h" {
			t.Errorf("looked up %s on %s", container, network)
		}
		return sandboxLink{Veth: "vethabc", MAC: "02:42:ac:12:00:02", IP: "172.18.0.2"}, nil
	}
	e := &Egress{Network: "factory-sandboxes-h"}
	veth, err := e.lockSandbox(context.Background(), "factory-r1-s1")
	if err != nil || veth != "vethabc" || len(scripts) != 1 {
		t.Fatalf("veth %q, err %v, scripts %d", veth, err, len(scripts))
	}
	unlockSandbox(context.Background(), veth)
	if len(scripts) != 2 || !strings.Contains(scripts[1], `delete element bridge factory sandboxes { "vethabc" }`) || !strings.Contains(scripts[1], "delete chain bridge factory sb_vethabc") {
		t.Fatalf("unlock script: %q", scripts[1:])
	}

	nft = func(context.Context, string) error { return errors.New("no nft") }
	if _, err := e.lockSandbox(context.Background(), "factory-r1-s1"); err == nil {
		t.Fatal("a sandbox whose port could not be locked counts as locked")
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestSandboxWithDockerStartsAsRootAndLocksItsPort(t *testing.T) {
	oldFind, oldNft := findLink, nft
	t.Cleanup(func() { findLink, nft = oldFind, oldNft })
	var mu sync.Mutex
	var scripts []string
	nft = func(_ context.Context, s string) error {
		mu.Lock()
		scripts = append(scripts, s)
		mu.Unlock()
		return nil
	}
	findLink = func(context.Context, string, string) (sandboxLink, error) {
		return sandboxLink{Veth: "vethabc", MAC: "02:42:ac:12:00:02", IP: "172.18.0.2"}, nil
	}

	m, f := newTestManager(t, awake(DefaultSettings()))
	m.Egress = &Egress{Network: "factory-sandboxes-h", Gateway: "172.18.0.1"}
	var args []string
	spawn := m.spawn
	m.spawn = func(a []string) *exec.Cmd { args = a; return spawn(a) }

	o := newRun("ada")
	o.Runtime = DockerRuntime
	run, err := prompt(t, m, o, "hello")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"--runtime runsc-docker", "--user 0:0", "--cap-add ALL", "-v factory-" + run.ID + "-docker:/var/lib/docker", "-e FACTORY_DOCKER=1"} {
		if !strings.Contains(joined, want) {
			t.Errorf("docker run lacks %q: %s", want, joined)
		}
	}
	if strings.Contains(joined, "--cap-drop") {
		t.Errorf("docker run drops the capabilities Docker needs: %s", joined)
	}
	if _, ok := f.volumes["factory-"+run.ID+"-docker"]; !ok {
		t.Error("no volume for the sandbox's Docker")
	}
	waitFor(t, "the lock", func() bool { mu.Lock(); defer mu.Unlock(); return len(scripts) == 1 })
	stored, _ := m.Store.Load(run.ID)
	if stored.DockerVolume != "factory-"+run.ID+"-docker" || !slices.Contains(stored.volumes(), stored.DockerVolume) {
		t.Fatalf("run's volumes = %v", stored.volumes())
	}

	m.Stop(run.ID, "test")
	waitFor(t, "the unlock", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(scripts) == 2 && strings.Contains(scripts[1], "delete chain bridge factory sb_vethabc")
	})
}

func TestSandboxWithoutGatewayGetsNoDocker(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	var args []string
	spawn := m.spawn
	m.spawn = func(a []string) *exec.Cmd { args = a; return spawn(a) }
	o := newRun("ada")
	o.Runtime = DockerRuntime
	if _, err := prompt(t, m, o, "hello"); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	if strings.Contains(joined, "FACTORY_DOCKER") || !strings.Contains(joined, "--cap-drop ALL") {
		t.Fatalf("a sandbox whose network cannot be locked got Docker: %s", joined)
	}
}
