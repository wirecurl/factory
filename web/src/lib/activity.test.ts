import assert from "node:assert/strict"
import { test } from "node:test"

import { summarize, type Step } from "./activity.ts"

const at = (s: number) => new Date(Date.UTC(2026, 10, 21, 10, 0, s)).toISOString()

function tool(kind: string, from: number, to: number, over: Partial<NonNullable<Step["tool"]>> = {}): Step {
  return { kind: "tool", tool: { kind, status: "completed", ...over }, started: at(from), last: at(to) }
}

test("counts what was done, most telling first", () => {
  const s = summarize([
    tool("read", 0, 1),
    tool("read", 1, 2),
    tool("edit", 2, 4, { diffs: [{ path: "/work/a.ts" }] }),
    tool("execute", 4, 20),
    tool("search", 20, 21),
  ])
  assert.deepEqual(s.parts, ["read 2 files", "edited 1 file", "ran 1 command", "searched 1 time"])
  assert.equal(s.ms, 21000)
  assert.equal(s.running, false)
  assert.equal(s.failed, 0)
})

test("a file edited twice counts once", () => {
  const s = summarize([
    tool("edit", 0, 1, { diffs: [{ path: "/work/a.ts" }] }),
    tool("edit", 1, 2, { diffs: [{ path: "/work/a.ts" }] }),
    tool("edit", 2, 3, { diffs: [{ path: "/work/b.ts" }] }),
  ])
  assert.deepEqual(s.parts, ["edited 2 files"])
})

test("a call with a command is a command, whatever kind the agent names", () => {
  const s = summarize([tool("other", 0, 1, { command: true })])
  assert.deepEqual(s.parts, ["ran 1 command"])
})

test("a step still going makes the group running", () => {
  assert.equal(summarize([tool("read", 0, 1), tool("execute", 1, 2, { status: "in_progress" })]).running, true)
  assert.equal(summarize([{ kind: "thought", done: false, started: at(0), last: at(3) }]).running, true)
  assert.equal(summarize([{ kind: "thought", done: true, started: at(0), last: at(3) }]).running, false)
})

test("failed calls are counted, and do not keep the group running", () => {
  const s = summarize([tool("execute", 0, 5, { status: "failed" }), tool("read", 5, 6)])
  assert.equal(s.failed, 1)
  assert.equal(s.running, false)
})

test("thoughts add to the time but not to the parts; requests are asked", () => {
  const s = summarize([
    { kind: "thought", done: true, started: at(0), last: at(8) },
    tool("read", 8, 9),
    { kind: "permission", time: at(30) },
  ])
  assert.deepEqual(s.parts, ["read 1 file", "asked 1 time"])
  assert.equal(s.ms, 30000)
})

test("nothing in, nothing out", () => {
  assert.deepEqual(summarize([]), { running: false, ms: 0, parts: [], failed: 0 })
})
