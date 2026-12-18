import assert from "node:assert/strict"
import { test } from "node:test"

import type { Project } from "./api.ts"
import { changeOf, draftOf } from "./project-draft.ts"

const shop: Project = {
  id: "p1",
  name: "Shop",
  owner: "u1",
  members: ["u2"],
  repo: { name: "acme/shop", base: "main" },
  defaults: { profile: "w1" },
  runVisibility: "private",
  created: "",
  updated: "",
  people: [],
}

test("an untouched draft changes nothing", () => {
  assert.deepEqual(changeOf(shop, draftOf(shop)), {})
  assert.deepEqual(changeOf({ ...shop, repo: undefined, defaults: {} }, draftOf({ ...shop, repo: undefined, defaults: {} })), {})
})

test("only what changed is sent", () => {
  const d = draftOf(shop)
  assert.deepEqual(changeOf(shop, { ...d, name: "Store" }), { name: "Store" })
  assert.deepEqual(changeOf(shop, { ...d, members: ["u2", "u3"] }), { members: ["u2", "u3"] })
  assert.deepEqual(changeOf(shop, { ...d, runVisibility: "project" }), { runVisibility: "project" })
})

test("the repository goes with its branch, and without one when it is removed", () => {
  const d = draftOf(shop)
  assert.deepEqual(changeOf(shop, { ...d, repo: { repo: "acme/site", base: "" } }), { repo: "acme/site", base: "" })
  assert.deepEqual(changeOf(shop, { ...d, repo: { repo: "acme/shop", base: "dev" } }), { repo: "acme/shop", base: "dev" })
  assert.deepEqual(changeOf(shop, { ...d, repo: { repo: "", base: "main" } }), { repo: "", base: "" })
})

test("defaults left to the server are sent empty", () => {
  const d = draftOf(shop)
  assert.equal(d.profile, "w1")
  assert.equal(d.host, "auto")
  assert.deepEqual(changeOf(shop, { ...d, profile: "default" }), { defaults: { profile: "", host: "" } })
  assert.deepEqual(changeOf(shop, { ...d, host: "h1" }), { defaults: { profile: "w1", host: "h1" } })
})
