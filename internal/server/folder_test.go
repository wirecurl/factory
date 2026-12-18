package server

import (
	"context"
	"os/exec"
	"testing"

	"factory/internal/host"
)

func TestCleanupRemovesTheFoldersOfGoneProjectsOnEveryHost(t *testing.T) {
	e := newEnv(t)
	project := "p_gone_" + host.NewRunID()
	name := host.FolderVolume(project)
	if out, err := exec.Command("docker", "volume", "create", "--label", host.LabelManaged+"=true", "--label", host.LabelProject+"="+project, name).CombinedOutput(); err != nil {
		t.Fatalf("docker volume create: %v: %s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "volume", "rm", "-f", name).Run() })

	removes := func(projects []string) bool {
		actions, err := e.fleet.GC(context.Background(), true, projects)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range actions {
			if a.Kind == "volume" && a.Name == name && a.Do == "remove" {
				return true
			}
		}
		return false
	}
	if removes(nil) {
		t.Fatal("cleanup that does not know the projects removes a folder")
	}
	if removes([]string{project}) {
		t.Fatal("cleanup removes the folder of a project that exists")
	}
	if !removes([]string{}) {
		t.Fatal("cleanup keeps the folder of a gone project")
	}
}
