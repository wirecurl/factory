package inspect

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTreeSkipsHeavyDirectoriesAndDoesNotFollowLinks(t *testing.T) {
	root := t.TempDir()
	write(t, root, "src/main.go", "package main\n")
	write(t, root, "node_modules/x/index.js", "x")
	write(t, root, ".git/HEAD", "ref")
	if err := os.Symlink("/etc", filepath.Join(root, "etc")); err != nil {
		t.Fatal(err)
	}
	tree, err := ListTree(root)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Entry{}
	for _, e := range tree.Entries {
		got[e.Path] = e
	}
	if e := got["src/main.go"]; e.Size != 13 || e.Dir {
		t.Errorf("src/main.go = %+v", e)
	}
	if !got["node_modules"].Skipped || !got[".git"].Skipped {
		t.Errorf("heavy directories not marked: %+v %+v", got["node_modules"], got[".git"])
	}
	if _, ok := got["node_modules/x/index.js"]; ok {
		t.Error("descended into node_modules")
	}
	if e := got["etc"]; !e.Link {
		t.Errorf("symlink = %+v", e)
	}
	for p := range got {
		if strings.HasPrefix(p, "etc/") {
			t.Fatalf("followed a symlink out of the work tree: %s", p)
		}
	}
}

func TestReadFileStaysInsideTheWorkTree(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	write(t, outside, "secret", "token")
	write(t, root, "a.txt", "hello\n")
	if err := os.Symlink(filepath.Join(outside, "secret"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	f, err := ReadFile(root, "a.txt")
	if err != nil || f.Text != "hello\n" || f.Size != 6 {
		t.Fatalf("a.txt = %+v, %v", f, err)
	}
	if f, err := ReadFile(root, "../../a.txt"); err != nil || f.Path != "a.txt" {
		t.Errorf("dot-dot is not cleaned to the root: %+v %v", f, err)
	}
	if _, err := ReadFile(root, "link"); err != ErrOutside {
		t.Errorf("link out of the tree = %v, want ErrOutside", err)
	}
	write(t, root, "bin", "a\x00b")
	if f, err := ReadFile(root, "bin"); err != nil || !f.Binary || f.Text != "" {
		t.Errorf("binary = %+v, %v", f, err)
	}
	big := strings.Repeat("ä", MaxFileBytes) // two bytes each, so the cut splits one
	write(t, root, "big", big)
	if f, err := ReadFile(root, "big"); err != nil || !f.Truncated || f.Binary || len(f.Text) != MaxFileBytes {
		t.Errorf("big = truncated %v binary %v len %d, %v", f.Truncated, f.Binary, len(f.Text), err)
	}
}

func TestDiffAgainstTheBaseline(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root, home := t.TempDir(), t.TempDir()
	base := Baseline(home)
	if _, err := DiffBaseline(root, base); err != ErrNoBaseline {
		t.Fatalf("diff without baseline = %v", err)
	}
	write(t, root, "keep.txt", "same\n")
	write(t, root, "change.txt", "one\ntwo\n")
	write(t, root, "gone.txt", "bye\n")
	write(t, root, "old-name.txt", "a fairly long line so that git sees a rename\nand another one\n")
	write(t, root, "node_modules/dep/index.js", "ignored\n")
	took, err := EnsureBaseline(root, base)
	if err != nil || !took {
		t.Fatalf("baseline: %v %v", took, err)
	}
	if took, err := EnsureBaseline(root, base); err != nil || took {
		t.Fatalf("a second baseline was taken: %v %v", took, err)
	}

	empty, err := DiffBaseline(root, base)
	if err != nil || len(empty.Files) != 0 || empty.Patch != "" {
		t.Fatalf("diff right after the baseline = %+v, %v", empty, err)
	}

	write(t, root, "change.txt", "one\nthree\n")
	write(t, root, "new.txt", "hi\n")
	write(t, root, "node_modules/dep/index.js", "changed\n")
	_ = os.Remove(filepath.Join(root, "gone.txt"))
	_ = os.Rename(filepath.Join(root, "old-name.txt"), filepath.Join(root, "new-name.txt"))
	before := snapshot(t, base)

	d, err := DiffBaseline(root, base)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]FileStat{}
	for _, f := range d.Files {
		got[f.Path] = f
	}
	if f := got["change.txt"]; f.Status != "modified" || f.Additions != 1 || f.Deletions != 1 {
		t.Errorf("change.txt = %+v", f)
	}
	if f := got["new.txt"]; f.Status != "added" || f.Additions != 1 {
		t.Errorf("new.txt = %+v", f)
	}
	if f := got["gone.txt"]; f.Status != "deleted" || f.Deletions != 1 {
		t.Errorf("gone.txt = %+v", f)
	}
	if f := got["new-name.txt"]; f.Status != "renamed" || f.OldPath != "old-name.txt" {
		t.Errorf("rename = %+v", f)
	}
	if len(d.Files) != 4 {
		t.Errorf("files = %+v", d.Files)
	}
	if !strings.Contains(d.Patch, "-two\n+three\n") || strings.Contains(d.Patch, "node_modules") {
		t.Errorf("patch:\n%s", d.Patch)
	}
	if after := snapshot(t, base); after != before {
		t.Errorf("the diff wrote into the baseline:\nbefore\n%s\nafter\n%s", before, after)
	}
}

// snapshot lists every file below dir with its size. Git may touch the
// time of an object it finds in the baseline, which changes no content.
func snapshot(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	_ = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err == nil {
			b.WriteString(fmt.Sprintf("%s %d\n", p, info.Size()))
		}
		return nil
	})
	return b.String()
}
