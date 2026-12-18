import assert from "node:assert/strict"
import { test } from "node:test"

import { areaOf, areas, crumbs, pageTitle, parentOf, stepBetween, tabOf, tabs } from "./nav.ts"
import { settingsHome, settingsNav } from "./settings-nav.ts"

test("the sidebar holds the work; Settings is no area beside it", () => {
  assert.deepEqual(areas.map((a) => a.title), ["Home", "Projects"])
})

test("a location belongs to one area", () => {
  assert.equal(areaOf("/"), "home")
  assert.equal(areaOf("/projects"), "projects")
  assert.equal(areaOf("/projects/p1"), "projects")
  // runs belong to the projects
  assert.equal(areaOf("/runs"), "projects")
  assert.equal(areaOf("/runs/abc"), "projects")
  assert.equal(areaOf("/settings"), "settings")
  assert.equal(areaOf("/settings/hosts/abc"), "settings")
  assert.equal(areaOf("/settings/profiles/new/advisor"), "settings")
  // a longer name is not the area whose address it starts with
  assert.equal(areaOf("/runs-and-more"), "home")
  assert.equal(areaOf("/wake/abc/3000"), "home")
})

test("Settings opens with the first of its pages", () => {
  assert.equal(settingsHome, settingsNav(false)[0].links[0].href)
})

test("crumbs lead from the area through the settings page to the object", () => {
  const name = (id: string) => ({ abc: "Fix the build", h1: "fab-02", p1: "Shop" })[id]
  const titles = (location: string) => crumbs(location, name).map((c) => c.title)
  assert.deepEqual(titles("/"), ["Home"])
  assert.deepEqual(titles("/projects"), ["Projects"])
  assert.deepEqual(titles("/projects/p1"), ["Projects", "Shop"])
  assert.deepEqual(titles("/projects/none"), ["Projects", "No project"])
  assert.deepEqual(titles("/runs"), ["All runs"])
  assert.deepEqual(titles("/settings"), ["Settings"])
  assert.deepEqual(titles("/settings/sandboxes"), ["Settings", "Sandboxes"])
  assert.deepEqual(titles("/settings/hosts/h1"), ["Settings", "Machines", "fab-02"])
  // an object nobody can name is not shown as its id
  assert.deepEqual(titles("/settings/profiles/p1x"), ["Settings", "Agent profiles"])
})

test("a run's crumbs go through its project", () => {
  const name = (id: string) => ({ abc: "Fix the build", p1: "Shop" })[id]
  const projectOf = (run: string) => ({ abc: "p1", def: "none" })[run]
  assert.deepEqual(crumbs("/runs/abc", name, projectOf), [
    { title: "Shop", href: "/projects/p1", area: "projects", id: "p1" },
    { title: "Fix the build", id: "abc" },
  ])
  assert.deepEqual(crumbs("/runs/abc/files", name, projectOf).map((c) => c.title), ["Shop", "Fix the build"])
  assert.deepEqual(crumbs("/runs/def", name, projectOf)[0], { title: "No project", href: "/projects/none", area: "projects", id: "none" })
  // a run not known yet leads to the projects
  assert.deepEqual(crumbs("/runs/xyz", name, projectOf), [{ title: "Projects", href: "/projects", area: "projects" }])
})

test("on a phone, a location belongs to one tab", () => {
  assert.deepEqual(tabs.map((t) => t.title), ["Needs you", "Projects", "New", "More"])
  assert.equal(tabOf("/needs"), "needs")
  assert.equal(tabOf("/"), "home")
  assert.equal(tabOf("/wake/abc/3000"), "home")
  assert.equal(tabOf("/runs/abc"), "projects")
  assert.equal(tabOf("/projects/p1"), "projects")
  assert.equal(tabOf("/settings/hosts/abc"), "settings")
  assert.equal(tabOf("/settings/git"), "settings")
})

test("on a phone, back leads from an object to its list and from a page to Settings", () => {
  for (const t of tabs) assert.equal(parentOf(t.href), undefined, t.href)
  assert.equal(parentOf("/runs/abc"), "/projects")
  assert.equal(parentOf("/projects/p1"), "/projects")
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
  assert.equal(pageTitle("/"), "Home")
  assert.equal(pageTitle("/needs"), "Needs you")
  assert.equal(pageTitle("/settings"), "Settings")
  assert.equal(pageTitle("/settings/hosts"), "Machines")
  assert.equal(pageTitle("/runs/abc", (id) => (id === "abc" ? "Fix the login" : undefined)), "Fix the login")
  // a run whose name is not known yet is named by its area, not its id
  assert.equal(pageTitle("/runs/abc"), "Projects")
  assert.equal(pageTitle("/projects"), "Projects")
  assert.equal(pageTitle("/wake/abc/3000"), "Waking up")
})

test("on a phone, a page deeper in a tab is pushed, one higher popped, another tab switched to", () => {
  assert.equal(stepBetween("/projects", "/projects/p1"), "push")
  assert.equal(stepBetween("/projects", "/runs/abc"), "push")
  assert.equal(stepBetween("/runs/abc", "/projects"), "pop")
  assert.equal(stepBetween("/settings", "/settings/credentials"), "push")
  assert.equal(stepBetween("/settings/hosts", "/settings/hosts/h1"), "push")
  assert.equal(stepBetween("/settings/hosts/h1", "/settings"), "pop")
  assert.equal(stepBetween("/settings/credentials", "/settings/network"), "switch")
  assert.equal(stepBetween("/runs/abc", "/settings/hosts/h1"), "switch")
  assert.equal(stepBetween("/", "/projects"), "switch")
  assert.equal(stepBetween("/needs", "/runs/abc"), "switch")
})
