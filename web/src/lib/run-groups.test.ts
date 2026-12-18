import assert from "node:assert/strict"
import { test } from "node:test"

import type { Run } from "./api.ts"
import { listedIn, needsYou, noProject, projectGroups, repoShort, runNote } from "./run-groups.ts"

let n = 0
function run(over: Partial<Run>): Run {
  n++
  return {
    id: `run-${n}`,
    owner: "Mira",
    image: "",
    runtime: "",
    state: "idle",
    turns: 1,
    keep: "7d",
    created: "2026-11-20T10:00:00Z",
    updated: `2026-11-20T10:${String(n).padStart(2, "0")}:00Z`,
    ...over,
  }
}

test("runNote names the state the group does not say, the repository and the pull request", () => {
  const pullRequest = { number: 482, url: "", title: "", state: "open" as const, opened: "" }
  assert.equal(runNote(run({})), "")
  assert.equal(runNote(run({ state: "running" })), "Starting the sandbox")
  assert.equal(runNote(run({ state: "failed", repo: { name: "acme/shop", branch: "x" } })), "Failed · shop")
  assert.equal(runNote(run({ container: "c", repo: { name: "acme/shop", branch: "x", pullRequest } })), "shop · #482")
  assert.equal(runNote(run({ state: "expired", expiredWhy: "kept for 7 days" })), "kept for 7 days")
})

const shop = { id: "p1", name: "Shop" }
const site = { id: "p2", name: "Site" }
const empty = { id: "p3", name: "Archive" }

test("runs go into their projects, the project touched last first", () => {
  const a = run({ title: "a", project: "p1" })
  const b = run({ title: "b", project: "p2" })
  const c = run({ title: "c" })
  // a project the person does not see counts as none
  const d = run({ title: "d", project: "p9" })
  const groups = projectGroups([shop, site, empty], [a, b, c, d])
  assert.deepEqual(groups.map((g) => g.label), ["Site", "Shop", "Archive", "No project"])
  assert.deepEqual(groups[3].runs.map((r) => r.title), ["d", "c"])
  assert.equal(groups[3].id, noProject)
  assert.deepEqual(groups[2], { id: "p3", label: "Archive", runs: [], total: 0, more: 0, waiting: 0 })
})

test("a run is listed in its project, if the person sees it", () => {
  const known = (id: string) => id === "p1"
  assert.equal(listedIn({ project: "p1" }, known), "p1")
  assert.equal(listedIn({ project: "p9" }, known), noProject)
  assert.equal(listedIn({}, known), noProject)
})

test("without runs outside the projects there is no No project", () => {
  assert.deepEqual(projectGroups([shop], [run({ project: "p1" })]).map((g) => g.id), ["p1"])
  assert.deepEqual(projectGroups([], []), [])
})

test("what needs the user comes first, then what works, then the newest resting runs", () => {
  const resting = Array.from({ length: 5 }, (_, i) => run({ title: `rest-${i}`, project: "p1" }))
  const working = run({ title: "working", project: "p1", state: "running", container: "c" })
  const waiting = run({ title: "waiting", project: "p1", state: "waiting", container: "c" })
  const [g] = projectGroups([shop], [waiting, ...resting, working])
  assert.deepEqual(g.runs.map((r) => r.title), ["waiting", "working", "rest-4", "rest-3", "rest-2"])
  assert.equal(g.total, 7)
  assert.equal(g.more, 2)
  assert.equal(g.waiting, 1)
})

test("active runs are never cut", () => {
  const working = Array.from({ length: 6 }, () => run({ project: "p1", state: "running", container: "c" }))
  const [g] = projectGroups([shop], [...working, run({ project: "p1" })], 0)
  assert.equal(g.runs.length, 6)
  assert.equal(g.more, 1)
})

test("needsYou lists the runs that wait, the newest first", () => {
  const old = run({ title: "old", state: "waiting", container: "c" })
  const idle = run({ title: "idle" })
  const fresh = run({ title: "fresh", state: "waiting", container: "c" })
  assert.deepEqual(needsYou([old, idle, fresh]).map((r) => r.title), ["fresh", "old"])
})

test("repoShort drops the owner", () => {
  assert.equal(repoShort("acme/shop"), "shop")
  assert.equal(repoShort("shop"), "shop")
})
