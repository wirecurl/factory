import assert from "node:assert/strict"
import { test } from "node:test"

import { since } from "./since.ts"

const now = Date.parse("2026-11-20T12:00:00Z")
const before = (seconds: number) => new Date(now - seconds * 1000).toISOString()

test("since says an age in words", () => {
  const hour = 3600
  const day = 24 * hour
  assert.equal(since(before(20), now), "just now")
  assert.equal(since(before(12 * 60), now), "12 min")
  assert.equal(since(before(3 * hour), now), "3 h")
  assert.equal(since(before(day + hour), now), "yesterday")
  assert.equal(since(before(4 * day), now), "4 days")
  assert.equal(since(before(8 * day), now), "1 week")
  assert.equal(since(before(12 * day), now), "12 days")
  assert.equal(since(before(36 * day), now), "5 weeks")
})

test("since has nothing to say without a time, and does not count backwards", () => {
  assert.equal(since(undefined, now), "")
  assert.equal(since("not a date", now), "")
  assert.equal(since(before(-30), now), "just now")
})
