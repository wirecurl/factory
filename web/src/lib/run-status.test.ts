import assert from "node:assert/strict"
import { test } from "node:test"

import type { Run } from "./api.ts"
import { keepWords, span, statusLine } from "./run-status.ts"

const now = Date.parse("2026-11-30T12:00:00Z")
const at = (min: number) => new Date(now - min * 60000).toISOString()

function run(over: Partial<Run>): Run {
  return { id: "r", owner: "Mira", image: "", runtime: "", state: "idle", turns: 1, keep: "14d", created: at(60), updated: at(10), ...over }
}

test("span is short and round", () => {
  assert.equal(span(40_000), "40 s")
  assert.equal(span(12 * 60000), "12 min")
  assert.equal(span(65 * 60000), "1 h 5 min")
  assert.equal(span(120 * 60000), "2 h")
})

test("keepWords says a retention in words", () => {
  assert.equal(keepWords("14d"), "14 days")
  assert.equal(keepWords("1d"), "1 day")
  assert.equal(keepWords("forever"), "forever")
})

test("a waiting run says how long and for what", () => {
  const r = run({ state: "waiting", container: "c" })
  assert.equal(statusLine(r, { turnStarts: [], pending: { kind: "permission", time: at(12) } }, now), "Waiting 12 min for your permission")
  assert.equal(statusLine(r, { turnStarts: [], pending: { kind: "question", time: at(0.2) } }, now), "Waiting for your answer")
})

test("a working run counts from its first open turn", () => {
  assert.equal(statusLine(run({ state: "running", container: "c" }), { turnStarts: [at(3), at(8)] }, now), "Working for 8 min")
  assert.equal(statusLine(run({ state: "running" }), { turnStarts: [] }, now), "Starting the sandbox")
})

test("a ready run says how long it took and what it changed", () => {
  const ready = run({ container: "c" })
  assert.equal(statusLine(ready, { turnStarts: [], lastTurn: { ms: 60000, outcome: "done" }, changed: 0 }, now), "Answered in 1 min, no files changed")
  assert.equal(statusLine(ready, { turnStarts: [], lastTurn: { ms: 60000, outcome: "done" }, changed: 3 }, now), "Answered in 1 min, 3 files changed")
  assert.equal(statusLine(ready, { turnStarts: [] }, now), "Ready")
  assert.equal(statusLine(run({}), { turnStarts: [], changed: 1 }, now), "Ready, 1 file changed · asleep, wakes with your next message")
})

test("ended runs say why", () => {
  assert.equal(statusLine(run({ state: "failed" }), { turnStarts: [], lastTurn: { outcome: "failed", message: "out of disk" } }, now), "Failed: out of disk")
  assert.equal(statusLine(run({ state: "expired", expiredWhy: "kept for 14 days" }), { turnStarts: [] }, now), "Work state removed, kept for 14 days")
})
