import { Redirect } from "wouter"
import { BotIcon, BoxIcon, ClockIcon, GitBranchIcon, GlobeIcon, KeyRoundIcon, ShieldIcon, UsersIcon } from "lucide-react"

import { useAuth } from "@/hooks/use-auth"
import { useHosts } from "@/hooks/use-hosts"
import { useOwner, usePolled } from "@/hooks/use-run"
import { api, type Catalog } from "@/lib/api"
import {
  activity, credentialsLine, domainsLine, gitLine, imageLine, lifetimesLine, membersLine, networkLine, profilesLine,
  repositoriesInUse, statusSentence,
} from "@/lib/overview"
import { settingsHome } from "@/lib/settings-nav"

import { Page, PageHeader } from "./bits"
import { Activity } from "./overview-activity"
import { Machines, ThisWeek, Usage } from "./overview-boxes"
import { Platform, type PlatformArea } from "./overview-platform"

// OperationPage is the server at a glance, for admins: what it does right
// now, the week, the machines and the subscription, and what happened next
// to how the platform is set up. It counts every run on the server, not the
// ones the sidebar lists. Each part is its own request, so one that fails
// leaves the rest standing.
export function OperationPage({ catalog }: { catalog?: Catalog }) {
  const { user } = useAuth()
  const admin = user?.role === "admin"
  if (!admin) return <Redirect to={settingsHome} replace />
  return <Operation catalog={catalog} />
}

function Operation({ catalog }: { catalog?: Catalog }) {
  const [owner] = useOwner()
  const { snapshot } = useHosts()
  const { data: runs } = usePolled(() => api.runs("all"), 5000)
  const profiles = usePolled(api.profiles, 30000).data
  const credentials = usePolled(api.credentials, 30000).data
  const git = usePolled(api.git, 60000).data
  const egress = usePolled(() => api.egress(undefined, 1), 30000).data
  const images = usePolled(api.images, 60000).data
  const settings = usePolled(api.settings, 60000).data
  const users = usePolled(api.users, 60000).data
  const domains = usePolled(api.domains, 60000).data
  const version = usePolled(api.version, 300000).data
  const all = (runs ?? []).slice().sort((a, b) => b.updated.localeCompare(a.updated))

  const areas: PlatformArea[] = [
    { title: "Agent profiles", href: "/settings/profiles", icon: BotIcon, line: profiles && profilesLine(profiles.profiles) },
    { title: "Credentials", href: "/settings/credentials", icon: KeyRoundIcon, line: credentials && credentialsLine(credentials.credentials) },
    { title: "Git and GitHub", href: "/settings/git", icon: GitBranchIcon, line: git && gitLine(git, repositoriesInUse(all)) },
    { title: "Network", href: "/settings/network", icon: GlobeIcon, line: egress && networkLine(egress) },
    { title: "Sandbox image", href: "/settings/image", icon: BoxIcon, line: images && imageLine(images) },
    { title: "Sandboxes", href: "/settings/sandboxes", icon: ClockIcon, line: settings && lifetimesLine(settings) },
    { title: "Members", href: "/settings/people", icon: UsersIcon, line: users && membersLine(users.users, users.invites.length) },
    { title: "Domains and HTTPS", href: "/settings/domains", icon: ShieldIcon, line: domains && domainsLine(domains) },
  ]
  const address = domains?.web.domain || window.location.host
  // As many lines of activity as Platform has, so the two boxes end together.
  const entries = runs && activity({
    runs: all,
    me: owner,
    profiles: profiles?.profiles,
    agents: profiles?.agents,
    hosts: snapshot?.hosts,
    credentials: credentials?.credentials,
    kinds: credentials?.kinds,
    users: users?.users,
    images,
  }).slice(0, areas.length)

  return (
    <Page width="max-w-none" className="@container gap-7 pt-7 pb-10">
      <PageHeader title="Operation" sub={runs ? statusSentence(all) : undefined} />
      <div className="grid gap-4 @3xl:grid-cols-3">
        <ThisWeek runs={all} credentials={credentials?.credentials} />
        <Machines />
        <Usage catalog={catalog} credentials={credentials?.credentials} />
      </div>
      <div className="grid gap-4 @3xl:grid-cols-2">
        <Activity entries={entries} />
        <Platform areas={areas} note={[address, version?.version].filter(Boolean).join(" · ")} />
      </div>
    </Page>
  )
}
