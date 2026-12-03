// The runs of the second navigation, in groups. It lists every run a person
// can reach, not only the ones that need them: a run that just finished its
// turn stays one click away. See design/factory-ui-e/SPEC.md.

import type { Run } from "./api.ts"
import { bucket, viewState, type Bucket, type ViewState } from "./states.ts"

export type Scope = "mine" | "everyone"
export type GroupBy = "status" | "repository"

export interface RunGroup {
  id: string
  label: string
  runs: Run[]
  // how many runs the group has, listed or not
  total: number
  // runs of the group that are not listed, because resting and ended runs
  // are cut after a few
  more: number
  // what the state of the group means, said once beside its label
  hint?: string
}

// How many resting and ended runs are listed: by status over all of them,
// by repository per group. What needs the user or is working is always
// listed. The list scrolls, so the limit only keeps a server with hundreds
// of runs from drawing them all; the rest is on the Runs page.
export const recentLimit: Record<GroupBy, number> = { status: 40, repository: 8 }

const rank: Record<Bucket, number> = { "needs-you": 0, working: 1, resting: 2, ended: 2 }

function newestFirst(a: Run, b: Run): number {
  return b.updated.localeCompare(a.updated)
}

function active(run: Run): boolean {
  return rank[bucket(run)] < 2
}

// inScope keeps the runs of one person, or all of them. Names compare
// without case, as the server writes them the way they were typed.
export function inScope(runs: Run[], scope: Scope, owner: string): Run[] {
  const me = owner.trim().toLowerCase()
  if (scope === "everyone" || !me) return runs
  return runs.filter((r) => r.owner.trim().toLowerCase() === me)
}

// repoShort is a repository without its owner: "acme/shop" is "shop".
export function repoShort(name: string): string {
  const i = name.lastIndexOf("/")
  return i < 0 ? name : name.slice(i + 1)
}

function cut(id: string, label: string, runs: Run[], limit: number): RunGroup {
  const first = runs.filter(active)
  const rest = runs.filter((r) => !active(r))
  return { id, label, runs: [...first, ...rest.slice(0, limit)], total: runs.length, more: Math.max(0, rest.length - limit) }
}

// The groups by state, in the order the list shows them. A hint explains a
// state once for its group instead of on every row.
const stateGroups: { id: string; label: string; states: ViewState[]; hint?: string }[] = [
  { id: "needs-you", label: "Needs you", states: ["waiting"] },
  { id: "active", label: "Active", states: ["running", "starting", "queued"] },
  { id: "ready", label: "Ready", states: ["idle"] },
  { id: "stopped", label: "Stopped", states: ["failed", "interrupted"] },
  { id: "asleep", label: "Asleep", states: ["sleeping"], hint: "wake with a message" },
  { id: "expired", label: "Expired", states: ["expired"], hint: "read-only" },
]

// sidebarGroups sorts runs into the groups the second navigation shows. By
// status: one group per state of rest or work, what needs the user first,
// the newest run first in each. By repository: one group per repository,
// the one touched last first, with what needs the user on top of each.
// A page that is the only list of runs, as on a phone, lists them all.
export function sidebarGroups(runs: Run[], groupBy: GroupBy, limit = recentLimit[groupBy]): RunGroup[] {
  const sorted = runs.slice().sort(newestFirst)
  if (groupBy === "status") {
    // What needs the user or works is always listed; of the rest only so
    // many, counted across the groups in their order.
    let left = limit
    const groups: RunGroup[] = []
    for (const g of stateGroups) {
      const all = sorted.filter((r) => g.states.includes(viewState(r)))
      if (all.length === 0) continue
      const shown = all.every(active) ? all : all.slice(0, left)
      if (!all.every(active)) left -= shown.length
      groups.push({ id: g.id, label: g.label, hint: g.hint, runs: shown, total: all.length, more: all.length - shown.length })
    }
    return groups.filter((g) => g.runs.length > 0 || g.more > 0)
  }
  const byRepo = new Map<string, Run[]>()
  for (const r of sorted) {
    const key = r.repo?.name ?? ""
    const list = byRepo.get(key)
    if (list) list.push(r)
    else byRepo.set(key, [r])
  }
  const groups: RunGroup[] = []
  for (const [name, list] of byRepo) {
    if (!name) continue
    const ordered = list.slice().sort((a, b) => rank[bucket(a)] - rank[bucket(b)] || newestFirst(a, b))
    groups.push(cut(name, repoShort(name), ordered, limit))
  }
  const none = byRepo.get("")
  if (none) {
    const ordered = none.slice().sort((a, b) => rank[bucket(a)] - rank[bucket(b)] || newestFirst(a, b))
    groups.push(cut("", "No repository", ordered, limit))
  }
  return groups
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
