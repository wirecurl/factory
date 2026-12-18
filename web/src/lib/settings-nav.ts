// The pages of Settings, in groups. Settings is a mode of its own: its
// navigation takes the place of the sidebar. Search offers every page, so a
// page is added here once. A link is named like its page. See
// design/factory-ui-f/SPEC.md.

export interface SettingsLink {
  href: string
  title: string
  // what search also finds the page by
  words?: string
  // only admins see it
  admin?: boolean
}

export interface SettingsGroup {
  label: string
  links: SettingsLink[]
}

const groups: SettingsGroup[] = [
  {
    label: "You",
    links: [
      { href: "/settings/account", title: "Your account", words: "passkeys api keys sign out" },
      { href: "/settings/appearance", title: "Appearance", words: "theme dark light layout" },
      { href: "/settings/defaults", title: "Run defaults", words: "profile model new runs" },
    ],
  },
  {
    label: "Agents",
    links: [
      { href: "/settings/profiles", title: "Agent profiles", words: "model effort mode advisor worker" },
      { href: "/settings/library", title: "Skills and helpers", words: "instructions subagents" },
    ],
  },
  {
    label: "Connections",
    links: [
      { href: "/settings/credentials", title: "Credentials", words: "subscription api key usage limits" },
      { href: "/settings/git", title: "Git and GitHub", words: "repositories branches pull requests token" },
      { href: "/settings/integrations", title: "Integrations", words: "mcp webhooks" },
    ],
  },
  {
    label: "Infrastructure",
    links: [
      { href: "/settings/hosts", title: "Machines", words: "hosts join" },
      { href: "/settings/sandboxes", title: "Sandboxes", words: "lifetime idle timeout retention sleep cleanup garbage" },
      { href: "/settings/image", title: "Sandbox image", words: "environment build" },
      { href: "/settings/network", title: "Network", words: "egress allow destinations" },
    ],
  },
  {
    label: "Server",
    links: [
      { href: "/settings/operation", title: "Operation", words: "overview dashboard activity week usage", admin: true },
      { href: "/settings/people", title: "People and access", words: "members invitations", admin: true },
      { href: "/settings/domains", title: "Domains and HTTPS", words: "certificates previews" },
      { href: "/settings/server", title: "Server and updates", words: "version address channel" },
    ],
  },
]

// settingsNav is the navigation for a person: members do not see what only
// admins may open, and a group left empty is dropped.
export function settingsNav(admin: boolean): SettingsGroup[] {
  return groups
    .map((g) => ({ ...g, links: g.links.filter((l) => admin || !l.admin) }))
    .filter((g) => g.links.length > 0)
}

// The page Settings opens with on a wide screen.
export const settingsHome = groups[0].links[0].href

// activeSetting is the link a location belongs to: a page, or one beneath
// it such as a single host or profile.
export function activeSetting(location: string, nav: SettingsGroup[]): SettingsLink | undefined {
  return nav
    .flatMap((g) => g.links)
    .find((l) => location === l.href || location.startsWith(`${l.href}/`))
}
