import assert from "node:assert/strict"
import { test } from "node:test"

import { apply, emptyView, type Item } from "./run-view.ts"

let seq = 0
const ev = (type: string, data: Record<string, unknown> = {}) => ({ seq: seq++, time: new Date(Date.UTC(2026, 10, 21, 10, 0, seq)).toISOString(), run: "r", type, data })
const tools = (items: Item[]) => items.flatMap((it) => (it.kind === "tool" ? [it.tool.status] : []))

test("a tool call that never ended is interrupted when the sandbox stops", () => {
  seq = 0
  const v = apply(emptyView, [
    ev("sandbox.started", {}),
    ev("turn.started", { turn: 1 }),
    ev("tool.started", { id: "a", kind: "execute", status: "completed" }),
    ev("tool.started", { id: "b", kind: "execute", status: "in_progress" }),
    ev("sandbox.stopped", { reason: "factory service stopped" }),
  ])
  assert.deepEqual(tools(v.items), ["completed", "interrupted"])
  assert.equal(v.openTurns.length, 0)
})

test("a tool call that is open when its turn fails is interrupted", () => {
  seq = 0
  const v = apply(emptyView, [
    ev("turn.started", { turn: 1 }),
    ev("tool.started", { id: "a", kind: "read", status: "pending" }),
    ev("turn.failed", { turn: 1, message: "context canceled" }),
  ])
  assert.deepEqual(tools(v.items), ["interrupted"])
})

test("a tool call stays open while another turn still runs", () => {
  seq = 0
  const v = apply(emptyView, [
    ev("turn.started", { turn: 1 }),
    ev("turn.started", { turn: 2 }),
    ev("tool.started", { id: "a", kind: "read", status: "in_progress" }),
    ev("turn.completed", { turn: 1 }),
  ])
  assert.deepEqual(tools(v.items), ["in_progress"])
})

test("the Compose services' start is a routine server notice, its failure a warning", () => {
  seq = 0
  const v = apply(emptyView, [
    ev("compose.started", { file: "compose.yaml", seconds: 7 }),
    ev("compose.started", { file: "compose.yaml", seconds: 9, envFrom: ".env.example", services: ["postgres", "redis"], left: ["app"] }),
    ev("compose.failed", { file: "compose.yaml", output: "pulling postgres\nnot on the allowlist" }),
  ])
  assert.deepEqual(
    v.items.map((it) => (it.kind === "notice" ? [it.routine, it.tone, it.text] : [])),
    [
      ["server", "info", "Started none of the Compose services of compose.yaml"],
      ["server", "info", "Started postgres, redis from compose.yaml in 9 s, with .env from .env.example; app is built from the repository and left to the agent"],
      ["server", "warn", "The Compose services of compose.yaml did not start: not on the allowlist"],
    ],
  )
})

test("sleeping, waking and servers are routine; the first start is not", () => {
  seq = 0
  const v = apply(emptyView, [
    ev("sandbox.started", {}),
    ev("sandbox.stopped", { reason: "idle for 15m" }),
    ev("sandbox.started", { resumed: true }),
    ev("service.started", { port: 3000, command: "node server.js" }),
    ev("service.exited", { port: 3000, code: 1, output: "boom" }),
  ])
  assert.deepEqual(v.items.map((it) => (it.kind === "notice" ? [it.routine, it.tone] : [])), [
    [undefined, "info"],
    ["sleep", "info"],
    ["wake", "info"],
    ["server", "info"],
    ["server", "warn"],
  ])
})

test("a sandbox that ran out of memory is no routine sleep", () => {
  seq = 0
  const v = apply(emptyView, [
    ev("sandbox.started", { resumed: true }),
    ev("sandbox.memory", { level: "high", used: 1.9e9, limit: 2.1e9, message: "The sandbox uses 1.8 GB of its 2 GB memory." }),
    ev("sandbox.memory", { level: "ok", used: 1e9, limit: 2.1e9 }),
    ev("sandbox.stopped", { reason: "The sandbox ran out of memory: …", cause: "memory" }),
    ev("sandbox.started", { resumed: true }),
    ev("app.held", { message: "The app was not started with the sandbox." }),
  ])
  assert.deepEqual(v.items.map((it) => (it.kind === "notice" ? [it.routine, it.tone, it.text] : [])), [
    ["wake", "info", "Sandbox woke up"],
    [undefined, "warn", "The sandbox uses 1.8 GB of its 2 GB memory."],
    [undefined, "error", "The sandbox ran out of memory: …"],
    ["wake", "info", "Sandbox woke up"],
    [undefined, "info", "The app was not started with the sandbox."],
  ])
})

test("what the agent started for its turn is stopped after it, and says why", () => {
  seq = 0
  const v = apply(emptyView, [
    ev("app.wanted", { by: "agent" }),
    ev("app.started", { file: "factory.yml", by: "agent" }),
    ev("app.stopped", { stopped: ["mise run dev"], by: "agent", reason: "the agent started it for its turn, which ended 5 minutes ago, and nobody has opened the preview since" }),
    ev("app.stopped", { stopped: ["npm run dev"], by: "agent", reason: "the agent stopped it" }),
  ])
  assert.deepEqual(v.items.map((it) => (it.kind === "notice" ? it.text : "")), [
    "Set up and started the app as factory.yml says, as the agent asked",
    "Stopped what the agent started for its turn: mise run dev. The agent started it for its turn, which ended 5 minutes ago, and nobody has opened the preview since.",
    "The agent stopped the app: npm run dev",
  ])
})

test("a new session breaks the conversation and empties the context", () => {
  seq = 0
  const v = apply(emptyView, [
    ev("usage", { used: 300000, size: 1000000 }),
    ev("session.new", { role: "worker", session: "s-1", by: "Ada" }),
  ])
  assert.deepEqual(v.items.map((it) => (it.kind === "notice" ? it.text : "")), [
    "New session, as Ada asked: the agent takes the next message without the conversation so far. Its files stay.",
  ])
  assert.equal(v.usage?.used, 0)
})

test("a change of the MCP servers says who made it and when it counts", () => {
  seq = 0
  const v = apply(emptyView, [
    ev("mcp.changed", { servers: [{ name: "lagebrief", url: "https://lb.example.com/mcp" }, { name: "wb", url: "https://wb.example.com/mcp" }], by: "Bob" }),
    ev("mcp.changed", { by: "Ada" }),
  ])
  assert.deepEqual(v.items.map((it) => (it.kind === "notice" ? it.text : "")), [
    "Bob set the MCP servers to lagebrief, wb. New credentials count from the agent's next request, added or removed servers from its next session.",
    "Ada set the MCP servers to none. New credentials count from the agent's next request, added or removed servers from its next session.",
  ])
})

test("a switch of standing says who made it, and dropped turns say so", () => {
  seq = 40
  const v = apply(emptyView, [
    { ...ev("turn.started", { prompt: "check the inbox", by: "scheduler" }), truncated: true },
    ev("standing.changed", { standing: true, by: "Bob" }),
    ev("standing.changed", { standing: false, by: "Ada" }),
  ])
  assert.deepEqual(v.items.flatMap((it) => (it.kind === "notice" ? [it.text] : [])), [
    "Older turns of this standing run were dropped. The conversation starts here.",
    "Bob made the run standing: its work stays until someone deletes it.",
    "Ada ended the run's standing: its work is removed once it has rested too long.",
  ])
  assert.equal(v.items[0]?.kind, "notice")
})

test("another profile says when it takes over", () => {
  seq = 0
  const v = apply(emptyView, [
    ev("profile.changed", { profile: "Careful", from: "Builder", by: "Bob", restart: "now" }),
    ev("profile.changed", { profile: "Builder", by: "Ada", restart: "after the turn" }),
    ev("profile.changed", { profile: "Careful" }),
  ])
  assert.deepEqual(v.items.flatMap((it) => (it.kind === "notice" ? [it.text] : [])), [
    "Bob gave the agent the profile Careful in place of Builder; the sandbox restarts for it, and the conversation goes on",
    "Ada gave the agent the profile Builder; it takes over when the agent has finished, with a new sandbox",
    "Gave the agent the profile Careful; it takes over with the next sandbox",
  ])
})

test("a terminal opened in the sandbox is noted, with who opened it", () => {
  seq = 0
  const v = apply(emptyView, [ev("terminal.opened", { by: "Bob" }), ev("terminal.opened", {})])
  assert.deepEqual(v.items.flatMap((it) => (it.kind === "notice" ? [it.text] : [])), [
    "Bob opened a terminal in the sandbox",
    "Someone opened a terminal in the sandbox",
  ])
})

test("destinations decided without a question are lines of their own", () => {
  seq = 0
  const v = apply(emptyView, [
    ev("reach.decided", { target: "ui.shadcn.com", decision: "run", by: "bob" }),
    ev("reach.decided", { target: "*.example.com", decision: "run", by: "bob" }),
    ev("reach.asked", { target: "quay.io", host: "quay.io", port: 443 }),
    // Allowed while a question is open: the question stays open.
    ev("reach.decided", { target: "registry.example.org", decision: "run", by: "bob" }),
    ev("reach.decided", { target: "quay.io", decision: "no", by: "ada" }),
    ev("reach.decided", { target: "ui.shadcn.com", decision: "no", by: "bob" }),
  ])
  assert.deepEqual(
    v.items.flatMap((it) => (it.kind === "reach" ? [it.targets.map((t) => [t.target, t.decision ?? "", t.by ?? ""])] : [])),
    [
      [["ui.shadcn.com", "run", "bob"], ["*.example.com", "run", "bob"]],
      [["quay.io", "no", "ada"]],
      [["registry.example.org", "run", "bob"], ["ui.shadcn.com", "no", "bob"]],
    ],
  )
})

test("refused destinations asked one after another are one request", () => {
  seq = 0
  const v = apply(emptyView, [
    ev("reach.asked", { target: "dl-cdn.alpinelinux.org" }),
    ev("reach.asked", { target: "quay.io" }),
    ev("reach.decided", { target: "dl-cdn.alpinelinux.org", decision: "run", by: "ada" }),
    ev("tool.started", { id: "a", kind: "execute", status: "completed" }),
    ev("reach.asked", { target: "nodejs.org" }),
    ev("reach.decided", { target: "quay.io", decision: "no", by: "bob" }),
    ev("reach.decided", { target: "nodejs.org", decision: "always", by: "ada" }),
    // Once all are decided, the next one is a request of its own.
    ev("reach.asked", { target: "mcr.microsoft.com" }),
  ])
  assert.deepEqual(
    v.items.flatMap((it) => (it.kind === "reach" ? [it.targets.map((t) => [t.target, t.decision ?? "", t.by ?? ""])] : [])),
    [
      [["dl-cdn.alpinelinux.org", "run", "ada"], ["quay.io", "no", "bob"]],
      [["nodejs.org", "always", "ada"]],
      [["mcr.microsoft.com", "", ""]],
    ],
  )
})

test("questions about lines form threads, and one still open fails when the sandbox sleeps", () => {
  seq = 0
  const v = apply(emptyView, [
    ev("sandbox.started", {}),
    ev("aside.asked", { id: "a1", thread: "a1", path: "src/a.ts", from: 3, to: 5, side: "new", text: "why?", by: "Ada" }),
    ev("aside.answered", { id: "a1", thread: "a1", text: "because" }),
    ev("aside.asked", { id: "a2", thread: "a1", path: "src/a.ts", from: 3, to: 5, text: "and then?", by: "Ada" }),
    ev("sandbox.stopped", { reason: "idle for 15m" }),
  ])
  assert.equal(v.asides.length, 1)
  const [t] = v.asides
  assert.deepEqual([t.path, t.from, t.to, t.side], ["src/a.ts", 3, 5, "new"])
  assert.deepEqual(t.turns.map((x) => [x.text, x.answer, x.failed]), [
    ["why?", "because", undefined],
    ["and then?", undefined, "The sandbox went to sleep before it answered."],
  ])
  assert.equal(v.items.filter((it) => it.kind === "notice" && it.text.startsWith("Ada asked about src/a.ts:3-5")).length, 1)
})

test("trouble with the run's own GitHub token shows, and so does the renewal that ends it", () => {
  seq = 0
  const v = apply(emptyView, [
    ev("github.token_renewed", { kind: "installation" }),
    ev("github.token_expired", { kind: "installation", use: "push", repo: "octo/shop" }),
    ev("github.token_renewed", { kind: "installation", by: "workbench" }),
    ev("github.token_refused", { status: 403, repo: "octo/shop" }),
    ev("github.token_renewed", { kind: "installation" }),
    ev("github.token_renewed", { kind: "installation" }),
  ])
  assert.deepEqual(
    v.items.map((it) => (it.kind === "notice" ? [it.tone, it.text] : [])),
    [
      ["warn", "The run's GitHub token expired as the branch was to be pushed; GitHub waits until whoever started the run hands over a new one. The work in the sandbox is safe"],
      ["info", "workbench handed a new GitHub token; GitHub can be reached again"],
      ["error", "GitHub refused the run's token: it may not reach octo/shop; whoever started the run must hand over a new one"],
      ["info", "The run got a new GitHub token; GitHub can be reached again"],
    ],
  )
})
