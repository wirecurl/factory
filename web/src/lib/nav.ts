// The primary navigation: the areas of Factory, in four groups. Runs,
// profiles, machines, network and credentials are equal entries; there is no
// settings dump. The second navigation takes its content from the area that
// is open. See design/factory-ui-e/SPEC.md.

import { settingsNav, type SettingsGroup } from "./settings-nav.ts"

export type AreaId =
  | "overview"
  | "runs"
  | "repositories"
  | "profiles"
  | "skills"
  | "machines"
  | "image"
  | "network"
  | "credentials"
  | "members"
  | "settings"

export interface Area {
  id: AreaId
  title: string
  href: string
  // only admins see it
  admin?: boolean
}

export interface AreaGroup {
  label: string
  areas: Area[]
}

const groups: AreaGroup[] = [
  {
    label: "Work",
    areas: [
      { id: "overview", title: "Overview", href: "/" },
      { id: "runs", title: "Runs", href: "/runs" },
      { id: "repositories", title: "Repositories", href: "/settings/git" },
    ],
  },
  {
    label: "Agents",
    areas: [
      { id: "profiles", title: "Profiles", href: "/settings/profiles" },
      { id: "skills", title: "Skills", href: "/settings/library" },
    ],
  },
  {
    label: "Infrastructure",
    areas: [
      { id: "machines", title: "Machines", href: "/settings/hosts" },
      { id: "image", title: "Sandbox image", href: "/settings/image" },
      { id: "network", title: "Network", href: "/settings/network" },
    ],
  },
  {
    label: "Organization",
    areas: [
      { id: "credentials", title: "Credentials", href: "/settings/credentials" },
      { id: "members", title: "Members", href: "/settings/people", admin: true },
      { id: "settings", title: "Settings", href: "/settings" },
    ],
  },
]

// primaryNav is the navigation for a person: members do not see what only
// admins may open.
export function primaryNav(admin: boolean): AreaGroup[] {
  return groups.map((g) => ({ ...g, areas: g.areas.filter((a) => admin || !a.admin) }))
}

const areas = groups.flatMap((g) => g.areas)

function beneath(location: string, href: string): boolean {
  return location === href || location.startsWith(`${href}/`)
}

// areaOf is the area a location belongs to. A settings page that is no area
// of its own belongs to Settings; anything unknown to the overview.
export function areaOf(location: string): AreaId {
  if (location === "/") return "overview"
  const own = areas.find((a) => a.id !== "overview" && a.id !== "settings" && beneath(location, a.href))
  if (own) return own.id
  return beneath(location, "/settings") ? "settings" : "overview"
}

// settingsPages are the pages left to Settings: those of the settings that
// are no area of their own. A group left empty is dropped.
export function settingsPages(admin: boolean): SettingsGroup[] {
  const taken = new Set(areas.map((a) => a.href))
  return settingsNav(admin)
    .map((g) => ({ ...g, links: g.links.filter((l) => !taken.has(l.href)) }))
    .filter((g) => g.links.length > 0)
}

// The page Settings opens with.
export const settingsHome = settingsPages(true)[0].links[0].href

// What the second navigation shows for an area. The sandbox image is listed
// with the machines and the skills with the profiles. Areas whose objects
// have no list of their own yet keep the runs in reach.
export type SecondNav = "runs" | "machines" | "profiles" | "settings"

export function secondNavOf(area: AreaId): SecondNav {
  switch (area) {
    case "machines":
    case "image":
      return "machines"
    case "profiles":
    case "skills":
      return "profiles"
    case "settings":
      return "settings"
    default:
      return "runs"
  }
}

export interface Crumb {
  title: string
  href?: string
  // the area this crumb is, for its icon
  area?: AreaId
  // the object this crumb names, such as a run
  id?: string
}

// crumbs is the way to a location: its area, and the page or object beneath
// it. Factory itself is no step; the navigation says where one is. An
// object is named by what `name` knows of its id; one it does not know is
// left out rather than shown as an id.
export function crumbs(location: string, name: (id: string) => string | undefined = () => undefined): Crumb[] {
  const id = areaOf(location)
  const area = areas.find((a) => a.id === id)!
  const path: Crumb[] = [{ title: area.title, href: area.href, area: id }]
  if (id === "settings") {
    const page = settingsNav(true).flatMap((g) => g.links).find((l) => beneath(location, l.href))
    if (page) path.push({ title: page.title, href: page.href })
    return path
  }
  if (location !== area.href && beneath(location, area.href)) {
    const object = location.slice(area.href.length + 1).split("/")[0]
    const title = name(object)
    if (title) path.push({ title, id: object })
  }
  return path
}
