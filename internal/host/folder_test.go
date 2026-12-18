package host

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestFolderVolumeNames(t *testing.T) {
	a := FolderVolume("p_1a2b")
	if !strings.HasPrefix(a, "factory-project-p-1a2b-") || FolderVolume("p_1a2c") == a {
		t.Fatalf("names %q and %q", a, FolderVolume("p_1a2c"))
	}
	if n := FolderVolume("../x y"); strings.ContainsAny(n, "./ ") {
		t.Fatalf("an odd id gives the volume name %q", n)
	}
}

func mounts(args []string) []string {
	var out []string
	for i, a := range args {
		if a == "-v" {
			out = append(out, args[i+1])
		}
	}
	return out
}

func TestAProjectsRunsShareItsFolderFromTheNextSandbox(t *testing.T) {
	m, f := newTestManager(t, awake(DefaultSettings()))
	project := "p_shop"
	o := newRun("ada")
	o.Folder = &project
	run, _ := prompt(t, m, o, "hello")

	name := FolderVolume(project)
	f.mu.Lock()
	vol, made := f.volumes[name]
	first := mounts(f.spawned[0])
	chowned := slices.ContainsFunc(f.inspected, func(s string) bool { return strings.Contains(s, name+":/shared") && strings.Contains(s, "chown") })
	f.mu.Unlock()
	if !made || vol.Labels[LabelProject] != project || vol.Labels[LabelManaged] != "true" || !chowned {
		t.Fatalf("volume made %v with labels %v, handed to the sandbox's user %v", made, vol.Labels, chowned)
	}
	if !slices.Contains(first, name+":"+FolderMount) {
		t.Fatalf("the sandbox does not get the folder: %v", first)
	}

	// A run moved out of the project keeps the folder until its sandbox ends.
	none := ""
	again := TurnOptions{RunID: run.ID, Folder: &none}
	if _, err := prompt(t, m, again, "and now?"); err != nil {
		t.Fatal(err)
	}
	m.Stop(run.ID, "test")
	m.Wait(run.ID)
	if _, err := prompt(t, m, TurnOptions{RunID: run.ID}, "still there?"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	n, last := len(f.spawned), mounts(f.spawned[len(f.spawned)-1])
	f.mu.Unlock()
	if n != 2 || slices.Contains(last, name+":"+FolderMount) {
		t.Fatalf("%d sandboxes, the last with %v", n, last)
	}
}

func TestARunWithoutProjectHasNoFolder(t *testing.T) {
	m, f := newTestManager(t, awake(DefaultSettings()))
	if _, err := prompt(t, m, newRun("ada"), "hello"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if got := mounts(f.spawned[0]); slices.ContainsFunc(got, func(v string) bool { return strings.HasSuffix(v, ":"+FolderMount) }) {
		t.Fatalf("mounts %v", got)
	}
}

func TestGCRemovesTheFoldersOfGoneProjectsOnly(t *testing.T) {
	m, f := newTestManager(t, DefaultSettings())
	old := time.Now().Add(-48 * time.Hour)
	folder := func(project, hostID string, created time.Time) string {
		name := FolderVolume(project)
		labels := map[string]string{LabelManaged: "true", LabelProject: project}
		if hostID != "" {
			labels[LabelHost] = hostID
		}
		f.volumes[name] = volume{Name: name, CreatedAt: created, Labels: labels}
		return name
	}
	kept, gone, young, others := folder("p_kept", "h1", old), folder("p_gone", "h1", old), folder("p_young", "h1", time.Now()), folder("p_other", "h2", old)

	// Cleanup that does not know the projects leaves every folder.
	if _, err := GC(t.Context(), m.Store, GCOptions{Grace: time.Hour, HostID: "h1"}); err != nil {
		t.Fatal(err)
	}
	if f.wasRemoved("volume:" + gone) {
		t.Fatal("a folder went although cleanup did not know the projects")
	}

	o := GCOptions{Grace: time.Hour, HostID: "h1", Projects: map[string]bool{"p_kept": true}}
	if _, err := GC(t.Context(), m.Store, o); err != nil {
		t.Fatal(err)
	}
	if !f.wasRemoved("volume:" + gone) {
		t.Error("the folder of a gone project stayed")
	}
	for _, n := range []string{kept, young, others} {
		if f.wasRemoved("volume:" + n) {
			t.Errorf("%s was removed", n)
		}
	}
}
