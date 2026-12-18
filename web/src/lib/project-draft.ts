// A project's settings as a form edits them, and what saving them changes.

import type { Project, ProjectChange, Visibility } from "./api.ts"

export const visibilityNames: Record<Visibility, string> = {
  private: "Private to who starts them",
  project: "Shared with everyone in the project",
}

// The choices that leave a default to the server; a select has no empty
// value.
export const serverDefault = "default"
export const anyMachine = "auto"

export interface Draft {
  name: string
  repo: { repo: string; base: string }
  instructions: string
  profile: string
  host: string
  runVisibility: Visibility
  members: string[]
}

export function draftOf(p: Project): Draft {
  return {
    name: p.name,
    repo: { repo: p.repo?.name ?? "", base: p.repo?.base ?? "" },
    instructions: p.instructions ?? "",
    profile: p.defaults.profile || serverDefault,
    host: p.defaults.host || anyMachine,
    runVisibility: p.runVisibility,
    members: p.members,
  }
}

// changeOf is what a draft changes of a project, and nothing else: a field
// sent unchanged could undo what someone else saved meanwhile.
export function changeOf(p: Project, d: Draft): ProjectChange {
  const was = draftOf(p)
  const change: ProjectChange = {}
  if (d.name !== was.name) change.name = d.name
  if (d.repo.repo !== was.repo.repo || d.repo.base !== was.repo.base) {
    change.repo = d.repo.repo
    change.base = d.repo.repo ? d.repo.base : ""
  }
  if (d.instructions !== was.instructions) change.instructions = d.instructions
  if (d.profile !== was.profile || d.host !== was.host) {
    change.defaults = { profile: d.profile === serverDefault ? "" : d.profile, host: d.host === anyMachine ? "" : d.host }
  }
  if (d.runVisibility !== was.runVisibility) change.runVisibility = d.runVisibility
  if (d.members.join() !== was.members.join()) change.members = d.members
  return change
}
