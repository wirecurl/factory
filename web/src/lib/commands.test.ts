import assert from "node:assert/strict"
import { test } from "node:test"

import { matchCommands, withSkills } from "./commands.ts"

const commands = [
  { name: "verifying-ui", description: "Opens the running app in a headless browser" },
  { name: "dataviz", description: "Charts and dashboards" },
  { name: "verifying-before-done" },
  { name: "update-config", description: "Configure the harness" },
  { name: "finishing-work", description: "Before committing or pushing" },
]
const names = (q: string) => matchCommands(commands, q).map((c) => c.name)

test("a bare slash offers every command in the agent's order", () => {
  assert.deepEqual(names(""), commands.map((c) => c.name))
})

test("names that start with the query come first", () => {
  assert.deepEqual(names("ver"), ["verifying-ui", "verifying-before-done"])
})

test("then a word in the name, then anywhere in it, then the description", () => {
  assert.deepEqual(names("d"), ["dataviz", "verifying-before-done", "update-config", "verifying-ui"])
})

test("the description is searched last", () => {
  assert.deepEqual(names("brow"), ["verifying-ui"])
  assert.deepEqual(names("con"), ["update-config"])
  assert.deepEqual(names("commit"), ["finishing-work"])
})

test("case does not matter", () => {
  assert.deepEqual(names("DATA"), ["dataviz"])
})

test("withSkills marks the skills the agent lists and adds the ones it does not", () => {
  const merged = withSkills([{ name: "compact" }, { name: "dataviz", description: "Charts" }], [
    { name: "dataviz", description: "Charts and dashboards" },
    { name: "release-notes", description: "Write the release notes" },
  ])
  assert.deepEqual(merged, [
    { name: "compact" },
    { name: "dataviz", description: "Charts", skill: true },
    { name: "release-notes", description: "Write the release notes", skill: true },
  ])
})
