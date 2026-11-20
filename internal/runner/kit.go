package runner

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// kitDir is where the host mounts the agent's managed files, read-only.
// Claude Code reads the instructions and settings there itself; skills and
// helpers it looks for in the agent's home, so they are linked there.
const kitDir = "/etc/claude-code"

// linkKit links the kit's skills and helpers into claudeDir (~/.claude) and
// removes links to ones that are gone. Entries the agent made itself, which
// are not links into the kit, stay untouched; a kit entry of the same name
// does not replace them.
func linkKit(kit, claudeDir string) error {
	var errs []error
	for _, kind := range []string{"skills", "agents"} {
		dst := filepath.Join(claudeDir, kind)
		src := filepath.Join(kit, kind)
		if entries, err := os.ReadDir(dst); err == nil {
			for _, e := range entries {
				p := filepath.Join(dst, e.Name())
				target, err := os.Readlink(p)
				if err != nil || !strings.HasPrefix(target, kit+"/") {
					continue
				}
				if _, err := os.Stat(target); err != nil {
					errs = append(errs, os.Remove(p))
				}
			}
		}
		entries, err := os.ReadDir(src)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if err := os.MkdirAll(dst, 0o755); err != nil {
			errs = append(errs, err)
			continue
		}
		for _, e := range entries {
			p := filepath.Join(dst, e.Name())
			target := filepath.Join(src, e.Name())
			if old, err := os.Readlink(p); err == nil {
				if old == target {
					continue
				}
				if !strings.HasPrefix(old, kit+"/") {
					continue
				}
				_ = os.Remove(p)
			} else if _, err := os.Lstat(p); err == nil {
				continue // the agent's own
			}
			errs = append(errs, os.Symlink(target, p))
		}
	}
	return errors.Join(errs...)
}
