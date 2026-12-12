// Package inspect reads a run's work state from inside a sandbox: the file
// tree, one file, and the diff of everything the run changed. It runs as
// "factory inspect", either in the live sandbox or in a short-lived helper
// container on the same volumes, and prints JSON.
//
// The diff compares the work tree with a baseline snapshot taken when the
// run's first sandbox started. The snapshot is a separate Git directory in
// the home volume, so it neither needs nor touches a repository the agent
// works in. Reading needs no write access to either volume.
package inspect

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"factory/internal/repo"
)

const (
	MaxEntries   = 5000
	MaxFileBytes = 512 << 10
	MaxDiffBytes = 4 << 20
	MaxRawBytes  = 10 << 20
)

// Skipped directories appear in the tree but are not descended into.
var skipped = map[string]bool{".git": true, "node_modules": true, ".venv": true, "__pycache__": true}

type Entry struct {
	Path    string `json:"path"` // relative to the work root, with forward slashes
	Dir     bool   `json:"dir,omitempty"`
	Link    bool   `json:"link,omitempty"`
	Size    int64  `json:"size,omitempty"`
	Skipped bool   `json:"skipped,omitempty"` // directory whose content is not listed
}

type Tree struct {
	Entries   []Entry `json:"entries"`
	Truncated bool    `json:"truncated,omitempty"`
}

// ListTree walks root without following symbolic links.
func ListTree(root string) (Tree, error) {
	t := Tree{Entries: []Entry{}}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == root {
				return err
			}
			return nil
		}
		if p == root {
			return nil
		}
		if len(t.Entries) >= MaxEntries {
			t.Truncated = true
			return fs.SkipAll
		}
		rel, _ := filepath.Rel(root, p)
		e := Entry{Path: filepath.ToSlash(rel), Dir: d.IsDir(), Link: d.Type()&fs.ModeSymlink != 0}
		if info, err := d.Info(); err == nil && !e.Dir {
			e.Size = info.Size()
		}
		if e.Dir && skipped[d.Name()] {
			e.Skipped = true
			t.Entries = append(t.Entries, e)
			return fs.SkipDir
		}
		t.Entries = append(t.Entries, e)
		return nil
	})
	return t, err
}

type File struct {
	Path      string `json:"path"`
	Size      int64  `json:"size"`
	Binary    bool   `json:"binary,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	Text      string `json:"text"`
}

// ErrOutside is returned for a path that leaves the work root, also through
// a symbolic link.
var ErrOutside = errors.New("path is outside the work directory")

// ReadFile returns a text file below root. Binary files come back without
// content.
func ReadFile(root, rel string) (File, error) {
	clean := path.Clean("/" + filepath.ToSlash(rel))[1:]
	if clean == "" {
		return File{}, errors.New("no file given")
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return File{}, err
	}
	target, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(clean)))
	if err != nil {
		return File{}, err
	}
	if target != realRoot && !strings.HasPrefix(target, realRoot+string(filepath.Separator)) {
		return File{}, ErrOutside
	}
	f, err := os.Open(target)
	if err != nil {
		return File{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return File{}, err
	}
	if !info.Mode().IsRegular() {
		return File{}, fmt.Errorf("%s is not a regular file", clean)
	}
	out := File{Path: clean, Size: info.Size()}
	b, err := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
	if err != nil {
		return File{}, err
	}
	if len(b) > MaxFileBytes {
		b, out.Truncated = b[:MaxFileBytes], true
	}
	if isBinary(b, out.Truncated) {
		out.Binary = true
		return out, nil
	}
	out.Text = string(b)
	return out, nil
}

// Refusals of ReadRaw that its caller tells apart.
var (
	ErrBadPath  = errors.New("the path must be relative to the work directory, without . or .. parts")
	ErrNoFile   = errors.New("no such file")
	ErrNotFile  = errors.New("not a regular file")
	ErrTooLarge = errors.New("file too large")
)

// CheckPath refuses a path ReadRaw does not take: absolute, not in its
// shortest form, or leading up out of the work directory.
func CheckPath(rel string) error {
	if rel == "" || rel == "." || path.IsAbs(rel) || path.Clean(rel) != rel ||
		rel == ".." || strings.HasPrefix(rel, "../") || strings.ContainsRune(rel, 0) {
		return ErrBadPath
	}
	return nil
}

// ReadRaw returns a regular file below root as it is, up to MaxRawBytes.
// Symbolic links are followed only while they are relative and stay below
// root, also when the tree changes during the read.
func ReadRaw(root, rel string) ([]byte, error) {
	if err := CheckPath(rel); err != nil {
		return nil, err
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	// Stat first, so that a device or a pipe is never opened.
	info, err := r.Stat(rel)
	if err != nil {
		return nil, rootError(rel, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: %s", ErrNotFile, rel)
	}
	if info.Size() > MaxRawBytes {
		return nil, tooLarge(rel, info.Size())
	}
	f, err := r.OpenFile(rel, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, rootError(rel, err)
	}
	defer f.Close()
	if info, err = f.Stat(); err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: %s", ErrNotFile, rel)
	}
	b, err := io.ReadAll(io.LimitReader(f, MaxRawBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > MaxRawBytes {
		return nil, tooLarge(rel, int64(len(b)))
	}
	return b, nil
}

func tooLarge(rel string, size int64) error {
	return fmt.Errorf("%w: %s has %d bytes, more than the %d a raw read hands out", ErrTooLarge, rel, size, MaxRawBytes)
}

func rootError(rel string, err error) error {
	var errno syscall.Errno
	switch {
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENOTDIR):
		return fmt.Errorf("%w: %s", ErrNoFile, rel)
	case !errors.As(err, &errno):
		// os.Root reports a way out, also through an absolute link, with an
		// error of its own instead of the system's.
		return ErrOutside
	}
	return err
}

// exitCodes carry ReadRaw's refusals through Docker, which passes on only
// the exit status and the message.
var exitCodes = []struct {
	err  error
	code int
}{{ErrBadPath, 3}, {ErrOutside, 4}, {ErrNoFile, 5}, {ErrNotFile, 6}, {ErrTooLarge, 7}}

// ExitCode is the exit status "factory" ends with after err.
func ExitCode(err error) int {
	for _, c := range exitCodes {
		if errors.Is(err, c.err) {
			return c.code
		}
	}
	return 1
}

// ExitError is the refusal behind an exit status of "factory inspect raw",
// or nil.
func ExitError(code int) error {
	for _, c := range exitCodes {
		if c.code == code {
			return c.err
		}
	}
	return nil
}

// isBinary treats data with NUL bytes or invalid UTF-8 as binary. cut says
// the data was cut off, which may split the last character.
func isBinary(b []byte, cut bool) bool {
	head := b
	if len(head) > 8000 {
		head, cut = head[:8000], true
	}
	if bytes.IndexByte(head, 0) >= 0 {
		return true
	}
	for i := 0; cut && i < 3 && len(head) > 0 && !utf8.Valid(head); i++ {
		head = head[:len(head)-1]
	}
	return !utf8.Valid(head)
}

// Baseline is where the snapshot lives, below the sandbox user's home.
func Baseline(home string) string { return filepath.Join(home, ".factory", "baseline.git") }

const baselineRef = "refs/heads/baseline"

func git(env []string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-c", "gc.auto=0", "-c", "core.quotepath=off"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_AUTHOR_NAME=Factory", "GIT_AUTHOR_EMAIL=factory@localhost",
		"GIT_COMMITTER_NAME=Factory", "GIT_COMMITTER_EMAIL=factory@localhost")
	cmd.Env = append(cmd.Env, env...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(errb.String()))
	}
	return out.Bytes(), nil
}

// EnsureBaseline takes the snapshot of root unless one exists. It reports
// whether it took one.
func EnsureBaseline(root, dir string) (bool, error) {
	if _, err := os.Stat(filepath.Join(dir, baselineRef)); err == nil {
		return false, nil
	}
	if _, err := exec.LookPath("git"); err != nil {
		return false, errors.New("git is not installed in the sandbox image, so the run has no baseline for its diff")
	}
	_ = os.RemoveAll(dir) // a half-made snapshot from an earlier attempt
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return false, err
	}
	if _, err := git(nil, "init", "-q", "--bare", dir); err != nil {
		return false, err
	}
	if err := os.WriteFile(filepath.Join(dir, "info", "exclude"), []byte("node_modules/\n"), 0o644); err != nil {
		return false, err
	}
	env := []string{"GIT_DIR=" + dir, "GIT_WORK_TREE=" + root, "GIT_INDEX_FILE=" + filepath.Join(dir, "index")}
	if _, err := git(env, "add", "-A"); err != nil {
		return false, err
	}
	tree, err := git(env, "write-tree")
	if err != nil {
		return false, err
	}
	commit, err := git(env, "commit-tree", strings.TrimSpace(string(tree)), "-m", "baseline")
	if err != nil {
		return false, err
	}
	// The ref is written last, so its presence means the snapshot is complete.
	_, err = git(env, "update-ref", baselineRef, strings.TrimSpace(string(commit)))
	return err == nil, err
}

type FileStat struct {
	Path      string `json:"path"`
	OldPath   string `json:"oldPath,omitempty"`
	Status    string `json:"status"` // added, modified, deleted, renamed
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Binary    bool   `json:"binary,omitempty"`
}

type Diff struct {
	Since     time.Time  `json:"since"`
	Files     []FileStat `json:"files"`
	Patch     string     `json:"patch"`
	Truncated bool       `json:"truncated,omitempty"`
}

// ErrNoBaseline means the run has no snapshot to compare with.
var ErrNoBaseline = errors.New("the run has no baseline yet; it is taken when its first sandbox starts")

// DiffBaseline compares root with the snapshot in dir. All writes go to a
// temporary directory, so both may be mounted read-only.
func DiffBaseline(root, dir string) (Diff, error) {
	info, err := os.Stat(filepath.Join(dir, baselineRef))
	if err != nil {
		return Diff{}, ErrNoBaseline
	}
	tmp, err := os.MkdirTemp("", "factory-diff-")
	if err != nil {
		return Diff{}, err
	}
	defer os.RemoveAll(tmp)
	if err := os.MkdirAll(filepath.Join(tmp, "objects"), 0o700); err != nil {
		return Diff{}, err
	}
	env := []string{"GIT_DIR=" + dir, "GIT_WORK_TREE=" + root,
		"GIT_INDEX_FILE=" + filepath.Join(tmp, "index"),
		"GIT_OBJECT_DIRECTORY=" + filepath.Join(tmp, "objects"),
		"GIT_ALTERNATE_OBJECT_DIRECTORIES=" + filepath.Join(dir, "objects")}
	if _, err := git(env, "add", "-A"); err != nil {
		return Diff{}, err
	}
	d := Diff{Since: info.ModTime().UTC(), Files: []FileStat{}}
	numstat, err := git(env, "diff", "--cached", "--numstat", "-z", "-M", baselineRef)
	if err != nil {
		return Diff{}, err
	}
	status, err := git(env, "diff", "--cached", "--name-status", "-z", "-M", baselineRef)
	if err != nil {
		return Diff{}, err
	}
	d.Files = parseStats(numstat, status)
	patch, err := git(env, "diff", "--cached", "--no-color", "--no-ext-diff", "-M", baselineRef)
	if err != nil {
		return Diff{}, err
	}
	if len(patch) > MaxDiffBytes {
		patch, d.Truncated = patch[:MaxDiffBytes], true
	}
	d.Patch = string(patch)
	return d, nil
}

// parseStats joins the -z output of --numstat and --name-status.
func parseStats(numstat, status []byte) []FileStat {
	names := map[string]string{"A": "added", "M": "modified", "D": "deleted", "R": "renamed", "T": "modified", "C": "added"}
	var files []FileStat
	f := strings.Split(string(status), "\x00")
	for i := 0; i < len(f) && f[i] != ""; {
		code := f[i]
		fs := FileStat{Status: names[code[:1]]}
		if fs.Status == "" {
			fs.Status = "modified"
		}
		if code[0] == 'R' || code[0] == 'C' {
			if i+2 >= len(f) {
				break
			}
			fs.OldPath, fs.Path = f[i+1], f[i+2]
			i += 3
		} else {
			if i+1 >= len(f) {
				break
			}
			fs.Path = f[i+1]
			i += 2
		}
		files = append(files, fs)
	}
	byPath := map[string]*FileStat{}
	for i := range files {
		byPath[files[i].Path] = &files[i]
	}
	n := strings.Split(string(numstat), "\x00")
	for i := 0; i < len(n) && n[i] != ""; {
		parts := strings.SplitN(n[i], "\t", 3)
		if len(parts) < 3 {
			break
		}
		p := parts[2]
		i++
		if p == "" { // rename: old and new path follow as their own fields
			if i+1 >= len(n) {
				break
			}
			p = n[i+1]
			i += 2
		}
		if fs := byPath[p]; fs != nil {
			if parts[0] == "-" {
				fs.Binary = true
			} else {
				fs.Additions, _ = strconv.Atoi(parts[0])
				fs.Deletions, _ = strconv.Atoi(parts[1])
			}
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	if files == nil {
		files = []FileStat{}
	}
	return files
}

// Main is "factory inspect <tree|file PATH|raw PATH|diff|git BASE|baseline>".
// It prints JSON, or the file itself for raw, on success and a message on
// failure.
func Main(args []string, stdout io.Writer) error {
	root := envOr("FACTORY_WORK", "/work")
	home := envOr("HOME", "/home/node")
	if len(args) == 0 {
		return errors.New("inspect: want tree, file PATH, raw PATH, diff or baseline")
	}
	var v any
	var err error
	switch args[0] {
	case "tree":
		v, err = ListTree(root)
	case "file":
		if len(args) < 2 {
			return errors.New("inspect file: missing path")
		}
		v, err = ReadFile(root, args[1])
	case "raw":
		if len(args) < 2 {
			return errors.New("inspect raw: missing path")
		}
		b, err := ReadRaw(root, args[1])
		if err != nil {
			return err
		}
		_, err = stdout.Write(b)
		return err
	case "diff":
		v, err = DiffBaseline(root, Baseline(home))
	case "git":
		base := ""
		if len(args) > 1 {
			base = args[1]
		}
		v, err = repo.Read(context.Background(), root, base)
	case "baseline":
		var took bool
		took, err = EnsureBaseline(root, Baseline(home))
		v = map[string]bool{"created": took}
	default:
		return fmt.Errorf("inspect: unknown %q", args[0])
	}
	if err != nil {
		return err
	}
	return json.NewEncoder(stdout).Encode(v)
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
