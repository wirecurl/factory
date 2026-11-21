// Package repo is the Git work of a run inside its sandbox: cloning the
// run's repository into the work directory, reading the branch's state,
// committing and pushing. Git in the sandbox has no token: its requests to
// GitHub go to the host's gateway, and the central server adds the token
// on the way out, for the run's repository only.
package repo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var namePattern = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})/[A-Za-z0-9._-]{1,100}$`)

// Parse reads a GitHub repository given as owner/name or as its address,
// https or SSH, and returns owner/name.
func Parse(s string) (string, error) {
	s = strings.TrimSpace(s)
	for _, p := range []string{"https://github.com/", "http://github.com/", "ssh://git@github.com/", "git@github.com:", "github.com/"} {
		if rest, ok := strings.CutPrefix(s, p); ok {
			s = rest
			break
		}
	}
	s = strings.TrimSuffix(strings.TrimSuffix(s, "/"), ".git")
	if !namePattern.MatchString(s) || strings.Contains(s, "..") {
		return "", fmt.Errorf("%q is not a GitHub repository; give it as owner/name", s)
	}
	return s, nil
}

// URL is the address a sandbox clones the repository from. Git there sends
// it to the gateway, which is set up to take github.com.
func URL(name string) string { return "https://github.com/" + name + ".git" }

// ValidBranch checks a branch name against what Git allows, a little more
// strictly.
func ValidBranch(b string) bool {
	if b == "" || len(b) > 200 || strings.HasPrefix(b, "-") || strings.HasPrefix(b, "/") || strings.HasSuffix(b, "/") ||
		strings.HasSuffix(b, ".lock") || strings.HasSuffix(b, ".") || strings.Contains(b, "..") || strings.Contains(b, "//") ||
		strings.Contains(b, "@{") || b == "HEAD" {
		return false
	}
	for _, r := range b {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._/-+", r)) {
			return false
		}
	}
	return true
}

// Spec is what the runner needs to set up the work directory.
type Spec struct {
	URL    string `json:"url"`
	Base   string `json:"base,omitempty"` // empty: the repository's default branch
	Branch string `json:"branch"`         // the run's own branch
}

// Cloned is the work directory's branch after Clone.
type Cloned struct {
	Base   string `json:"base"`
	Branch string `json:"branch"`
	Commit string `json:"commit,omitempty"`
	// Fresh is false when the directory had the repository already, as in
	// every sandbox after the first.
	Fresh bool `json:"fresh"`
}

func gitCmd(ctx context.Context, dir string, args ...string) *exec.Cmd {
	// The work directory may belong to another user, as in a helper
	// container that reads it.
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "safe.directory=*"}, args...)...)
	cmd.Dir = dir
	// Nobody can answer a password prompt in a sandbox.
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
	return cmd
}

// run runs git in dir and returns its output, trimmed; the error carries
// what git said.
func run(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := runRaw(ctx, dir, args...)
	return strings.TrimSpace(out), err
}

// runRaw is run without trimming, for output whose spaces mean something.
func runRaw(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := gitCmd(ctx, dir, args...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = strings.TrimSpace(out.String())
		}
		if msg == "" {
			msg = err.Error()
		}
		return out.String(), errors.New(lastLines(msg, 6))
	}
	return out.String(), nil
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// IsRepo reports whether dir is the top of a Git work tree.
func IsRepo(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

// Clone makes dir a clone of the repository on the run's branch, unless
// it is one already. dir must be empty otherwise.
func Clone(ctx context.Context, dir string, spec Spec, log io.Writer) (Cloned, error) {
	if IsRepo(dir) {
		c := Cloned{Base: spec.Base, Branch: spec.Branch}
		c.Commit, _ = run(ctx, dir, "rev-parse", "-q", "--verify", "HEAD")
		return c, nil
	}
	if entries, err := os.ReadDir(dir); err != nil {
		return Cloned{}, err
	} else if len(entries) > 0 {
		return Cloned{}, errors.New("the work directory has files but is no Git repository")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	args := []string{"clone", "--origin", "origin"}
	// An empty repository has no branch to start from yet.
	if spec.Base != "" {
		heads, err := run(ctx, dir, "ls-remote", "--heads", "--", spec.URL)
		if err != nil {
			return Cloned{}, err
		}
		if heads != "" {
			args = append(args, "--branch", spec.Base)
		}
	}
	args = append(args, "--", spec.URL, ".")
	cmd := gitCmd(ctx, dir, args...)
	var errb bytes.Buffer
	cmd.Stdout = log
	cmd.Stderr = io.MultiWriter(log, &errb)
	if err := cmd.Run(); err != nil {
		msg := lastLines(errb.String(), 4)
		if msg == "" {
			msg = err.Error()
		}
		return Cloned{}, errors.New(msg)
	}
	c := Cloned{Base: spec.Base, Branch: spec.Branch, Fresh: true}
	if c.Base == "" {
		c.Base, _ = run(ctx, dir, "symbolic-ref", "--short", "-q", "HEAD")
	}
	if c.Branch != "" && c.Branch != c.Base {
		// A branch of that name on GitHub is taken up, as when the run's
		// work state was lost and it starts again.
		if _, err := run(ctx, dir, "rev-parse", "-q", "--verify", "refs/remotes/origin/"+c.Branch); err == nil {
			_, err = run(ctx, dir, "checkout", "-q", "-b", c.Branch, "--track", "origin/"+c.Branch)
			if err != nil {
				return c, err
			}
		} else if _, err := run(ctx, dir, "checkout", "-q", "-b", c.Branch); err != nil {
			return c, err
		}
	}
	// "git push" publishes the current branch under its own name.
	for _, kv := range [][2]string{{"push.default", "current"}, {"push.autoSetupRemote", "true"}} {
		if _, err := run(ctx, dir, "config", kv[0], kv[1]); err != nil {
			return c, err
		}
	}
	c.Commit, _ = run(ctx, dir, "rev-parse", "-q", "--verify", "HEAD")
	return c, nil
}

// Commit is one commit on the branch.
type Commit struct {
	SHA     string    `json:"sha"`
	Subject string    `json:"subject"`
	Author  string    `json:"author"`
	Time    time.Time `json:"time"`
}

// Change is a file that differs from the last commit.
type Change struct {
	Path string `json:"path"`
	Code string `json:"code"` // two letters as in git status --short, e.g. " M", "??"
}

// Status is where the branch stands.
type Status struct {
	Repo   bool   `json:"repo"`
	Branch string `json:"branch,omitempty"`
	Head   string `json:"head,omitempty"`
	Base   string `json:"base,omitempty"`
	// Ahead counts the commits on the branch that the base does not have,
	// as far as this clone knows the base; Behind the other way round.
	Ahead  int `json:"ahead"`
	Behind int `json:"behind"`
	// Pushed says the branch exists on GitHub (as of the last push or
	// fetch); Unpushed counts the commits it does not have yet.
	Pushed   bool     `json:"pushed"`
	Unpushed int      `json:"unpushed"`
	Commits  []Commit `json:"commits"`
	Changes  []Change `json:"changes"`
	// ChangeCount is the number of changed files, also when Changes is cut.
	ChangeCount int `json:"changeCount"`
}

const (
	maxCommits = 50
	maxChanges = 200
)

func count(ctx context.Context, dir, spec string) int {
	out, err := run(ctx, dir, "rev-list", "--count", spec)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(out)
	return n
}

// Read tells where the branch in dir stands against base. It only reads,
// so it works on a read-only mount.
func Read(ctx context.Context, dir, base string) (Status, error) {
	st := Status{Base: base, Commits: []Commit{}, Changes: []Change{}}
	if !IsRepo(dir) {
		return st, nil
	}
	st.Repo = true
	g := func(args ...string) (string, error) { return run(ctx, dir, args...) }
	st.Branch, _ = g("symbolic-ref", "--short", "-q", "HEAD")
	st.Head, _ = g("rev-parse", "-q", "--verify", "HEAD")
	baseRef := ""
	if base != "" {
		if _, err := g("rev-parse", "-q", "--verify", "refs/remotes/origin/"+base); err == nil {
			baseRef = "refs/remotes/origin/" + base
		}
	}
	if st.Head != "" {
		rng := "HEAD"
		if baseRef != "" {
			rng = baseRef + "..HEAD"
			st.Ahead = count(ctx, dir, rng)
			st.Behind = count(ctx, dir, "HEAD.."+baseRef)
		}
		out, err := g("log", "--no-color", "-n", strconv.Itoa(maxCommits), "--format=%H%x1f%s%x1f%an%x1f%aI", rng)
		if err == nil {
			for _, line := range strings.Split(out, "\n") {
				f := strings.Split(line, "\x1f")
				if len(f) != 4 {
					continue
				}
				t, _ := time.Parse(time.RFC3339, f[3])
				st.Commits = append(st.Commits, Commit{SHA: f[0], Subject: f[1], Author: f[2], Time: t})
			}
		}
		if baseRef == "" {
			st.Ahead = len(st.Commits)
		}
		if st.Branch != "" {
			if _, err := g("rev-parse", "-q", "--verify", "refs/remotes/origin/"+st.Branch); err == nil && st.Branch != base {
				st.Pushed = true
				st.Unpushed = count(ctx, dir, "refs/remotes/origin/"+st.Branch+"..HEAD")
			} else {
				st.Unpushed = st.Ahead
			}
		}
	}
	// Not trimmed: the first entry may start with a space.
	out, err := runRaw(ctx, dir, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return st, err
	}
	entries := strings.Split(out, "\x00")
	for i := 0; i < len(entries); i++ {
		e := entries[i]
		if len(e) < 4 {
			continue
		}
		code, path := e[:2], e[3:]
		if strings.ContainsAny(code, "RC") {
			i++ // the old name follows
		}
		st.ChangeCount++
		if len(st.Changes) < maxChanges {
			st.Changes = append(st.Changes, Change{Path: path, Code: code})
		}
	}
	return st, nil
}

// Result is what a commit or push did.
type Result struct {
	OK     bool   `json:"ok"`
	Output string `json:"output,omitempty"`
	// Nothing means there was nothing to commit or to push.
	Nothing bool   `json:"nothing,omitempty"`
	Head    string `json:"head,omitempty"`
}

// CommitAll commits every change in dir with message.
func CommitAll(ctx context.Context, dir, message string) (Result, error) {
	message = strings.TrimSpace(message)
	if message == "" {
		return Result{}, errors.New("a commit needs a message")
	}
	if _, err := run(ctx, dir, "add", "-A"); err != nil {
		return Result{}, err
	}
	if _, err := run(ctx, dir, "diff", "--cached", "--quiet"); err == nil {
		return Result{OK: true, Nothing: true}, nil
	}
	out, err := run(ctx, dir, "commit", "-q", "-m", message)
	if err != nil {
		return Result{}, err
	}
	head, _ := run(ctx, dir, "rev-parse", "HEAD")
	return Result{OK: true, Output: out, Head: head}, nil
}

// Push publishes the run's branch on GitHub. The work directory must be on
// it: what is checked out elsewhere is not the run's work.
func Push(ctx context.Context, dir, want string) (Result, error) {
	branch, err := run(ctx, dir, "symbolic-ref", "--short", "-q", "HEAD")
	if err != nil || branch == "" {
		return Result{}, errors.New("the work directory is on no branch")
	}
	if want != "" && branch != want {
		return Result{}, fmt.Errorf("the work directory is on %s, not on the run's branch %s; ask the agent to switch back", branch, want)
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	cmd := gitCmd(ctx, dir, "push", "--porcelain", "-u", "origin", "HEAD:refs/heads/"+branch)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err = cmd.Run()
	text := strings.TrimSpace(out.String() + "\n" + errb.String())
	if err != nil {
		return Result{}, errors.New(lastLines(text, 6))
	}
	head, _ := run(ctx, dir, "rev-parse", "HEAD")
	return Result{OK: true, Output: lastLines(text, 6), Nothing: strings.Contains(out.String(), "[up to date]"), Head: head}, nil
}

// Saved is what Save kept of a branch's work before it is removed.
type Saved struct {
	// Commits counts the commits GitHub does not have, kept in Bundle;
	// Files the uncommitted files, kept in Patch.
	Commits int    `json:"commits"`
	Files   int    `json:"files"`
	Bundle  string `json:"bundle,omitempty"`
	Patch   string `json:"patch,omitempty"`
	Branch  string `json:"branch,omitempty"`
}

// The names Save writes in its directory.
const (
	BundleName = "work.bundle"
	PatchName  = "uncommitted.patch"
)

// Save keeps what of the work in dir exists nowhere else, in out: the
// commits not on GitHub as a bundle, and the uncommitted changes, new
// files too, as a patch. It only reads dir.
func Save(ctx context.Context, dir, base, out string) (Saved, error) {
	st, err := Read(ctx, dir, base)
	if err != nil || !st.Repo {
		return Saved{}, err
	}
	sv := Saved{Branch: st.Branch}
	if st.Head != "" && st.Unpushed > 0 && st.Branch != "" {
		// Leave out what GitHub has: the base, and the branch as last pushed.
		args := []string{"bundle", "create", filepath.Join(out, BundleName), "refs/heads/" + st.Branch}
		for _, ref := range []string{"refs/remotes/origin/" + base, "refs/remotes/origin/" + st.Branch} {
			if _, err := run(ctx, dir, "rev-parse", "-q", "--verify", ref); err == nil {
				args = append(args, "^"+ref)
			}
		}
		if _, err := run(ctx, dir, args...); err != nil {
			return sv, fmt.Errorf("bundle: %w", err)
		}
		sv.Commits, sv.Bundle = st.Unpushed, BundleName
	}
	if st.ChangeCount > 0 {
		var patch bytes.Buffer
		if st.Head != "" {
			out, err := run(ctx, dir, "diff", "--binary", "HEAD")
			if err != nil {
				return sv, fmt.Errorf("diff: %w", err)
			}
			patch.WriteString(out)
			if out != "" {
				patch.WriteString("\n")
			}
		}
		untracked, _ := run(ctx, dir, "ls-files", "-z", "--others", "--exclude-standard")
		for _, f := range strings.Split(untracked, "\x00") {
			if f == "" {
				continue
			}
			// --no-index exits 1 when there is a difference, which there is.
			cmd := gitCmd(ctx, dir, "diff", "--no-index", "--binary", "--", "/dev/null", f)
			var b bytes.Buffer
			cmd.Stdout = &b
			_ = cmd.Run()
			patch.Write(b.Bytes())
		}
		if patch.Len() > 0 {
			if err := os.WriteFile(filepath.Join(out, PatchName), patch.Bytes(), 0o644); err != nil {
				return sv, err
			}
			sv.Files, sv.Patch = st.ChangeCount, PatchName
		}
	}
	return sv, nil
}

// Main is "factory git <status BASE|commit MESSAGE|push BRANCH|save OUT BASE>" in
// a sandbox. It prints JSON.
func Main(ctx context.Context, args []string, stdout io.Writer) error {
	dir := os.Getenv("FACTORY_WORK")
	if dir == "" {
		dir = "/work"
	}
	if len(args) == 0 {
		return errors.New("git: want status, commit or push")
	}
	var v any
	var err error
	switch args[0] {
	case "status":
		base := ""
		if len(args) > 1 {
			base = args[1]
		}
		v, err = Read(ctx, dir, base)
	case "commit":
		if len(args) < 2 {
			return errors.New("git commit: missing message")
		}
		v, err = CommitAll(ctx, dir, args[1])
	case "push":
		want := ""
		if len(args) > 1 {
			want = args[1]
		}
		v, err = Push(ctx, dir, want)
	case "save":
		if len(args) < 2 {
			return errors.New("git save: missing directory")
		}
		base := ""
		if len(args) > 2 {
			base = args[2]
		}
		v, err = Save(ctx, dir, base, args[1])
	default:
		return fmt.Errorf("git: unknown %q", args[0])
	}
	if err != nil {
		return err
	}
	return json.NewEncoder(stdout).Encode(v)
}
