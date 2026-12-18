import assert from "node:assert/strict"
import { test } from "node:test"

import { activeSetting, settingsNav } from "./settings-nav.ts"

test("Settings has five groups, from the person to the server", () => {
  assert.deepEqual(settingsNav(true).map((g) => g.label), ["You", "Agents", "Connections", "Infrastructure", "Server"])
})

test("members do not see what only admins may open", () => {
  const titles = (admin: boolean) => settingsNav(admin).flatMap((g) => g.links.map((l) => l.title))
  assert.ok(titles(true).includes("People and access"))
  assert.ok(!titles(false).includes("People and access"))
  assert.ok(titles(true).includes("Operation"))
  assert.ok(!titles(false).includes("Operation"))
  assert.ok(titles(false).includes("Your account"))
  assert.ok(titles(false).includes("Run defaults"))
})

test("every page is listed once", () => {
  const hrefs = settingsNav(true).flatMap((g) => g.links.map((l) => l.href))
  assert.equal(new Set(hrefs).size, hrefs.length)
})

test("a page beneath a link belongs to that link", () => {
  const nav = settingsNav(true)
  assert.equal(activeSetting("/settings/hosts", nav)?.title, "Machines")
  assert.equal(activeSetting("/settings/hosts/abc", nav)?.title, "Machines")
  assert.equal(activeSetting("/settings/profiles/new/advisor", nav)?.title, "Agent profiles")
  assert.equal(activeSetting("/settings", nav), undefined)
  // a longer name is not the page whose name it starts with
  assert.equal(activeSetting("/settings/hosts-and-more", nav), undefined)
})
