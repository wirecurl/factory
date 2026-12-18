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
	return sharedVolume("factory-cache-", strings.ToLower(repo))
}

// sharedVolume names a volume runs share by key, safe for Docker whatever
// the key holds.
func sharedVolume(prefix, key string) string {
	sum := sha256.Sum256([]byte(key))
	slug := strings.Trim(notSlug.ReplaceAllString(strings.ToLower(key), "-"), "-")
	if len(slug) > 60 {
		slug = slug[:60]
	}
	return prefix + slug + "-" + hex.EncodeToString(sum[:4])
}

// ensureCache makes repo's cache volume when the host has none yet. It
// returns the volume's name.
func (m *Manager) ensureCache(ctx context.Context, repo, image, runtime string) (string, error) {
	name := CacheVolume(repo)
	return name, m.ensureShared(ctx, name, LabelCache, strings.ToLower(repo), image, runtime)
}

// ensureShared makes a volume runs share when the host has none yet,
// labelled label=value and owned by the image's user so the sandbox can
// write it.
func (m *Manager) ensureShared(ctx context.Context, name, label, value, image, runtime string) error {
	out, err := docker(ctx, "volume", "ls", "-q", "--filter", "label="+label)
	if err != nil {
		return err
	}
	if slices.Contains(strings.Fields(out), name) {
		return nil
	}
	args := []string{"volume", "create", "--label", LabelManaged + "=true", "--label", label + "=" + value}
	args = append(args, hostLabel(m.HostID)...)
	if _, err := docker(ctx, append(args, name)...); err != nil {
		return err
	}
	// A new volume belongs to root; the sandbox runs as the image's user.
	_, err = docker(ctx, "run", "--rm", "--network", "none", "--user", "0:0", "--runtime", runtime,
		"--label", LabelManaged+"=true", "-v", name+":/shared", "--entrypoint", "sh", image,
		"-c", "chown node:node /shared 2>/dev/null || chown 1000:1000 /shared")
	if err != nil {
		_, _ = docker(ctx, "volume", "rm", "-f", name)
		return err
	}
	return nil
}
