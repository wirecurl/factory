// What the profile page says about a profile beyond its settings: the runs
// it takes part in, who starts them, and short summaries of its longer
// fields, so that every row of the page stays one line.

import type { Profile, Run } from "./api.ts"
import { since } from "./since.ts"
import { bucket } from "./states.ts"

const week = 7 * 86400 * 1000

// runsOf are the runs a profile takes part in, the latest first: a worker
// profile the runs that started from it, an advisor the runs it reads along.
export function runsOf(p: Pick<Profile, "id" | "role">, runs: Run[]): Run[] {
  return runs
    .filter((r) => (p.role === "advisor" ? r.roles?.advisor === p.id : r.profile === p.id))
    .sort((a, b) => Date.parse(b.updated) - Date.parse(a.updated))
}

// switchable are the worker profiles a run may change to: those of its
// agent, since the agent's session goes on. A run whose profile is gone may
// take any.
export function switchable(profiles: Profile[], current?: string): Profile[] {
  const workers = profiles.filter((p) => p.role === "worker")
  const now = workers.find((p) => p.id === current)
  return now ? workers.filter((p) => p.agent === now.agent) : workers
}

// startedThisWeek are the runs started in the last seven days.
export function startedThisWeek(runs: Run[], now = Date.now()): Run[] {
  return runs.filter((r) => {
    const t = Date.parse(r.created)
    return !Number.isNaN(t) && now - t < week
  })
}

// workingNow are the runs at work right now, counted as the navigation
// counts them, so that both say the same number.
export function workingNow(runs: Run[]): Run[] {
  return runs.filter((r) => bucket(r) === "working")
}

export interface Owner {
  name: string
  runs: number
  // when the latest of their runs last moved
  last: string
}

// ownersOf are the people who started the runs, the busiest first.
export function ownersOf(runs: Run[]): Owner[] {
  const by = new Map<string, Owner>()
  for (const r of runs) {
    const name = r.owner || "someone"
    const o = by.get(name)
    if (!o) by.set(name, { name, runs: 1, last: r.updated })
    else {
      o.runs++
      if (Date.parse(r.updated) > Date.parse(o.last)) o.last = r.updated
    }
  }
  return [...by.values()].sort((a, b) => b.runs - a.runs || Date.parse(b.last) - Date.parse(a.last))
}

export function plural(n: number, one: string, many = `${one}s`): string {
  return `${n} ${n === 1 ? one : many}`
}

// usageLabel is the one short label beside the profile's name: what it is
// used for, or how many runs work with it now. Nothing when neither says
// anything.
export function usageLabel(p: Pick<Profile, "role" | "default">, now: number): string | undefined {
  if (p.role === "advisor") return p.default ? "Default advisor" : "Advisor"
  if (p.default) return "Default for new runs"
  if (now > 0) return `Used by ${plural(now, "run")} now`
  return undefined
}

// runsTabLabel names the tab of a profile's runs with a plain count: the
// runs of this week, or all of them when none is from this week.
export function runsTabLabel(all: number, thisWeek: number): string {
  if (thisWeek > 0) return `Runs · ${thisWeek} this week`
  if (all > 0) return `Runs · ${all}`
  return "Runs"
}

// lines are the rules of a text field, one per line, without blanks.
export function lines(text: string): string[] {
  return text.split("\n").map((l) => l.trim()).filter(Boolean)
}

// preview is the start of a longer text on one line.
export function preview(text: string | undefined, count = 2): string {
  return lines(text ?? "").slice(0, count).join(" ")
}

// rulesNote says what a list of rules holds, in one line: "Such as
// Bash(pnpm test:*) and 3 more".
export function rulesNote(rules: string[], none: string): string {
  if (rules.length === 0) return none
  if (rules.length === 1) return rules[0]
  return `${rules[0]} and ${rules.length - 1} more`
}

// ago says when something happened, for the history of a profile:
// "3 days ago", "yesterday", "just now".
export function ago(iso: string | undefined, now = Date.now()): string {
  const s = since(iso, now)
  if (!s || s === "just now" || s === "yesterday") return s
  return `${s} ago`
}
