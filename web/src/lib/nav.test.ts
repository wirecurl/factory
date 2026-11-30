import assert from "node:assert/strict"
import { test } from "node:test"

import { areaOf, crumbs, primaryNav, secondNavOf, settingsHome, settingsPages } from "./nav.ts"
import { settingsNav } from "./settings-nav.ts"

test("the primary navigation has four groups, and members do not see Members", () => {
  assert.deepEqual(primaryNav(true).map((g) => g.label), ["Work", "Agents", "Infrastructure", "Organization"])
  const titles = (admin: boolean) => primaryNav(admin).flatMap((g) => g.areas.map((a) => a.title))
  assert.ok(titles(true).includes("Members"))
  assert.ok(!titles(false).includes("Members"))
  assert.ok(titles(false).includes("Settings"))
})

test("a location belongs to one area", () => {
  assert.equal(areaOf("/"), "overview")
  assert.equal(areaOf("/runs"), "runs")
  assert.equal(areaOf("/runs/abc"), "runs")
  assert.equal(areaOf("/settings/hosts/abc"), "machines")
  assert.equal(areaOf("/settings/profiles/new/advisor"), "profiles")
  assert.equal(areaOf("/settings/git"), "repositories")
  // a settings page that is no area of its own
  assert.equal(areaOf("/settings/lifetimes"), "settings")
  assert.equal(areaOf("/settings"), "settings")
  // a longer name is not the area whose address it starts with
  assert.equal(areaOf("/settings/hosts-and-more"), "settings")
  assert.equal(areaOf("/wake/abc/3000"), "overview")
})

test("Settings keeps the pages that are no area, and every page is reachable", () => {
  const left = settingsPages(true).flatMap((g) => g.links.map((l) => l.href))
  assert.ok(left.includes("/settings/lifetimes"))
  assert.ok(!left.includes("/settings/hosts"))
  assert.ok(left.includes(settingsHome))
  const inAreas = primaryNav(true).flatMap((g) => g.areas.map((a) => a.href))
  for (const l of settingsNav(true).flatMap((g) => g.links)) {
    assert.ok(left.includes(l.href) || inAreas.includes(l.href), l.href)
  }
})

test("the second navigation follows the area", () => {
  assert.equal(secondNavOf("overview"), "runs")
  assert.equal(secondNavOf("machines"), "machines")
  assert.equal(secondNavOf("profiles"), "profiles")
  // listed with the machines and with the profiles
  assert.equal(secondNavOf("image"), "machines")
  assert.equal(secondNavOf("skills"), "profiles")
  assert.equal(secondNavOf("settings"), "settings")
  // areas without a list of their own keep the runs in reach
  assert.equal(secondNavOf("credentials"), "runs")
})

test("crumbs lead from the area to the object", () => {
  const name = (id: string) => (id === "abc" ? "Fix the build" : undefined)
  const titles = (location: string) => crumbs(location, name).map((c) => c.title)
  assert.deepEqual(titles("/"), ["Overview"])
  assert.deepEqual(titles("/runs"), ["Runs"])
  assert.deepEqual(titles("/runs/abc"), ["Runs", "Fix the build"])
  assert.deepEqual(titles("/runs/abc/files"), ["Runs", "Fix the build"])
  // an object nobody can name is not shown as its id
  assert.deepEqual(titles("/settings/profiles/p1"), ["Profiles"])
  assert.deepEqual(titles("/settings/lifetimes"), ["Settings", "Lifetime defaults"])
  // the area carries its id for the icon, the object its own
  assert.deepEqual(crumbs("/runs/abc", name), [
    { title: "Runs", href: "/runs", area: "runs" },
    { title: "Fix the build", id: "abc" },
  ])
})
