// The runs of the sidebar, in their projects. Each project lists what
// needs the user and what works, then its newest few runs; the rest is on
// the project's page. See design/factory-ui-f/SPEC.md.

import type { Run } from "./api.ts"
import { bucket, viewState, type Bucket, type ViewState } from "./states.ts"

// noProject is the group of runs without a project, and of those whose
// project the person does not see; its page is /projects/none.
export const noProject = "none"

export interface ProjectRef {
  id: string
  name: string
}

export interface RunGroup {
  id: string
  label: string
  runs: Run[]
  // how many runs the group has, listed or not
  total: number
  // runs of the group that are not listed: resting and ended ones beyond
  // the newest few
  more: number
  // how many of its runs need the user
  waiting: number
}

const rank: Record<Bucket, number> = { "needs-you": 0, working: 1, resting: 2, ended: 2 }

function newestFirst(a: Run, b: Run): number {
  return b.updated.localeCompare(a.updated)
}

function active(run: Run): boolean {
  return rank[bucket(run)] < 2
}

// repoShort is a repository without its owner: "acme/shop" is "shop".
export function repoShort(name: string): string {
  const i = name.lastIndexOf("/")
  return i < 0 ? name : name.slice(i + 1)
}

function group(id: string, label: string, runs: Run[], limit: number): RunGroup {
  const sorted = runs.slice().sort(newestFirst)
  const first = sorted.filter(active).sort((a, b) => rank[bucket(a)] - rank[bucket(b)])
  const rest = sorted.filter((r) => !active(r))
  return {
    id,
    label,
    runs: [...first, ...rest.slice(0, limit)],
    total: runs.length,
    more: Math.max(0, rest.length - limit),
    waiting: runs.filter((r) => bucket(r) === "needs-you").length,
  }
}

// listedIn is the group a run is listed in: its project, or noProject for
// none and for a project the person does not see.
export function listedIn(run: Pick<Run, "project">, known: (project: string) => boolean): string {
  return run.project && known(run.project) ? run.project : noProject
}

// projectGroups sorts runs into the projects of the sidebar: the project
// touched last first, projects without runs after them by name, and No
// project last, when it has runs. limit is how many resting runs each
// lists besides the active ones.
export function projectGroups(projects: ProjectRef[], runs: Run[], limit = 3): RunGroup[] {
  const known = new Set(projects.map((p) => p.id))
  const byProject = new Map<string, Run[]>()
  for (const r of runs) {
    const key = listedIn(r, (id) => known.has(id))
    byProject.set(key, [...(byProject.get(key) ?? []), r])
  }
  const latest = (id: string) => (byProject.get(id) ?? []).reduce((at, r) => (r.updated > at ? r.updated : at), "")
  const ordered = projects.slice().sort((a, b) => latest(b.id).localeCompare(latest(a.id)) || a.name.localeCompare(b.name))
  const groups = ordered.map((p) => group(p.id, p.name, byProject.get(p.id) ?? [], limit))
  const none = byProject.get(noProject)
  if (none) groups.push(group(noProject, "No project", none, limit))
  return groups
}

// needsYou are the runs that wait for the user, the newest first.
export function needsYou(runs: Run[]): Run[] {
  return runs.filter((r) => bucket(r) === "needs-you").sort(newestFirst)
}

// runNote is the second line of a run in the list: what the list can say
// about it beyond its title. The state is named where the group does not
// say it already; then the repository and the pull request.
export function runNote(run: Run): string {
  const state = viewState(run)
  const word: Partial<Record<ViewState, string>> = {
    starting: "Starting the sandbox",
    queued: "Waiting for room",
    failed: "Failed",
    interrupted: "Interrupted",
  }
  const pr = run.repo?.pullRequest
  return [
    state === "expired" ? run.expiredWhy : word[state],
    run.repo && repoShort(run.repo.name),
    pr && `#${pr.number}`,
  ].filter(Boolean).join(" · ")
}
