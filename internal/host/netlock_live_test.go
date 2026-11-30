//go:build live

package host

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// TestLiveNetLock checks the lock against a real sandbox that tries to pose
// as another address. It needs a host with Docker, the runsc-docker runtime
// and nft, as root:
//
//	go test -c -tags live -o netlock.test ./internal/host/ && ./netlock.test -test.run TestLiveNetLock -test.v
func TestLiveNetLock(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	network, name := "factory-netlock-test", "factory-netlock-test-a"
	_, _ = docker(ctx, "rm", "-f", name)
	_, _ = docker(ctx, "network", "rm", network)
	if _, err := docker(ctx, "network", "create", "--internal", "--opt", "com.docker.network.bridge.enable_icc=false", network); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = docker(context.Background(), "rm", "-f", name)
		_, _ = docker(context.Background(), "network", "rm", network)
	})
	gw, err := docker(ctx, "network", "inspect", "-f", "{{range .IPAM.Config}}{{.Gateway}}{{end}}", network)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := docker(ctx, "run", "-d", "--name", name, "--runtime", DockerRuntime, "--cap-add", "ALL",
		"--network", network, "alpine", "sleep", "600"); err != nil {
		t.Fatal(err)
	}
	ip, err := docker(ctx, "inspect", "-f", "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}", name)
	if err != nil {
		t.Fatal(err)
	}
	// An address of the same network that is not the sandbox's own.
	parts := strings.Split(ip, ".")
	parts[3] = "250"
	other := strings.Join(parts, ".")
	if _, err := docker(ctx, "exec", name, "ip", "addr", "add", other+"/32", "dev", "eth0"); err != nil {
		t.Fatal(err)
	}
	ping := func(from string) bool {
		_, err := docker(ctx, "exec", name, "ping", "-c", "1", "-W", "2", "-I", from, gw)
		return err == nil
	}

	// Without the lock, the sandbox reaches the host from any address.
	if !ping(ip) || !ping(other) {
		t.Fatalf("before the lock the host did not answer (own %v, other %v); the test proves nothing", ping(ip), ping(other))
	}

	e := &Egress{Network: network}
	veth, err := e.lockSandbox(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("locked %s (%s) on %s", name, ip, veth)
	if !ping(ip) {
		t.Fatal("the lock keeps the sandbox from its own address")
	}
	if ping(other) {
		t.Fatalf("with the lock the sandbox still reaches the host as %s", other)
	}
	// A sandbox that takes another MAC address gets nowhere either.
	if _, err := docker(ctx, "exec", name, "ip", "link", "set", "eth0", "address", "02:00:00:00:00:99"); err == nil {
		if ping(ip) {
			t.Fatal("with the lock the sandbox still reaches the host from another MAC address")
		}
	} else {
		t.Logf("the sandbox cannot change its MAC address: %v", err)
	}

	unlockSandbox(ctx, veth)
	if out, err := exec.CommandContext(ctx, "nft", "list", "chain", "bridge", lockTable, "sb_"+veth).CombinedOutput(); err == nil {
		t.Fatalf("the lock's chain is still there after the unlock:\n%s", out)
	}
}
