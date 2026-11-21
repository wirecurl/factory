package repo

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseTakesNamesAndAddresses(t *testing.T) {
	for in, want := range map[string]string{
		"acme/shop":                          "acme/shop",
		" https://github.com/acme/shop.git ": "acme/shop",
		"https://github.com/acme/shop/":      "acme/shop",
		"git@github.com:acme/shop.git":       "acme/shop",
		"github.com/acme/my.repo":            "acme/my.repo",
	} {
		if got, err := Parse(in); err != nil || got != want {
			t.Errorf("Parse(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "acme", "acme/shop/extra", "https://gitlab.com/a/b", "-x/y", "a/..", "a b/c"} {
		if got, err := Parse(in); err == nil {
			t.Errorf("Parse(%q) = %q; want an error", in, got)
		}
	}
}

func TestValidBranch(t *testing.T) {
	for _, b := range []string{"main", "factory/a1b2c3", "feature/x-1.2", "release+1"} {
		if !ValidBranch(b) {
			t.Errorf("%q should be valid", b)
		}
	}
	for _, b := range []string{"", "-x", "a..b", "a/", "/a", "a.lock", "a b", "a~1", "HEAD", "a//b", "x@{1}"} {
		if ValidBranch(b) {
			t.Errorf("%q should not be valid", b)
		}
	}
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@x", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@x")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// origin makes a bare repository with one commit on main.
func origin(t *testing.T) string {
	t.Helper()
	bare := filepath.Join(t.TempDir(), "origin.git")
	git(t, t.TempDir(), "init", "-q", "--bare", "-b", "main", bare)
	seed := t.TempDir()
	git(t, seed, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(seed, "README.md"), []byte("hello\n"), 0o644)
	git(t, seed, "add", ".")
	git(t, seed, "commit", "-q", "-m", "first")
	git(t, seed, "push", "-q", bare, "main")
	return bare
}

func TestCloneWorkAndPush(t *testing.T) {
	t.Setenv("GIT_AUTHOR_NAME", "Agent")
	t.Setenv("GIT_AUTHOR_EMAIL", "agent@x")
	t.Setenv("GIT_COMMITTER_NAME", "Agent")
	t.Setenv("GIT_COMMITTER_EMAIL", "agent@x")
	ctx := context.Background()
	bare := origin(t)
	work := t.TempDir()

	c, err := Clone(ctx, work, Spec{URL: bare, Branch: "factory/r1"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if !c.Fresh || c.Base != "main" || c.Branch != "factory/r1" || len(c.Commit) != 40 {
		t.Fatalf("clone: %+v", c)
	}
	// Later sandboxes find it there.
	if again, err := Clone(ctx, work, Spec{URL: bare, Base: "main", Branch: "factory/r1"}, io.Discard); err != nil || again.Fresh {
		t.Fatalf("second clone: %+v %v", again, err)
	}
	// A directory with files of its own is not cloned into.
	other := t.TempDir()
	os.WriteFile(filepath.Join(other, "x"), nil, 0o644)
	if _, err := Clone(ctx, other, Spec{URL: bare, Branch: "b"}, io.Discard); err == nil {
		t.Fatal("cloned into a directory with files")
	}

	st, err := Read(ctx, work, "main")
	if err != nil || !st.Repo || st.Branch != "factory/r1" || st.Ahead != 0 || st.Pushed || st.ChangeCount != 0 {
		t.Fatalf("fresh status: %+v %v", st, err)
	}
	os.WriteFile(filepath.Join(work, "README.md"), []byte("hello again\n"), 0o644)
	os.WriteFile(filepath.Join(work, "new.txt"), []byte("new\n"), 0o644)
	st, _ = Read(ctx, work, "main")
	if st.ChangeCount != 2 || len(st.Changes) != 2 {
		t.Fatalf("changed status: %+v", st)
	}
	for _, c := range st.Changes {
		if (c.Path == "README.md" && c.Code != " M") || (c.Path == "new.txt" && c.Code != "??") || (c.Path != "README.md" && c.Path != "new.txt") {
			t.Fatalf("changes: %+v", st.Changes)
		}
	}
	if _, err := CommitAll(ctx, work, " "); err == nil {
		t.Fatal("committed without a message")
	}
	res, err := CommitAll(ctx, work, "Say hello again")
	if err != nil || !res.OK || res.Nothing || res.Head == "" {
		t.Fatalf("commit: %+v %v", res, err)
	}
	if res, _ := CommitAll(ctx, work, "again"); !res.Nothing {
		t.Fatalf("second commit with nothing to commit: %+v", res)
	}
	st, _ = Read(ctx, work, "main")
	if st.Ahead != 1 || st.Unpushed != 1 || st.Pushed || len(st.Commits) != 1 || st.Commits[0].Subject != "Say hello again" || st.Commits[0].Author != "Agent" {
		t.Fatalf("after commit: %+v", st)
	}
	if _, err := Push(ctx, work, "main"); err == nil || !strings.Contains(err.Error(), "not on the run's branch") {
		t.Fatalf("push of another branch: %v", err)
	}
	if res, err := Push(ctx, work, "factory/r1"); err != nil || !res.OK {
		t.Fatalf("push: %+v %v", res, err)
	}
	if got := git(t, bare, "log", "--format=%s", "-n1", "factory/r1"); got != "Say hello again" {
		t.Fatalf("origin has %q on the branch", got)
	}
	st, _ = Read(ctx, work, "main")
	if !st.Pushed || st.Unpushed != 0 || st.Ahead != 1 {
		t.Fatalf("after push: %+v", st)
	}
	// "git push" on its own publishes the branch too.
	os.WriteFile(filepath.Join(work, "more.txt"), []byte("more\n"), 0o644)
	CommitAll(ctx, work, "More")
	git(t, work, "push", "-q")
	if got := git(t, bare, "log", "--format=%s", "-n1", "factory/r1"); got != "More" {
		t.Fatalf("plain git push: origin has %q", got)
	}
}

func TestReadOutsideARepository(t *testing.T) {
	st, err := Read(context.Background(), t.TempDir(), "main")
	if err != nil || st.Repo {
		t.Fatalf("%+v %v", st, err)
	}
}

func TestSaveKeepsWhatIsNotOnGitHub(t *testing.T) {
	t.Setenv("GIT_AUTHOR_NAME", "Agent")
	t.Setenv("GIT_AUTHOR_EMAIL", "agent@x")
	t.Setenv("GIT_COMMITTER_NAME", "Agent")
	t.Setenv("GIT_COMMITTER_EMAIL", "agent@x")
	ctx := context.Background()
	bare := origin(t)
	work := t.TempDir()
	if _, err := Clone(ctx, work, Spec{URL: bare, Branch: "factory/r2"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	if sv, err := Save(ctx, work, "main", out); err != nil || sv.Commits != 0 || sv.Files != 0 {
		t.Fatalf("nothing to save: %+v %v", sv, err)
	}
	os.WriteFile(filepath.Join(work, "a.txt"), []byte("a\n"), 0o644)
	CommitAll(ctx, work, "Add a")
	os.WriteFile(filepath.Join(work, "README.md"), []byte("changed\n"), 0o644)
	os.WriteFile(filepath.Join(work, "new.txt"), []byte("new\n"), 0o644)
	sv, err := Save(ctx, work, "main", out)
	if err != nil || sv.Commits != 1 || sv.Files != 2 || sv.Bundle != BundleName || sv.Patch != PatchName {
		t.Fatalf("save: %+v %v", sv, err)
	}
	// The bundle and the patch bring the work back in a fresh clone.
	again := t.TempDir()
	git(t, again, "clone", "-q", bare, ".")
	git(t, again, "fetch", "-q", filepath.Join(out, BundleName), "factory/r2:factory/r2")
	git(t, again, "checkout", "-q", "factory/r2")
	git(t, again, "apply", filepath.Join(out, PatchName))
	for name, want := range map[string]string{"a.txt": "a\n", "README.md": "changed\n", "new.txt": "new\n"} {
		if b, _ := os.ReadFile(filepath.Join(again, name)); string(b) != want {
			t.Errorf("%s: %q", name, b)
		}
	}
}

func TestCloneAnEmptyRepository(t *testing.T) {
	bare := filepath.Join(t.TempDir(), "empty.git")
	git(t, t.TempDir(), "init", "-q", "--bare", "-b", "main", bare)
	work := t.TempDir()
	c, err := Clone(context.Background(), work, Spec{URL: bare, Base: "main", Branch: "factory/r3"}, io.Discard)
	if err != nil || c.Branch != "factory/r3" || c.Commit != "" {
		t.Fatalf("%+v %v", c, err)
	}
}
