// Turns a run's event log into what the chat shows. The log is the only
// source: replaying it from the start always gives the same view.

import type {
  AgentCommand,
  Attachment,
  ConfigOption,
  FactoryEvent,
  Permission,
  Port,
  Question,
  Resolved,
  Tool,
} from "./api"

export interface PlanEntry {
  content: string
  priority?: string
  status: "pending" | "in_progress" | "completed"
}

export type Item =
  | {
      kind: "user"
      key: string
      text: string
      images?: Attachment[]
      owner?: string
      turn?: number
      time: string
      joined?: boolean
    }
  | { kind: "assistant"; key: string; text: string }
  | { kind: "thought"; key: string; text: string; done: boolean }
  | { kind: "tool"; key: string; tool: Tool }
  | { kind: "plan"; key: string; entries: PlanEntry[] }
  | { kind: "permission"; key: string; request: Permission; resolved?: Resolved }
  | { kind: "question"; key: string; request: Question; resolved?: Resolved }
  | { kind: "notice"; key: string; text: string; tone: "info" | "warn" | "error"; time: string }

export interface Limits {
  status?: string
  rateLimitType?: string
  resetsAt?: number
  unifiedWindows?: Record<string, { utilization?: number; resetsAt?: number; status?: string }>
}

export interface RunView {
  items: Item[]
  lastSeq: number
  title?: string
  agent?: { name: string; version: string }
  options: ConfigOption[]
  commands: AgentCommand[]
  usage?: { used: number; size: number; cost?: { amount: number; currency: string } }
  limits?: Limits
  openTurns: number[]
  openRequests: string[]
  awake: boolean
  // ports something listens on in the live sandbox, with their public address
  ports: Port[]
  steering: boolean
  completedTurns: number
  configError?: string
}

export const emptyView: RunView = {
  items: [],
  lastSeq: -1,
  options: [],
  commands: [],
  openTurns: [],
  openRequests: [],
  awake: false,
  ports: [],
  steering: false,
  completedTurns: 0,
}

function replaceAt<T>(list: T[], i: number, item: T): T[] {
  const next = list.slice()
  next[i] = item
  return next
}

function mergeTool(old: Tool, update: Tool): Tool {
  return {
    ...old,
    ...Object.fromEntries(Object.entries(update).filter(([, v]) => v !== undefined && v !== "")),
    diffs: update.diffs ?? old.diffs,
    output: update.output ?? old.output,
  }
}

// apply folds a batch of events into the view.
export function apply(view: RunView, events: FactoryEvent[]): RunView {
  let v = view
  for (const e of events) {
    if (e.seq <= v.lastSeq) continue
    v = step(v, e)
    v.lastSeq = e.seq
  }
  return v
}

function step(prev: RunView, e: FactoryEvent): RunView {
  const v: RunView = { ...prev }
  const d: any = e.data ?? {}
  const last = v.items[v.items.length - 1]
  const key = `e${e.seq}`
  const push = (item: Item) => {
    // A thought ends when anything else arrives.
    const items = v.items.slice()
    const tail = items[items.length - 1]
    if (tail?.kind === "thought" && !tail.done && item.kind !== "thought") {
      items[items.length - 1] = { ...tail, done: true }
    }
    items.push(item)
    v.items = items
  }
  const notice = (text: string, tone: "info" | "warn" | "error" = "info") =>
    push({ kind: "notice", key, text, tone, time: e.time })

  switch (e.type) {
    case "sandbox.started":
      v.awake = true
      v.ports = []
      notice(d.resumed ? "Sandbox woke up on the run's work state" : "Sandbox started")
      break
    case "sandbox.stopped":
      v.awake = false
      v.ports = []
      v.openTurns = []
      v.openRequests = []
      notice(`Sandbox went to sleep: ${d.reason ?? "stopped"}`)
      break
    case "session.started":
      v.agent = d.agent
      v.steering = !!d.steering
      break
    case "turn.started":
      v.openTurns = [...v.openTurns, d.turn]
      break
    case "user.message":
      push({
        kind: "user",
        key,
        text: d.text ?? "",
        images: d.images,
        owner: d.owner,
        turn: d.turn,
        time: e.time,
        joined: v.openTurns.length > 1,
      })
      break
    case "agent.message.delta":
      if (last?.kind === "assistant") {
        v.items = replaceAt(v.items, v.items.length - 1, { ...last, text: last.text + (d.text ?? "") })
      } else {
        push({ kind: "assistant", key, text: d.text ?? "" })
      }
      break
    case "agent.thought.delta":
      if (last?.kind === "thought" && !last.done) {
        v.items = replaceAt(v.items, v.items.length - 1, { ...last, text: last.text + (d.text ?? "") })
      } else {
        push({ kind: "thought", key, text: d.text ?? "", done: false })
      }
      break
    case "tool.started":
    case "tool.updated": {
      const tool = d as Tool
      const i = v.items.findIndex((it) => it.kind === "tool" && it.tool.id === tool.id)
      if (i >= 0) {
        const it = v.items[i] as Extract<Item, { kind: "tool" }>
        v.items = replaceAt(v.items, i, { ...it, tool: mergeTool(it.tool, tool) })
      } else {
        push({ kind: "tool", key, tool })
      }
      break
    }
    case "agent.plan": {
      // The plan of the current exchange is updated in place; a plan after
      // the next message starts anew.
      let i = -1
      for (let j = v.items.length - 1; j >= 0; j--) {
        if (v.items[j].kind === "plan") {
          i = j
          break
        }
        if (v.items[j].kind === "user") break
      }
      const entries = (d.entries ?? []) as PlanEntry[]
      if (i >= 0) v.items = replaceAt(v.items, i, { ...(v.items[i] as any), entries })
      else push({ kind: "plan", key, entries })
      break
    }
    case "permission.requested":
      v.openRequests = [...v.openRequests, d.id]
      push({ kind: "permission", key, request: d as Permission })
      break
    case "question.requested":
      v.openRequests = [...v.openRequests, d.id]
      push({ kind: "question", key, request: d as Question })
      break
    case "request.resolved": {
      const r = d as Resolved
      v.openRequests = v.openRequests.filter((id) => id !== r.id)
      // Request ids restart with each sandbox, so look for the latest one.
      for (let j = v.items.length - 1; j >= 0; j--) {
        const it = v.items[j]
        if ((it.kind === "permission" || it.kind === "question") && it.request.id === r.id && !it.resolved) {
          v.items = replaceAt(v.items, j, { ...it, resolved: r })
          break
        }
      }
      break
    }
    case "session.info":
      if (d.title) v.title = d.title
      break
    case "session.config":
      v.options = d.options ?? []
      v.configError = undefined
      break
    case "config.failed":
      v.configError = `Could not set ${d.id} to ${d.value}: ${d.message}`
      notice(v.configError, "warn")
      break
    case "preview.ports":
      v.ports = d.ports ?? []
      break
    case "agent.commands":
      v.commands = d.commands ?? []
      break
    case "usage":
      v.usage = d
      break
    case "limits":
      v.limits = d
      break
    case "turn.completed":
      v.openTurns = v.openTurns.filter((t) => t !== d.turn)
      v.completedTurns++
      if (d.stopReason === "cancelled") notice("Stopped", "warn")
      else if (d.stopReason && d.stopReason !== "end_turn") notice(`Turn ended: ${d.stopReason}`, "warn")
      break
    case "turn.failed":
      v.openTurns = v.openTurns.filter((t) => t !== d.turn)
      v.completedTurns++
      notice(d.message ?? "Turn failed", "error")
      break
  }
  // An open thought is closed by the end of a turn as well.
  if (v.openTurns.length === 0) {
    const tail = v.items[v.items.length - 1]
    if (tail?.kind === "thought" && !tail.done) v.items = replaceAt(v.items, v.items.length - 1, { ...tail, done: true })
  }
  return v
}
