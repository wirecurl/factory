package host

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"slices"
	"strings"
)

// The runs of a repository on a host share a volume of package caches
// (uv, pip, npm, pnpm, yarn, Composer, Go modules and others), mounted at
// CacheMount, so a run that sets the app up from a fresh clone does not
// download every dependency again. The runner points the package
// managers there. Runs of the same repository can read what others put
// there; runs of other repositories cannot. The volume goes once no run
// of the repository is left on the host.

// LabelCache marks a cache volume with its repository (owner/name, in
// lower case).
const LabelCache = "factory.cache"

// CacheMount is where the cache volume is in the sandbox.
const CacheMount = "/cache"

var notSlug = regexp.MustCompile(`[^a-z0-9]+`)

// CacheVolume is the name of a repository's cache volume, such as
// factory-cache-acme-shop-1a2b3c4d.
func CacheVolume(repo string) string {
	repo = strings.ToLower(repo)
	sum := sha256.Sum256([]byte(repo))
	slug := strings.Trim(notSlug.ReplaceAllString(repo, "-"), "-")
	if len(slug) > 60 {
		slug = slug[:60]
	}
	return "factory-cache-" + slug + "-" + hex.EncodeToString(sum[:4])
}

// ensureCache makes repo's cache volume when the host has none yet, owned
// by the image's user so the sandbox can write it. It returns the volume's
// name.
func (m *Manager) ensureCache(ctx context.Context, repo, image, runtime string) (string, error) {
	name := CacheVolume(repo)
	out, err := docker(ctx, "volume", "ls", "-q", "--filter", "label="+LabelCache)
	if err != nil {
		return "", err
	}
	if slices.Contains(strings.Fields(out), name) {
		return name, nil
	}
	args := []string{"volume", "create", "--label", LabelManaged + "=true", "--label", LabelCache + "=" + strings.ToLower(repo)}
	args = append(args, hostLabel(m.HostID)...)
	if _, err := docker(ctx, append(args, name)...); err != nil {
		return "", err
	}
	// A new volume belongs to root; the sandbox runs as the image's user.
	_, err = docker(ctx, "run", "--rm", "--network", "none", "--user", "0:0", "--runtime", runtime,
		"--label", LabelManaged+"=true", "-v", name+":"+CacheMount, "--entrypoint", "sh", image,
		"-c", "chown node:node "+CacheMount+" 2>/dev/null || chown 1000:1000 "+CacheMount)
	if err != nil {
		_, _ = docker(ctx, "volume", "rm", "-f", name)
		return "", err
	}
	return name, nil
}
