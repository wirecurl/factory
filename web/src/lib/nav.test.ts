import assert from "node:assert/strict"
import { test } from "node:test"

import { areaOf, crumbs, moreHref, pageTitle, parentOf, primaryNav, secondNavOf, settingsHome, settingsPages, stepBetween, tabOf, tabs } from "./nav.ts"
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

test("on a phone, a location belongs to one tab", () => {
  assert.equal(tabOf("/"), "overview")
  assert.equal(tabOf("/wake/abc/3000"), "overview")
  assert.equal(tabOf("/runs"), "runs")
  assert.equal(tabOf("/runs/abc"), "runs")
  assert.equal(tabOf("/settings/hosts"), "machines")
  assert.equal(tabOf("/settings/hosts/abc"), "machines")
  assert.equal(tabOf("/settings/profiles/new/worker"), "profiles")
  assert.equal(tabOf("/more"), "more")
  // areas without a tab of their own are reached through More
  assert.equal(tabOf("/settings/git"), "more")
  assert.equal(tabOf("/settings/image"), "more")
  assert.equal(tabOf("/settings/lifetimes"), "more")
  assert.equal(tabOf("/settings/hosts-and-more"), "more")
})

test("on a phone, back leads from an object to its list and from a page to More", () => {
  for (const t of tabs) assert.equal(parentOf(t.href), undefined, t.href)
  assert.equal(parentOf("/runs/abc"), "/runs")
  assert.equal(parentOf("/settings/hosts/abc"), "/settings/hosts")
  assert.equal(parentOf("/settings/profiles/abc"), "/settings/profiles")
  assert.equal(parentOf("/settings/profiles/new/advisor"), "/settings/profiles")
  assert.equal(parentOf("/settings/credentials"), moreHref)
  assert.equal(parentOf("/settings"), moreHref)
  assert.equal(parentOf("/wake/abc/3000"), "/")
})

test("on a phone, the bar at the top names the page", () => {
  assert.equal(pageTitle("/"), "Overview")
  assert.equal(pageTitle("/more"), "More")
  assert.equal(pageTitle("/settings/hosts"), "Machines")
  assert.equal(pageTitle("/runs/abc", (id) => (id === "abc" ? "Fix the login" : undefined)), "Fix the login")
  // a run whose name is not known yet is named by its area, not its id
  assert.equal(pageTitle("/runs/abc"), "Runs")
  assert.equal(pageTitle("/settings/credentials"), "Credentials")
  assert.equal(pageTitle("/settings/lifetimes"), settingsNav(true).flatMap((g) => g.links).find((l) => l.href === "/settings/lifetimes")!.title)
})

test("on a phone, a page deeper in a tab is pushed, one higher popped, another tab switched to", () => {
  assert.equal(stepBetween("/runs", "/runs/abc"), "push")
  assert.equal(stepBetween("/runs/abc", "/runs"), "pop")
  assert.equal(stepBetween("/more", "/settings/credentials"), "push")
  assert.equal(stepBetween("/settings/credentials", "/settings/network"), "switch")
  assert.equal(stepBetween("/runs/abc", "/settings/hosts/h1"), "switch")
  assert.equal(stepBetween("/", "/runs"), "switch")
})
