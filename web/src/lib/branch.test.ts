import assert from "node:assert/strict"
import { test } from "node:test"

import { branchSummary, needsPush } from "./branch.ts"

const commit = { sha: "abc", subject: "s", author: "a", time: "2026-11-21T10:00:00Z" }
const base = { ahead: 0, behind: 0, pushed: false, unpushed: 0, changeCount: 0, commits: [] as (typeof commit)[] }

test("a fresh branch has no commits yet", () => {
  assert.equal(branchSummary(base), "no commits yet")
  assert.equal(needsPush(base), false)
})

test("commits that GitHub does not have", () => {
  const st = { ...base, ahead: 2, commits: [commit, commit] }
  assert.equal(branchSummary(st), "2 commits ahead · not pushed yet")
  assert.equal(needsPush(st), true)
})

test("a pushed branch with newer commits", () => {
  const st = { ...base, ahead: 3, pushed: true, unpushed: 1, commits: [commit, commit, commit] }
  assert.equal(branchSummary(st), "3 commits ahead · 1 not pushed")
  assert.equal(needsPush(st), true)
})

test("everything on GitHub", () => {
  const st = { ...base, ahead: 1, pushed: true, commits: [commit] }
  assert.equal(branchSummary(st), "1 commit ahead · pushed")
  assert.equal(needsPush(st), false)
})

test("uncommitted files come first, behind comes last", () => {
  const st = { ...base, ahead: 1, behind: 4, pushed: true, changeCount: 1, commits: [commit] }
  assert.equal(branchSummary(st), "1 uncommitted file · 1 commit ahead · pushed · 4 behind")
})
