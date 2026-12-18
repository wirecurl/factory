import assert from "node:assert/strict"
import { test } from "node:test"

import type { Profile } from "./api.ts"
import { defaultsChanged, defaultsFrom, defaultsOf, personalStart, profileChoice, profileModel, serverProfile } from "./run-defaults.ts"

const p = (id: string, config: Record<string, string>, def = false): Profile => ({ id, name: id, role: "worker", agent: "claude-code", default: def, config, created: "", updated: "" })
const workers = [p("build", { model: "opus", effort: "high" }, true), p("careful", { model: "opus" })]

test("saved defaults read as choices and back", () => {
  assert.deepEqual(defaultsOf(undefined, "model"), { profile: serverProfile, model: profileModel })
  const d = defaultsOf({ profile: "careful", config: { model: "sonnet" } }, "model")
  assert.deepEqual(d, { profile: "careful", model: "sonnet" })
  assert.deepEqual(defaultsFrom(d, "model"), { profile: "careful", config: { model: "sonnet" } })
  assert.deepEqual(defaultsFrom({ profile: serverProfile, model: profileModel }, "model"), { profile: undefined, config: undefined })
  assert.deepEqual(defaultsFrom(d, undefined), { profile: "careful", config: undefined })
  assert.equal(defaultsChanged(d, { ...d }), false)
  assert.equal(defaultsChanged(d, { ...d, model: profileModel }), true)
})

test("a profile removed since stands for the server's default", () => {
  assert.equal(profileChoice(workers, "gone")?.id, "build")
  assert.equal(profileChoice(workers, undefined)?.id, "build")
  assert.equal(profileChoice(workers, "careful")?.id, "careful")
})

test("a new run starts from the person's profile and model unless another profile is named", () => {
  const mine = { profile: "careful", config: { model: "sonnet" } }
  assert.deepEqual(personalStart(workers, undefined, mine), { profile: workers[1], config: { model: "sonnet" } })
  assert.deepEqual(personalStart(workers, "build", mine), { profile: workers[0], config: { model: "opus", effort: "high" } })
  assert.deepEqual(personalStart(workers, "careful", mine).config, { model: "sonnet" })
  assert.deepEqual(personalStart(workers, "gone", mine), { profile: workers[1], config: { model: "sonnet" } })
  // A model alone goes with the server's default profile.
  assert.deepEqual(personalStart(workers, undefined, { config: { model: "haiku" } }).config, { model: "haiku", effort: "high" })
  assert.deepEqual(personalStart(workers, undefined, undefined), { profile: workers[0], config: { model: "opus", effort: "high" } })
})
