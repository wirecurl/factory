import assert from "node:assert/strict"
import { test } from "node:test"

import type { Run } from "./api.ts"
import { inScope, repoShort, runNote, sidebarGroups } from "./run-groups.ts"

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

test("by status: one group per state, what needs the user first", () => {
  const idle = run({ title: "idle", container: "c" })
  const waiting = run({ title: "waiting", state: "waiting", container: "c" })
  const working = run({ title: "working", state: "running", container: "c" })
  const starting = run({ title: "starting", state: "running" })
  const failed = run({ title: "failed", state: "failed" })
  const asleep = run({ title: "asleep" })
  const expired = run({ title: "expired", state: "expired" })
  const groups = sidebarGroups([idle, waiting, working, starting, failed, asleep, expired], "status")
  assert.deepEqual(groups.map((g) => [g.label, g.runs.map((r) => r.title)]), [
    ["Needs you", ["waiting"]],
    // newest first
    ["Active", ["starting", "working"]],
    ["Ready", ["idle"]],
    ["Stopped", ["failed"]],
    ["Asleep", ["asleep"]],
    ["Expired", ["expired"]],
  ])
})

test("by status: a state that explains itself once carries a hint", () => {
  const groups = sidebarGroups([run({}), run({ state: "expired" }), run({ container: "c" })], "status")
  assert.deepEqual(groups.map((g) => [g.id, g.hint]), [["ready", undefined], ["asleep", "wake with a message"], ["expired", "read-only"]])
})

test("by status: the rest is cut after forty, and each group says how many it has", () => {
  const working = Array.from({ length: 45 }, () => run({ state: "running", container: "c" }))
  const asleep = Array.from({ length: 38 }, () => run({}))
  const expired = Array.from({ length: 5 }, () => run({ state: "expired" }))
  const groups = sidebarGroups([...working, ...asleep, ...expired], "status")
  assert.deepEqual(groups.map((g) => [g.id, g.runs.length, g.total, g.more]), [
    // what works is never cut
    ["active", 45, 45, 0],
    ["asleep", 38, 38, 0],
    ["expired", 2, 5, 3],
  ])
})

test("a list that is the only one of the runs, as on a phone, cuts nothing", () => {
  const asleep = Array.from({ length: 38 }, () => run({}))
  const expired = Array.from({ length: 5 }, () => run({ state: "expired" }))
  const groups = sidebarGroups([...asleep, ...expired], "status", Infinity)
  assert.deepEqual(groups.map((g) => [g.id, g.runs.length, g.more]), [["asleep", 38, 0], ["expired", 5, 0]])
})

test("by status: groups without runs are left out", () => {
  assert.deepEqual(sidebarGroups([], "status"), [])
})

test("runNote names the state the group does not say, the repository and the pull request", () => {
  const pullRequest = { number: 482, url: "", title: "", state: "open" as const, opened: "" }
  assert.equal(runNote(run({})), "")
  assert.equal(runNote(run({ state: "running" })), "Starting the sandbox")
  assert.equal(runNote(run({ state: "failed", repo: { name: "acme/shop", branch: "x" } })), "Failed · shop")
  assert.equal(runNote(run({ container: "c", repo: { name: "acme/shop", branch: "x", pullRequest } })), "shop · #482")
  assert.equal(runNote(run({ state: "expired", expiredWhy: "kept for 7 days" })), "kept for 7 days")
})

test("by repository: one group per repository, the one touched last first", () => {
  const a = run({ title: "a", repo: { name: "acme/shop", branch: "x" } })
  const b = run({ title: "b", repo: { name: "acme/api", branch: "y" } })
  const c = run({ title: "c" })
  const d = run({ title: "d", repo: { name: "acme/shop", branch: "z" }, state: "waiting", container: "c" })
  const groups = sidebarGroups([a, b, c, d], "repository")
  assert.deepEqual(groups.map((g) => g.label), ["shop", "api", "No repository"])
  // what needs the user is on top of its group
  assert.deepEqual(groups[0].runs.map((r) => r.title), ["d", "a"])
})

test("by repository: active runs are never cut", () => {
  const repo = { name: "acme/shop", branch: "x" }
  const working = Array.from({ length: 6 }, () => run({ repo, state: "running", container: "c" }))
  const resting = Array.from({ length: 10 }, () => run({ repo }))
  const [g] = sidebarGroups([...working, ...resting], "repository")
  assert.equal(g.runs.length, 14)
  assert.equal(g.more, 2)
})

test("inScope keeps one person's runs, whatever the case of the name", () => {
  const mine = run({ owner: "mira" })
  const theirs = run({ owner: "Jo" })
  assert.deepEqual(inScope([mine, theirs], "mine", "Mira"), [mine])
  assert.deepEqual(inScope([mine, theirs], "everyone", "Mira"), [mine, theirs])
  // without a name there is nothing to narrow down to
  assert.deepEqual(inScope([mine, theirs], "mine", ""), [mine, theirs])
})

test("repoShort drops the owner", () => {
  assert.equal(repoShort("acme/shop"), "shop")
  assert.equal(repoShort("shop"), "shop")
})
