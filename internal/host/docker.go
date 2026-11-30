package host

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// Labels on every Docker object Factory creates. Cleanup only ever touches
// objects that carry LabelManaged.
const (
	LabelManaged  = "factory.managed"
	LabelRun      = "factory.run"
	LabelDeadline = "factory.deadline" // unix seconds; containers only
	// LabelHost names the host that made the object. Hosts that share one
	// Docker engine leave each other's objects alone.
	LabelHost = "factory.host"
)

// docker runs one Docker CLI command and returns its output. The CLI keeps
// this package free of dependencies; everything goes through this function
// and Manager.spawn, so the Engine API can replace it in one place.
func docker(ctx context.Context, args ...string) (string, error) {
	return execDocker(ctx, args...)
}

// execDocker is a variable so tests can stand in for Docker.
var execDocker = func(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("docker %s: %w: %s", args[0], err, strings.TrimSpace(errb.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

type container struct {
	ID      string    `json:"Id"`
	Name    string    `json:"Name"`
	Created time.Time `json:"Created"`
	State   struct {
		Running bool   `json:"Running"`
		Status  string `json:"Status"`
	} `json:"State"`
	Config struct {
		Labels map[string]string `json:"Labels"`
	} `json:"Config"`
}

type volume struct {
	Name      string            `json:"Name"`
	CreatedAt time.Time         `json:"CreatedAt"`
	Labels    map[string]string `json:"Labels"`
}

func managedContainers(ctx context.Context) ([]container, error) {
	ids, err := docker(ctx, "ps", "-aq", "--filter", "label="+LabelManaged+"=true")
	if err != nil || ids == "" {
		return nil, err
	}
	out, err := docker(ctx, append([]string{"inspect"}, strings.Fields(ids)...)...)
	if err != nil {
		return nil, err
	}
	var cs []container
	if err := json.Unmarshal([]byte(out), &cs); err != nil {
		return nil, err
	}
	for i := range cs {
		cs[i].Name = strings.TrimPrefix(cs[i].Name, "/")
	}
	return cs, nil
}

func managedVolumes(ctx context.Context) ([]volume, error) {
	names, err := docker(ctx, "volume", "ls", "-q", "--filter", "label="+LabelManaged+"=true")
	if err != nil || names == "" {
		return nil, err
	}
	out, err := docker(ctx, append([]string{"volume", "inspect"}, strings.Fields(names)...)...)
	if err != nil {
		return nil, err
	}
	var vs []volume
	return vs, json.Unmarshal([]byte(out), &vs)
}

func createVolume(ctx context.Context, name, run, hostID string) error {
	args := []string{"volume", "create", "--label", LabelManaged + "=true", "--label", LabelRun + "=" + run}
	if hostID != "" {
		args = append(args, "--label", LabelHost+"="+hostID)
	}
	_, err := docker(ctx, append(args, name)...)
	return err
}

// hostLabel is the label arguments that mark an object as this host's.
func hostLabel(hostID string) []string {
	if hostID == "" {
		return nil
	}
	return []string{"--label", LabelHost + "=" + hostID}
}

// DockerRuntime is gVisor registered with raw sockets (runsc --net-raw),
// which a Docker engine inside the sandbox needs for its networks. A run on
// it gets its own Docker, so a repository's Compose services run beside the
// agent. Only gVisor keeps that engine's root rights away from the host.
const DockerRuntime = "runsc-docker"

// DefaultRuntime prefers gVisor with Docker inside, then gVisor, when the
// host has them.
func DefaultRuntime(ctx context.Context) string {
	out, err := docker(ctx, "info", "--format", "{{json .Runtimes}}")
	switch {
	case err != nil:
	case strings.Contains(out, `"`+DockerRuntime+`"`):
		return DockerRuntime
	case strings.Contains(out, `"runsc"`):
		return "runsc"
	}
	return "runc"
}

// DockerVersion is the version of the Docker engine.
func DockerVersion(ctx context.Context) (string, error) {
	out, err := docker(ctx, "version", "--format", "{{.Server.Version}}")
	return strings.TrimSpace(out), err
}

// ImageExists reports whether an image is present on this machine.
func ImageExists(ctx context.Context, image string) bool {
	_, err := docker(ctx, "image", "inspect", "--format", "{{.Id}}", image)
	return err == nil
}
