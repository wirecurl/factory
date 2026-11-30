// The work of a turn in one line. Between two things the agent says it
// often makes a dozen tool calls; the conversation shows them as one line
// that opens: "Worked for 3m 40s · read 6 files · edited 2 · ran 2 commands".

// A step is what the summary needs to know of a tool call, a thought or a
// request of the conversation.
export interface Step {
  kind: "tool" | "thought" | "permission" | "question"
  // tool: what kind of call it is, as the agent reports it. A call that was
  // cut off has the status "interrupted" and no longer counts as running.
  tool?: { kind?: string; status?: string; diffs?: { path: string }[]; command?: boolean }
  // thought: whether it has ended
  done?: boolean
  started?: string
  last?: string
  time?: string
}

export interface Summary {
  // true while a step of the group is still going
  running: boolean
  // how long the group took, from its first step to its last
  ms: number
  // what was done, most telling first: "read 6 files", "edited 2"
  parts: string[]
  failed: number
}

function plural(n: number, one: string, many = `${one}s`): string {
  return `${n} ${n === 1 ? one : many}`
}

type Sort = "read" | "edit" | "run" | "search" | "fetch" | "other"

function sortOf(step: Step): Sort {
  const t = step.tool
  if (!t) return "other"
  if (t.kind === "execute" || t.command) return "run"
  if (t.kind === "edit" || t.kind === "delete" || t.kind === "move" || t.diffs?.length) return "edit"
  if (t.kind === "read") return "read"
  if (t.kind === "search") return "search"
  if (t.kind === "fetch") return "fetch"
  return "other"
}

function span(steps: Step[]): number {
  let from = Infinity
  let to = -Infinity
  for (const s of steps) {
    for (const iso of [s.started, s.last, s.time]) {
      if (!iso) continue
      const t = Date.parse(iso)
      if (Number.isNaN(t)) continue
      from = Math.min(from, t)
      to = Math.max(to, t)
    }
  }
  return to >= from ? to - from : 0
}

// summarize counts the steps of a group by what they did.
export function summarize(steps: Step[]): Summary {
  const n: Record<Sort, number> = { read: 0, edit: 0, run: 0, search: 0, fetch: 0, other: 0 }
  const edited = new Set<string>()
  let failed = 0
  let running = false
  let asked = 0
  for (const s of steps) {
    if (s.kind === "thought") {
      if (s.done === false) running = true
      continue
    }
    if (s.kind !== "tool") {
      asked++
      continue
    }
    const status = s.tool?.status
    if (status === "failed") failed++
    else if (status !== "completed" && status !== "interrupted") running = true
    const sort = sortOf(s)
    if (sort === "edit" && s.tool?.diffs?.length) {
      for (const d of s.tool.diffs) edited.add(d.path)
      continue
    }
    n[sort]++
  }
  const edits = edited.size + n.edit
  const parts = [
    n.read > 0 && `read ${plural(n.read, "file")}`,
    edits > 0 && `edited ${plural(edits, "file")}`,
    n.run > 0 && `ran ${plural(n.run, "command")}`,
    n.search > 0 && `searched ${plural(n.search, "time")}`,
    n.fetch > 0 && `fetched ${plural(n.fetch, "page")}`,
    n.other > 0 && `${plural(n.other, "other step")}`,
    asked > 0 && `asked ${plural(asked, "time")}`,
  ].filter((p): p is string => !!p)
  return { running, ms: span(steps), parts, failed }
}
