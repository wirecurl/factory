// The navigation: the sidebar holds the work, Settings is a mode of its own
// whose navigation takes the sidebar's place. See
// design/factory-ui-f/SPEC.md.

import { activeSetting, settingsNav } from "./settings-nav.ts"

export type AreaId = "home" | "projects" | "settings"

export interface Area {
  id: AreaId
  title: string
  href: string
}

// The areas of the sidebar; Settings sits at its foot. Runs belong to the
// projects.
export const areas: Area[] = [
  { id: "home", title: "Home", href: "/" },
  { id: "projects", title: "Projects", href: "/projects" },
]

export const settingsArea: Area = { id: "settings", title: "Settings", href: "/settings" }

function beneath(location: string, href: string): boolean {
  return location === href || location.startsWith(`${href}/`)
}

// areaOf is the area a location belongs to; anything unknown to Home.
export function areaOf(location: string): AreaId {
  if (beneath(location, "/projects") || beneath(location, "/runs")) return "projects"
  if (beneath(location, "/settings")) return "settings"
  return "home"
}

export interface Crumb {
  title: string
  href?: string
  // the area this crumb is, for its icon
  area?: AreaId
  // the object this crumb names, such as a run
  id?: string
}

// The page of the runs without a project.
export const noProjectHref = "/projects/none"

// The page of the runs that wait for the user.
export const needsHref = "/needs"

// crumbs is the way to a location: its area, the settings page, and the
// object beneath it; a run goes through its project. Factory itself is no
// step; the navigation says where one is. An object is named by what `name`
// knows of its id; one it does not know is left out rather than shown as
// an id. projectOf says which project a run is in, "none" for none.
export function crumbs(
  location: string,
  name: (id: string) => string | undefined = () => undefined,
  projectOf: (run: string) => string | undefined = () => undefined,
): Crumb[] {
  const id = areaOf(location)
  const area = id === "settings" ? settingsArea : areas.find((a) => a.id === id)!
  if (location === "/runs") return [{ title: "All runs", href: "/runs", area: id }]
  if (location === needsHref) return [{ title: "Needs you", href: needsHref }]
  if (beneath(location, "/runs")) {
    const run = location.split("/")[2]
    const project = projectOf(run)
    const title = project === "none" ? "No project" : project && name(project)
    const path: Crumb[] = [title ? { title, href: `/projects/${project}`, area: id, id: project } : { title: area.title, href: area.href, area: id }]
    const runTitle = name(run)
    return runTitle ? [...path, { title: runTitle, id: run }] : path
  }
  const path: Crumb[] = [{ title: area.title, href: area.href, area: id }]
  if (location === noProjectHref) return [...path, { title: "No project", id: "none" }]
  let parent = area.href
  if (id === "settings") {
    const page = activeSetting(location, settingsNav(true))
    if (!page) return path
    path.push({ title: page.title, href: page.href })
    parent = page.href
  }
  if (location !== parent && beneath(location, parent)) {
    const object = location.slice(parent.length + 1).split("/")[0]
    const title = name(object)
    if (title) path.push({ title, id: object })
  }
  return path
}

// The phone layout has no navigation columns. A tab bar at the bottom holds
// what needs the user, the projects, a new run and the rest, Settings; a
// bar at the top leads back up. Home is where a new run starts.
export type Tab = AreaId | "needs"

export interface TabLink {
  id: Tab
  title: string
  href: string
}

export const tabs: TabLink[] = [
  { id: "needs", title: "Needs you", href: needsHref },
  { id: "projects", title: "Projects", href: "/projects" },
  { id: "home", title: "New", href: "/" },
  { id: "settings", title: "More", href: settingsArea.href },
]

export function tabOf(location: string): Tab {
  return location === needsHref ? "needs" : areaOf(location)
}

// Pages beneath a settings page that lead back to it rather than to the
// list of settings: a single machine to the machines.
const nested = ["/settings/hosts", "/settings/profiles"]

// parentOf is where the back button of the phone layout leads: from an
// object to its list, from a settings page to Settings. A tab's own page
// has no parent.
export function parentOf(location: string): string | undefined {
  if (tabs.some((t) => t.href === location)) return undefined
  switch (tabOf(location)) {
    case "projects":
      return "/projects"
    case "settings":
      return nested.find((h) => location !== h && beneath(location, h)) ?? settingsArea.href
    default:
      return "/"
  }
}

// pageTitle names a location in the bar at the top of the phone layout: the
// last step of its way, or the tab it is.
export function pageTitle(location: string, name: (id: string) => string | undefined = () => undefined): string {
  if (beneath(location, "/wake")) return "Waking up"
  return crumbs(location, name).at(-1)!.title
}

// depth is how far a location lies beneath its tab: 0 for the tab's own
// page, 1 for a page or object of it, 2 for an object of a settings page.
function depth(location: string): number {
  let n = 0
  for (let at = parentOf(location); at; at = parentOf(at)) n++
  return n
}

// A step from one page to the next on a phone: deeper into the same tab,
// back up in it, or over to another tab.
export type Step = "push" | "pop" | "switch"

export function stepBetween(from: string, to: string): Step {
  if (tabOf(from) !== tabOf(to)) return "switch"
  const d = depth(to) - depth(from)
  return d > 0 ? "push" : d < 0 ? "pop" : "switch"
}
