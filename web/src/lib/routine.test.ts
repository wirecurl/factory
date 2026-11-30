import assert from "node:assert/strict"
import { test } from "node:test"

import { fold, summarizeRoutine, type RoutineNote } from "./routine.ts"

const at = (min: number) => new Date(Date.UTC(2026, 10, 21, 10, min)).toISOString()
const note = (routine: RoutineNote["routine"], min: number, tone: RoutineNote["tone"] = "info"): RoutineNote => ({ routine, tone, time: at(min) })

test("a sandbox that slept between two messages", () => {
  const s = summarizeRoutine([note("sleep", 0), note("wake", 30), note("server", 31)])
  assert.deepEqual(s.parts, ["Slept and woke up"])
  assert.equal(s.from, at(0))
  assert.equal(s.to, at(31))
  assert.equal(s.warnings, 0)
})

test("a run left alone ends asleep", () => {
  const s = summarizeRoutine([note("sleep", 0), note("wake", 10), note("sleep", 25), note("wake", 40), note("sleep", 55)])
  assert.deepEqual(s.parts, ["Slept and woke up 2 times", "asleep again"])
})

test("a row that starts with a wake-up", () => {
  const s = summarizeRoutine([note("wake", 0), note("server", 1), note("sleep", 16)])
  assert.deepEqual(s.parts, ["Woke up", "asleep again"])
})

test("a server that does not come back is said", () => {
  const s = summarizeRoutine([note("sleep", 0), note("wake", 10), note("server", 11), note("server", 12, "warn"), note("sleep", 27), note("wake", 40), note("server", 41), note("server", 42, "warn")])
  assert.deepEqual(s.parts, ["Slept and woke up 2 times", "a server ended with an error 2 times"])
  assert.equal(s.warnings, 2)
})

test("servers alone", () => {
  assert.deepEqual(summarizeRoutine([note("server", 0), note("server", 1)]).parts, ["Restarted a server 2 times"])
})

test("fold replaces rows of routine notices and leaves single ones", () => {
  type It = { id: string } & Partial<RoutineNote>
  const items: It[] = [
    { id: "a" },
    { id: "b", ...note("sleep", 0) },
    { id: "c", ...note("wake", 1) },
    { id: "d" },
    { id: "e", ...note("sleep", 2) },
    // a notice that is no housekeeping stays where it is
    { id: "f", tone: "info", time: at(3) },
  ]
  const out = fold(items, (it): it is It & RoutineNote => it.routine !== undefined)
  assert.equal(out.length, 5)
  assert.deepEqual(out.map((o) => ("row" in o ? o.row.map((n) => n.id).join("+") : o.id)), ["a", "b+c", "d", "e", "f"])
})
