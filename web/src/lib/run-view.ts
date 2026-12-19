// Turns a run's event log into what the chat shows. The log is the only
// source: replaying it from the start always gives the same view.

import type {
  AgentCommand,
  Attachment,
  ConfigOption,
  FactoryEvent,
  Limits,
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

// ReachTarget is one destination a run asked for or was given, with its
// decision.
export interface ReachTarget {
  target: string
  time: string
  decision?: string
  by?: string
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
      advisor?: boolean
    }
  // The advisor's review of a turn.
  | {
      kind: "advice"
      key: string
      turn: number
      advisor?: string
      state: "reviewing" | "done" | "failed"
      notes: { severity: "nit" | "concern" | "blocker"; text: string }[]
      message?: string
      time: string
    }
  | { kind: "assistant"; key: string; text: string }
  | { kind: "thought"; key: string; text: string; done: boolean; started: string; last: string }
  | { kind: "tool"; key: string; tool: Tool; started: string; last: string }
  | { kind: "plan"; key: string; entries: PlanEntry[] }
  | { kind: "permission"; key: string; request: Permission; time: string; resolved?: Resolved; resolvedAt?: string }
  | { kind: "question"; key: string; request: Question; time: string; resolved?: Resolved; resolvedAt?: string }
  // routine says what kind of housekeeping a notice is. Routine notices
  // that follow each other are shown as one line, see lib/routine.ts.
  | { kind: "notice"; key: string; text: string; tone: "info" | "warn" | "error"; time: string; routine?: Routine }
  // Destinations off the server's allowlist the sandbox was refused, and
  // what people decided about each: "run", "always" or "no". Requests that
  // follow each other while one is open are one item.
  | { kind: "reach"; key: string; time: string; targets: ReachTarget[] }
  // The app was to start, but the repository has no factory.yml and the
  // run knows no server: what to do, and what people decided ("setup" with
  // the run that sets it up, "here" or "never").
  | { kind: "app"; key: string; time: string; repo?: string; decision?: string; by?: string; run?: string }
  // The end of a turn: how long it took and what it used.
  | {
      kind: "turn"
      key: string
      outcome: "done" | "stopped" | "ended" | "failed"
      time: string
      ms?: number
      tokens?: number
      context?: number
      cost?: { amount: number; currency: string }
      message?: string
    }

export type Routine = "sleep" | "wake" | "server"

// AsideThread is what people asked about lines of the code on the side,
// and the answers of the session that only reads. id is the first
// question's, the thread's.
export interface AsideThread {
  id: string
  path: string
  from: number
  to: number
  side: "new" | "old"
  lang?: string
  snippet?: string
  time: string
  turns: { id: string; text: string; by?: string; time: string; answer?: string; failed?: string }[]
}

export function asideWaiting(t: AsideThread): boolean {
  return t.turns.some((x) => x.answer === undefined && x.failed === undefined)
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
  // when each open turn started, and the session cost at that moment
  turnStarts: Record<number, { time: string; cost?: number }>
  // counts the run's Git events, so views of the branch know to reload
  gitChanges: number
  // the last turn failed because the credential's limit was reached; the
  // text of the message it was asked
  limitHit?: { message: string; prompt: string }
  // the run's own GitHub token expired or was refused, and no new one came
  tokenTrouble?: boolean
  asides: AsideThread[]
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
  turnStarts: {},
  gitChanges: 0,
  asides: [],
}

// cap starts a sentence with a capital.
function cap(s: string): string {
  return s.charAt(0).toUpperCase() + s.slice(1)
}

function replaceAt<T>(list: T[], i: number, item: T): T[] {
  const next = list.slice()
  next[i] = item
  return next
}

// settle marks the tool calls that never reported an end as interrupted.
// Nothing runs any more once the sandbox stops or the last turn ends, so a
// call that is still open then was cut off; it must not show as running.
function settle(items: Item[]): Item[] {
  if (!items.some((it) => it.kind === "tool" && open(it.tool))) return items
  return items.map((it) => (it.kind === "tool" && open(it.tool) ? { ...it, tool: { ...it.tool, status: "interrupted" } } : it))
}

function open(tool: Tool): boolean {
  return tool.status !== "completed" && tool.status !== "failed" && tool.status !== "interrupted"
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
  const notice = (text: string, tone: "info" | "warn" | "error" = "info", routine?: Routine) =>
    push({ kind: "notice", key, text, tone, time: e.time, routine })

  if (e.truncated) {
    push({ kind: "notice", key: `t${e.seq}`, text: "Older turns of this standing run were dropped. The conversation starts here.", tone: "info", time: e.time })
  }
  switch (e.type) {
    case "sandbox.started":
      v.awake = true
      v.ports = []
      {
        // What the profile gave the agent: instructions, skills, helpers, rules.
        const k = d.kit as { instructions?: boolean; rules?: boolean; skills?: string[]; helpers?: string[] } | undefined
        const n = (c: number, one: string) => `${c} ${c === 1 ? one : `${one}s`}`
        const kit = k
          ? [k.instructions && "instructions", k.skills?.length && n(k.skills.length, "skill"), k.helpers?.length && n(k.helpers.length, "helper"), k.rules && "rules"]
              .filter(Boolean).join(", ")
          : ""
        notice(`${d.resumed ? "Sandbox woke up" : "Sandbox started"}${kit ? ` with ${kit}` : ""}`, "info", d.resumed ? "wake" : undefined)
      }
      break
    case "sandbox.stopped":
      v.awake = false
      v.ports = []
      v.openTurns = []
      v.openRequests = []
      v.turnStarts = {}
      v.items = settle(v.items)
      // Questions still open are not answered any more.
      if (v.asides.some(asideWaiting)) {
        v.asides = v.asides.map((t) =>
          asideWaiting(t) ? { ...t, turns: t.turns.map((x) => (x.answer === undefined && x.failed === undefined ? { ...x, failed: "The sandbox went to sleep before it answered." } : x)) } : t,
        )
      }
      // A sandbox nobody stopped crashed: that is no routine sleep, and the
      // reason says what happened, such as running out of memory.
      if (d.cause) notice(d.reason ?? "The sandbox ended unexpectedly.", d.cause === "memory" ? "error" : "warn")
      else notice(d.reason ? `Went to sleep: ${d.reason}` : "Went to sleep", "info", "sleep")
      break
    case "sandbox.memory":
      if (d.level === "high") notice(d.message ?? "The sandbox uses most of its memory.", "warn")
      break
    case "app.stopped": {
      const what = [...(d.stopped ?? []), ...(d.compose ? ["the Compose services"] : [])]
      const list = what.join(", ")
      if (d.reason && d.by === "agent" && d.reason !== "the agent stopped it") {
        // What the agent started for its turn, tidied away after it.
        notice(`Stopped what the agent started for its turn: ${list}. ${cap(d.reason)}.`, "info", "server")
      } else if (d.by === "agent") {
        notice(`The agent stopped the app: ${list}`, "info", "server")
      } else {
        notice(what.length ? `Stopped the app: ${list}` : "Stopped the app; nothing was running", "info", "server")
      }
      break
    }
    case "app.held":
      notice(d.message ?? "The app was not started with the sandbox, because the last one ran out of memory.", "info")
      break
    case "session.started":
      v.agent = d.agent
      v.steering = !!d.steering
      break
    case "turn.started":
      v.limitHit = undefined
      v.openTurns = [...v.openTurns, d.turn]
      v.turnStarts = { ...v.turnStarts, [d.turn]: { time: e.time, cost: v.usage?.cost?.amount } }
      break
    case "user.message":
      if (d.compact) {
        notice("Compacting the agent's context before the sandbox sleeps, while its cache is still warm")
        break
      }
      if (d.handover) {
        notice("The agent writes a handover for a fresh session")
        break
      }
      push({
        kind: "user",
        key,
        text: d.text ?? "",
        images: d.images,
        owner: d.owner,
        turn: d.turn,
        time: e.time,
        joined: v.openTurns.length > 1,
        advisor: d.advisor,
      })
      break
    case "advisor.started":
      push({ kind: "advice", key, turn: d.turn, advisor: d.advisor, state: "reviewing", notes: [], time: e.time })
      break
    case "advisor.notes":
    case "advisor.failed": {
      const i = v.items.findLastIndex((it) => it.kind === "advice" && it.turn === d.turn && it.state === "reviewing")
      const done = {
        state: e.type === "advisor.notes" ? ("done" as const) : ("failed" as const),
        notes: d.notes ?? [],
        message: d.message,
        advisor: d.advisor,
        time: e.time,
      }
      if (i >= 0) v.items = replaceAt(v.items, i, { ...(v.items[i] as Extract<Item, { kind: "advice" }>), ...done, advisor: d.advisor ?? (v.items[i] as Extract<Item, { kind: "advice" }>).advisor })
      else push({ kind: "advice", key, turn: d.turn, ...done })
      break
    }
    case "agent.message.delta":
      if (last?.kind === "assistant") {
        v.items = replaceAt(v.items, v.items.length - 1, { ...last, text: last.text + (d.text ?? "") })
      } else {
        push({ kind: "assistant", key, text: d.text ?? "" })
      }
      break
    case "agent.thought.delta":
      if (last?.kind === "thought" && !last.done) {
        v.items = replaceAt(v.items, v.items.length - 1, { ...last, text: last.text + (d.text ?? ""), last: e.time })
      } else {
        push({ kind: "thought", key, text: d.text ?? "", done: false, started: e.time, last: e.time })
      }
      break
    case "tool.started":
    case "tool.updated": {
      const tool = d as Tool
      const i = v.items.findIndex((it) => it.kind === "tool" && it.tool.id === tool.id)
      if (i >= 0) {
        const it = v.items[i] as Extract<Item, { kind: "tool" }>
        v.items = replaceAt(v.items, i, { ...it, tool: mergeTool(it.tool, tool), last: e.time })
      } else {
        push({ kind: "tool", key, tool, started: e.time, last: e.time })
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
      push({ kind: "permission", key, request: d as Permission, time: e.time })
      break
    case "question.requested":
      v.openRequests = [...v.openRequests, d.id]
      push({ kind: "question", key, request: d as Question, time: e.time })
      break
    case "request.resolved": {
      const r = d as Resolved
      v.openRequests = v.openRequests.filter((id) => id !== r.id)
      // Request ids restart with each sandbox, so look for the latest one.
      for (let j = v.items.length - 1; j >= 0; j--) {
        const it = v.items[j]
        if ((it.kind === "permission" || it.kind === "question") && it.request.id === r.id && !it.resolved) {
          v.items = replaceAt(v.items, j, { ...it, resolved: r, resolvedAt: e.time })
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
    case "aside.asked": {
      const turn = { id: d.id, text: d.text ?? "", by: d.by, time: e.time }
      const i = v.asides.findIndex((t) => t.id === d.thread)
      if (i >= 0) {
        v.asides = replaceAt(v.asides, i, { ...v.asides[i], turns: [...v.asides[i].turns, turn] })
      } else {
        v.asides = [...v.asides, { id: d.thread ?? d.id, path: d.path, from: d.from, to: d.to, side: d.side === "old" ? "old" : "new", lang: d.lang, snippet: d.snippet, time: e.time, turns: [turn] }]
        const lines = d.from === d.to ? `${d.from}` : `${d.from}-${d.to}`
        notice(`${d.by ?? "Someone"} asked about ${d.path}:${lines} on the side; the answer is with the lines`)
      }
      break
    }
    case "aside.answered":
    case "aside.failed": {
      const i = v.asides.findIndex((t) => t.id === d.thread)
      if (i < 0) break
      const done = e.type === "aside.answered" ? { answer: d.text ?? "" } : { failed: d.message || "It could not be answered." }
      v.asides = replaceAt(v.asides, i, { ...v.asides[i], turns: v.asides[i].turns.map((x) => (x.id === d.id ? { ...x, ...done } : x)) })
      break
    }
    case "context.compacted": {
      const k = (n?: number) => (n ? `${Math.round(n / 1000)}k` : "?")
      notice(d.failed ? `Compacting the context failed: ${d.failed}` : `Compacted the context from ${k(d.before)} to ${k(d.after)} tokens`, d.failed ? "warn" : "info")
      break
    }
    case "context.handed_over":
      if (d.failed) {
        notice(`Handing the ${d.role ?? "agent"}'s work over failed: ${d.failed}`, "warn")
        break
      }
      if (d.role === "worker") {
        if (v.usage) v.usage = { ...v.usage, used: 0 }
        notice(
          `The agent goes on in a fresh session${d.by ? `, as ${d.by} asked` : `: ${d.reason ?? "its context filled up"}`}. ` +
            (d.noNote ? "Its briefing is what Factory knows of the run" : "Its briefing is the handover and what Factory knows of the run") +
            "; it goes with the next message.",
        )
        break
      }
      notice(`The ${d.role ?? "agent"} starts a fresh session with a briefing: ${d.reason ?? "its context filled up"}`)
      break
    case "session.new":
      if (v.usage) v.usage = { ...v.usage, used: 0 }
      notice(`New session${d.by ? `, as ${d.by} asked` : ""}: the agent takes the next message without the conversation so far. Its files stay.`)
      break
    case "credential.changed":
      v.limitHit = undefined
      notice(
        `${d.by ? `${d.by} switched` : "Switched"} the credential to ${d.credential || "another one"}${d.from ? ` from ${d.from}` : ""}` +
          (d.restart === "now" ? "; the sandbox restarts for it" : d.restart === "after the turn" ? "; it takes over when the agent has finished, with a new sandbox" : ""),
      )
      break
    case "profile.changed":
      notice(
        `${d.by ? `${d.by} gave` : "Gave"} the agent the profile ${d.profile || "another one"}${d.from ? ` in place of ${d.from}` : ""}` +
          (d.restart === "now"
            ? "; the sandbox restarts for it, and the conversation goes on"
            : d.restart === "after the turn"
              ? "; it takes over when the agent has finished, with a new sandbox"
              : "; it takes over with the next sandbox"),
      )
      break
    case "terminal.opened":
      notice(`${d.by || "Someone"} opened a terminal in the sandbox`)
      break
    case "mcp.changed": {
      const names = ((d.servers ?? []) as { name: string }[]).map((m) => m.name)
      notice(
        `${d.by ? `${d.by} set` : "Set"} the MCP servers${names.length ? ` to ${names.join(", ")}` : " to none"}. ` +
          "New credentials count from the agent's next request, added or removed servers from its next session.",
      )
      break
    }
    case "standing.changed":
      notice(
        d.standing
          ? `${d.by || "Someone"} made the run standing: its work stays until someone deletes it.`
          : `${d.by || "Someone"} ended the run's standing: its work is removed once it has rested too long.`,
      )
      break
    case "service.started":
      if (!d.alreadyRunning) notice(`Started the server for port ${d.port} again: ${d.command}`, "info", "server")
      break
    case "service.exited": {
      const last = String(d.output ?? "").trim().split("\n").slice(-1)[0]
      notice(
        d.code === -1
          ? `The server for port ${d.port} could not start: ${last || d.command}`
          : `The server for port ${d.port} ended${d.code ? ` with exit code ${d.code}` : ""}${last ? `: ${last}` : ""}`,
        d.code ? "warn" : "info",
        "server",
      )
      break
    }
    case "compose.started": {
      const started = (d.services ?? []).length
        ? `Started ${d.services.join(", ")} from ${d.file}${d.seconds ? ` in ${d.seconds} s` : ""}`
        : `Started none of the Compose services of ${d.file}`
      const env = d.envFrom ? `, with .env from ${d.envFrom}` : ""
      const left = (d.left ?? []).length ? `; ${d.left.join(", ")} ${d.left.length === 1 ? "is" : "are"} built from the repository and left to the agent` : ""
      notice(started + env + left, "info", "server")
      break
    }
    case "compose.failed": {
      const last = String(d.output ?? "").trim().split("\n").slice(-1)[0]
      notice(`The Compose services of ${d.file} did not start${last ? `: ${last}` : ""}`, "warn", "server")
      break
    }
    case "app.started":
      if (!d.alreadyRunning) {
        const how = d.file ? `Set up and started the app as ${d.file} says${d.seconds ? `, the setup in ${d.seconds} s` : ""}` : "Started the servers the run knows"
        notice(d.by === "agent" ? `${how}, as the agent asked` : how, "info", "server")
      }
      break
    case "app.failed": {
      const last = String(d.output ?? "").trim().split("\n").slice(-1)[0]
      const what = d.stage === "file" ? `${d.file} cannot be read` : d.stage === "setup" ? `the setup ended with exit code ${d.code}` : `${d.command} could not start`
      notice(`The app did not start: ${what}${last && d.stage !== "file" ? `: ${last}` : last ? ` (${last})` : ""}`, "warn", "server")
      break
    }
    case "app.exited": {
      const last = String(d.output ?? "").trim().split("\n").slice(-1)[0]
      notice(`${d.command} ended${d.code ? ` with exit code ${d.code}` : ""}${last ? `: ${last}` : ""}`, d.code ? "warn" : "info", "server")
      break
    }
    case "app.missing": {
      if (d.quiet) {
        notice("The app was to start, but the repository has no factory.yml and the run knows no server", "info", "server")
        break
      }
      // While one question is open, another start asks nothing new.
      if (v.items.some((it) => it.kind === "app" && !it.decision)) break
      push({ kind: "app", key, time: e.time, repo: d.repo })
      break
    }
    case "app.decided": {
      let i = -1
      for (let j = v.items.length - 1; j >= 0; j--) {
        if (v.items[j].kind === "app") {
          i = j
          break
        }
      }
      if (i >= 0) {
        const it = v.items[i] as Extract<Item, { kind: "app" }>
        const items = v.items.slice()
        // "ask" takes back "never": the question is open again.
        items[i] = d.decision === "ask" ? { ...it, decision: undefined, by: undefined, run: undefined } : { ...it, decision: d.decision, by: d.by, run: d.run }
        v.items = items
      }
      break
    }
    case "reach.asked": {
      const target: ReachTarget = { target: String(d.target ?? ""), time: e.time }
      if (last?.kind === "reach" && last.targets.some((t) => !t.decision)) {
        const items = v.items.slice()
        items[items.length - 1] = { ...last, targets: [...last.targets, target] }
        v.items = items
      } else {
        push({ kind: "reach", key, time: e.time, targets: [target] })
      }
      break
    }
    case "reach.decided": {
      const decision = String(d.decision ?? "")
      const i = v.items.findIndex((it) => it.kind === "reach" && it.targets.some((t) => t.target === d.target && !t.decision))
      if (i >= 0) {
        const it = v.items[i] as Extract<Item, { kind: "reach" }>
        const items = v.items.slice()
        items[i] = {
          ...it,
          targets: it.targets.map((t) => (t.target === d.target && !t.decision ? { ...t, decision, by: d.by } : t)),
        }
        v.items = items
        break
      }
      // Decided without a question: allowed up front or later, or taken
      // back. Such lines one after another are one item.
      const target: ReachTarget = { target: String(d.target ?? ""), time: e.time, decision, by: d.by }
      if (last?.kind === "reach" && last.targets.every((t) => t.decision)) {
        const items = v.items.slice()
        items[items.length - 1] = { ...last, targets: [...last.targets, target] }
        v.items = items
      } else {
        push({ kind: "reach", key, time: e.time, targets: [target] })
      }
      break
    }
    case "git.cloned":
      v.gitChanges++
      notice(`Cloned the repository, on the branch ${d.branch}${d.base ? ` from ${d.base}` : ""}`)
      break
    case "git.committed":
      v.gitChanges++
      notice(`${d.by ? `${d.by} committed` : "Committed"}: ${String(d.message ?? "").split("\n")[0]}`)
      break
    case "git.pushed":
      v.gitChanges++
      notice(`${d.by === "agent" ? "The agent pushed" : d.by ? `${d.by} pushed` : "Pushed"} ${d.branch ?? "the branch"} to GitHub`)
      break
    case "git.failed":
      v.gitChanges++
      notice(`${d.op === "clone" ? "Cloning" : d.op === "commit" ? "Committing" : "Pushing"} failed: ${d.message}`, "error")
      break
    case "github.token_expired":
      v.tokenTrouble = true
      notice(
        `The run's GitHub token expired${d.use === "push" ? " as the branch was to be pushed" : ""}; GitHub waits until whoever started the run hands over a new one. The work in the sandbox is safe`,
        "warn",
      )
      break
    case "github.token_refused":
      v.tokenTrouble = true
      notice(
        `GitHub refused the run's token${d.status === 403 ? `: it may not reach ${d.repo || "the repository"}` : ""}; whoever started the run must hand over a new one`,
        "error",
      )
      break
    case "github.token_renewed":
      // Short-lived tokens are renewed every hour; only a renewal that ends trouble is news.
      if (v.tokenTrouble) notice(`${d.by ? `${d.by} handed` : "The run got"} a new GitHub token; GitHub can be reached again`)
      v.tokenTrouble = false
      break
    case "work.saved":
      v.gitChanges++
      notice(`Before the work state was removed, Factory kept ${[d.commits && `${d.commits} unpushed commits`, d.files && `${d.files} uncommitted files`].filter(Boolean).join(" and ")}; open the branch in the workspace to get them`, "warn")
      break
    case "pull_request.opened":
      v.gitChanges++
      notice(`${d.by ? `${d.by} opened` : "Opened"} pull request #${d.number}${d.draft ? " as a draft" : ""}: ${d.title}`)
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
    case "turn.failed": {
      if (d.errorKind === "rate_limit") {
        const asked = [...v.items].reverse().find((i) => i.kind === "user" && i.turn === d.turn)
        v.limitHit = { message: String(d.message ?? ""), prompt: asked?.kind === "user" ? asked.text : "" }
      }
      const start = v.turnStarts[d.turn]
      const { [d.turn]: _, ...rest } = v.turnStarts
      v.turnStarts = rest
      v.openTurns = v.openTurns.filter((t) => t !== d.turn)
      if (v.openTurns.length === 0) v.items = settle(v.items)
      v.completedTurns++
      const u = d.usage ?? {}
      const used = (u.inputTokens ?? 0) + (u.outputTokens ?? 0) + (u.cachedReadTokens ?? 0) + (u.cachedWriteTokens ?? 0)
      const cost = v.usage?.cost
      const spent = cost && start?.cost !== undefined && cost.amount >= start.cost ? cost.amount - start.cost : cost?.amount
      push({
        kind: "turn",
        key,
        time: e.time,
        outcome:
          e.type === "turn.failed" ? "failed"
          : d.stopReason === "cancelled" ? "stopped"
          : d.stopReason && d.stopReason !== "end_turn" ? "ended"
          : "done",
        message: e.type === "turn.failed" ? (d.message ?? "The turn failed") : d.stopReason,
        ms: start ? Date.parse(e.time) - Date.parse(start.time) : undefined,
        tokens: used || undefined,
        context: v.usage && v.usage.size > 0 ? v.usage.used / v.usage.size : undefined,
        cost: cost && spent !== undefined ? { amount: spent, currency: cost.currency } : undefined,
      })
      break
    }
  }
  // An open thought is closed by the end of a turn as well.
  if (v.openTurns.length === 0) {
    const tail = v.items[v.items.length - 1]
    if (tail?.kind === "thought" && !tail.done) v.items = replaceAt(v.items, v.items.length - 1, { ...tail, done: true })
  }
  return v
}
