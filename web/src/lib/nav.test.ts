import assert from "node:assert/strict"
import { test } from "node:test"

import { areaOf, areas, crumbs, pageTitle, parentOf, stepBetween, tabOf, tabs } from "./nav.ts"
import { settingsHome, settingsNav } from "./settings-nav.ts"

test("the sidebar holds the work; Settings is no area beside it", () => {
  assert.deepEqual(areas.map((a) => a.title), ["Overview", "Runs"])
})

test("a location belongs to one area", () => {
  assert.equal(areaOf("/"), "overview")
  assert.equal(areaOf("/runs"), "runs")
  assert.equal(areaOf("/runs/abc"), "runs")
  assert.equal(areaOf("/settings"), "settings")
  assert.equal(areaOf("/settings/hosts/abc"), "settings")
  assert.equal(areaOf("/settings/profiles/new/advisor"), "settings")
  // a longer name is not the area whose address it starts with
  assert.equal(areaOf("/runs-and-more"), "overview")
  assert.equal(areaOf("/wake/abc/3000"), "overview")
})

test("Settings opens with the first of its pages", () => {
  assert.equal(settingsHome, settingsNav(false)[0].links[0].href)
})

test("crumbs lead from the area through the settings page to the object", () => {
  const name = (id: string) => ({ abc: "Fix the build", h1: "fab-02" })[id]
  const titles = (location: string) => crumbs(location, name).map((c) => c.title)
  assert.deepEqual(titles("/"), ["Overview"])
  assert.deepEqual(titles("/runs"), ["Runs"])
  assert.deepEqual(titles("/runs/abc"), ["Runs", "Fix the build"])
  assert.deepEqual(titles("/runs/abc/files"), ["Runs", "Fix the build"])
  assert.deepEqual(titles("/settings"), ["Settings"])
  assert.deepEqual(titles("/settings/sandboxes"), ["Settings", "Sandboxes"])
  assert.deepEqual(titles("/settings/hosts/h1"), ["Settings", "Machines", "fab-02"])
  // an object nobody can name is not shown as its id
  assert.deepEqual(titles("/settings/profiles/p1"), ["Settings", "Agent profiles"])
  // the area carries its id for the icon, the object its own
  assert.deepEqual(crumbs("/runs/abc", name), [
    { title: "Runs", href: "/runs", area: "runs" },
    { title: "Fix the build", id: "abc" },
  ])
})

test("on a phone, a location belongs to one tab", () => {
  assert.deepEqual(tabs.map((t) => t.id), ["overview", "runs", "settings"])
  assert.equal(tabOf("/"), "overview")
  assert.equal(tabOf("/wake/abc/3000"), "overview")
  assert.equal(tabOf("/runs/abc"), "runs")
  assert.equal(tabOf("/settings/hosts/abc"), "settings")
  assert.equal(tabOf("/settings/git"), "settings")
})

test("on a phone, back leads from an object to its list and from a page to Settings", () => {
  for (const t of tabs) assert.equal(parentOf(t.href), undefined, t.href)
  assert.equal(parentOf("/runs/abc"), "/runs")
  assert.equal(parentOf("/settings/hosts/abc"), "/settings/hosts")
  assert.equal(parentOf("/settings/profiles/abc"), "/settings/profiles")
  assert.equal(parentOf("/settings/profiles/new/advisor"), "/settings/profiles")
  assert.equal(parentOf("/settings/hosts"), "/settings")
  assert.equal(parentOf("/settings/credentials"), "/settings")
  // a longer name is not the page whose address it starts with
  assert.equal(parentOf("/settings/hosts-and-more"), "/settings")
  assert.equal(parentOf("/wake/abc/3000"), "/")
})

test("on a phone, the bar at the top names the page", () => {
  assert.equal(pageTitle("/"), "Overview")
  assert.equal(pageTitle("/settings"), "Settings")
  assert.equal(pageTitle("/settings/hosts"), "Machines")
  assert.equal(pageTitle("/runs/abc", (id) => (id === "abc" ? "Fix the login" : undefined)), "Fix the login")
  // a run whose name is not known yet is named by its area, not its id
  assert.equal(pageTitle("/runs/abc"), "Runs")
  assert.equal(pageTitle("/wake/abc/3000"), "Waking up")
})

test("on a phone, a page deeper in a tab is pushed, one higher popped, another tab switched to", () => {
  assert.equal(stepBetween("/runs", "/runs/abc"), "push")
  assert.equal(stepBetween("/runs/abc", "/runs"), "pop")
  assert.equal(stepBetween("/settings", "/settings/credentials"), "push")
  assert.equal(stepBetween("/settings/hosts", "/settings/hosts/h1"), "push")
  assert.equal(stepBetween("/settings/hosts/h1", "/settings"), "pop")
  assert.equal(stepBetween("/settings/credentials", "/settings/network"), "switch")
  assert.equal(stepBetween("/runs/abc", "/settings/hosts/h1"), "switch")
  assert.equal(stepBetween("/", "/runs"), "switch")
})
