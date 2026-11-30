// The pages under /settings, in groups. Search offers them all, so a page
// is added here once. Which of them are areas of the primary navigation and
// which stay under Settings is said in nav.ts. A link is named like its page.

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
    label: "Agents",
    links: [
      { href: "/settings/profiles", title: "Agent profiles", words: "model effort mode advisor worker" },
      { href: "/settings/library", title: "Skills and helpers", words: "instructions subagents" },
      { href: "/settings/credentials", title: "Credentials", words: "subscription api key usage limits" },
    ],
  },
  {
    label: "Code",
    links: [
      { href: "/settings/git", title: "Git and GitHub", words: "repositories branches pull requests token" },
      { href: "/settings/network", title: "Network", words: "egress allow destinations" },
      { href: "/settings/image", title: "Sandbox image", words: "environment build" },
    ],
  },
  {
    label: "Machines",
    links: [
      { href: "/settings/hosts", title: "Hosts", words: "machines join" },
      { href: "/settings/lifetimes", title: "Lifetime defaults", words: "idle timeout retention sleep" },
      { href: "/settings/cleanup", title: "Cleanup", words: "sandboxes garbage dry run" },
    ],
  },
  {
    label: "Server",
    links: [
      { href: "/settings/domains", title: "Domains and HTTPS", words: "certificates previews" },
      { href: "/settings/integrations", title: "Integrations", words: "mcp webhooks" },
      { href: "/settings/server", title: "Server", words: "version address" },
    ],
  },
  {
    label: "People",
    links: [
      { href: "/settings/people", title: "People and access", words: "members invitations", admin: true },
      { href: "/settings/account", title: "Your account", words: "passkeys api keys" },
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

// activeSetting is the link a location belongs to: a page, or one beneath
// it such as a single host or profile.
export function activeSetting(location: string, nav: SettingsGroup[]): SettingsLink | undefined {
  return nav
    .flatMap((g) => g.links)
    .find((l) => location === l.href || location.startsWith(`${l.href}/`))
}
