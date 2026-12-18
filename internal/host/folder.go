package host

import "context"

// The runs of a project on a host share its folder, a volume mounted at
// FolderMount, for what outlasts a run: notes, test data, downloads. It
// is per host; runs of the project on another host see another folder.
// It goes once its project is gone.

// LabelProject marks a project's folder with the project's id.
const LabelProject = "factory.project"

// FolderMount is where the project's folder is in the sandbox.
const FolderMount = "/project"

// FolderVolume is the name of a project's folder on a host.
func FolderVolume(project string) string {
	return sharedVolume("factory-project-", project)
}

// ensureFolder makes the project's folder when the host has none yet. It
// returns the volume's name.
func (m *Manager) ensureFolder(ctx context.Context, project, image, runtime string) (string, error) {
	name := FolderVolume(project)
	return name, m.ensureShared(ctx, name, LabelProject, project, image, runtime)
}
