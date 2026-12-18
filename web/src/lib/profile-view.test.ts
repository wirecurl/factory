import assert from "node:assert/strict"
import { test } from "node:test"

import type { Profile, Run } from "./api.ts"
import { ago, ownersOf, preview, rulesNote, runsOf, runsTabLabel, startedThisWeek, switchable, usageLabel, workingNow } from "./profile-view.ts"

const now = Date.parse("2026-11-20T12:00:00Z")
const before = (hours: number) => new Date(now - hours * 3600 * 1000).toISOString()

const run = (o: Partial<Run>): Run => ({
  id: "r", owner: "andreas", image: "", runtime: "", state: "idle", turns: 1, keep: "", created: before(1), updated: before(1), ...o,
})

test("runsOf finds the runs a worker started and the runs an advisor reads along, latest first", () => {
  const runs = [
    run({ id: "a", profile: "w1", updated: before(5) }),
    run({ id: "b", profile: "w1", roles: { advisor: "adv" }, updated: before(1) }),
    run({ id: "c", profile: "w2", roles: { advisor: "adv" }, updated: before(3) }),
  ]
  assert.deepEqual(runsOf({ id: "w1", role: "worker" }, runs).map((r) => r.id), ["b", "a"])
  assert.deepEqual(runsOf({ id: "adv", role: "advisor" }, runs).map((r) => r.id), ["b", "c"])
  assert.deepEqual(runsOf({ id: "adv", role: "worker" }, runs), [])
})

test("switchable offers the worker profiles of the run's agent, and any when its profile is gone", () => {
  const p = (id: string, agent: string, role: Profile["role"] = "worker"): Profile => ({ id, name: id, role, agent, default: false, changed: false, created: "", updated: "" })
  const all = [p("build", "claude-code"), p("careful", "claude-code"), p("codex", "codex"), p("look", "claude-code", "advisor")]
  assert.deepEqual(switchable(all, "build").map((x) => x.id), ["build", "careful"])
  assert.deepEqual(switchable(all, "codex").map((x) => x.id), ["codex"])
  assert.deepEqual(switchable(all, "deleted").map((x) => x.id), ["build", "careful", "codex"])
  assert.deepEqual(switchable(all, undefined).map((x) => x.id), ["build", "careful", "codex"])
})

test("startedThisWeek counts the runs created in the last seven days", () => {
  const runs = [run({ id: "new", created: before(2) }), run({ id: "six", created: before(6 * 24) }), run({ id: "old", created: before(8 * 24) }), run({ id: "bad", created: "" })]
  assert.deepEqual(startedThisWeek(runs, now).map((r) => r.id), ["new", "six"])
})

test("workingNow counts the runs at work, as the navigation does", () => {
  const runs = [run({ state: "running", container: "c" }), run({ state: "running" }), run({ state: "waiting", container: "c" }), run({ state: "idle", container: "c" })]
  assert.equal(workingNow(runs).length, 2)
})

test("ownersOf names the people behind the runs, the busiest first", () => {
  const runs = [
    run({ owner: "mara", updated: before(1) }),
    run({ owner: "jonas", updated: before(9) }),
    run({ owner: "jonas", updated: before(2) }),
    run({ owner: "" }),
  ]
  const owners = ownersOf(runs)
  assert.deepEqual(owners.map((o) => [o.name, o.runs]), [["jonas", 2], ["mara", 1], ["someone", 1]])
  assert.equal(owners[0].last, before(2))
})

test("usageLabel says only what the profile is used for", () => {
  assert.equal(usageLabel({ role: "worker", default: true }, 3), "Default for new runs")
  assert.equal(usageLabel({ role: "worker", default: false }, 1), "Used by 1 run now")
  assert.equal(usageLabel({ role: "worker", default: false }, 4), "Used by 4 runs now")
  assert.equal(usageLabel({ role: "worker", default: false }, 0), undefined)
  assert.equal(usageLabel({ role: "advisor", default: true }, 0), "Default advisor")
  assert.equal(usageLabel({ role: "advisor", default: false }, 2), "Advisor")
})

test("runsTabLabel counts this week's runs, else all of them", () => {
  assert.equal(runsTabLabel(12, 7), "Runs · 7 this week")
  assert.equal(runsTabLabel(12, 0), "Runs · 12")
  assert.equal(runsTabLabel(0, 0), "Runs")
})

test("summaries keep a long field to one line", () => {
  assert.equal(preview("Follow CONTRIBUTING.md.\n\n  Work test first.\nAsk before migrations."), "Follow CONTRIBUTING.md. Work test first.")
  assert.equal(preview(undefined), "")
  assert.equal(rulesNote([], "Nothing"), "Nothing")
  assert.equal(rulesNote(["Bash(pnpm test:*)"], "Nothing"), "Bash(pnpm test:*)")
  assert.equal(rulesNote(["Bash(pnpm test:*)", "Edit(src/**)", "WebFetch"], "Nothing"), "Bash(pnpm test:*) and 2 more")
})

test("ago says when a change happened", () => {
  assert.equal(ago(before(0.001), now), "just now")
  assert.equal(ago(before(3), now), "3 h ago")
  assert.equal(ago(before(25), now), "yesterday")
  assert.equal(ago(before(3 * 24), now), "3 days ago")
  assert.equal(ago(undefined, now), "")
})
