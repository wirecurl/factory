// What a run is linked with, as its page shows it: grouped by the thing,
// with every way it is linked in a few words.

import type { LinkRef, RunLink } from "./api.ts"

// One thing the run is linked with, and every way it is.
export interface Linked {
  key: string
  ref: LinkRef
  hows: RunLink[]
}

// groupLinks puts the links of one thing together: an issue the run came
// from and names is one line. Issues come first, then runs.
export function groupLinks(links: RunLink[]): { issues: Linked[]; runs: Linked[] } {
  const by = new Map<string, Linked>()
  for (const l of links) {
    const key = l.ref.kind === "run" ? `run:${l.ref.run}` : `issue:${l.ref.repo}#${l.ref.number}`
    const g = by.get(key) ?? { key, ref: l.ref, hows: [] }
    g.hows.push(l)
    by.set(key, g)
  }
  const all = [...by.values()]
  return { issues: all.filter((g) => g.ref.kind === "issue"), runs: all.filter((g) => g.ref.kind === "run") }
}

// howWords says in a few words how a thing is linked with the run.
export function howWords(g: Linked, repo?: string): string {
  const words = g.hows.map((l) => {
    switch (l.how) {
      case "source":
        return "this run came from it"
      case "pull":
        return "this run's pull request"
      case "mentions":
        return "named here"
      case "mentioned":
        return "names this run"
      case "shares":
        return l.via ? `also on ${l.via.repo === repo ? "" : l.via.repo}#${l.via.number}` : "on the same issue"
    }
  })
  return [...new Set(words)].join(", ")
}
