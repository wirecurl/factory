import { useMemo, useState } from "react"
import { toast } from "sonner"
import { useLocation } from "wouter"
import { BotIcon, BoxIcon, ChevronDownIcon, ClockIcon, GitBranchIcon, GlobeIcon, KeyRoundIcon, ShieldIcon, UsersIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { useAuth } from "@/hooks/use-auth"
import { useHosts } from "@/hooks/use-hosts"
import { usePhone } from "@/hooks/use-media"
import { useOwner, usePolled, useRuns } from "@/hooks/use-run"
import { api, type Catalog, type HostView, type ProfilesView, type Project } from "@/lib/api"
import {
  activity, credentialsLine, domainsLine, gitLine, imageLine, lifetimesLine, membersLine, networkLine, profilesLine,
  repositoriesInUse, statusSentence,
} from "@/lib/overview"
import { agentName, bucket } from "@/lib/states"

import { Page, PageHeader } from "./bits"
import { choiceLabel, Composer, selectOptions } from "./composer"
import { useCredentialChoice } from "./credential-switch"
import { GettingStarted } from "./getting-started"
import { Activity } from "./overview-activity"
import { Machines, ThisWeek, Usage } from "./overview-boxes"
import { NeedsYou } from "./overview-needs"
import { Platform, type PlatformArea } from "./overview-platform"
import { withConfig } from "./profiles-page"
import { RepoPicker, useRepoChoice } from "./repo-picker"
import { useConfigChoices } from "./run-page"

// MachinePicker is the machine a new run goes to: any, the least busy, or
// one picked by name. Machines that are offline are shown but not offered.
// Where a project names a machine, "any" is not offered: the server would
// take the project's.
function MachinePicker({ hosts, value, onChange, disabled, any = true }: { hosts: HostView[]; value: string; onChange: (v: string) => void; disabled?: boolean; any?: boolean }) {
  const current = hosts.find((h) => h.id === value)
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button type="button" variant="secondary" size="lg" disabled={disabled} className="min-w-0 shrink" aria-label="Machine">
          <span className="font-normal text-muted-foreground">Machine</span>
          <span className="truncate">{current?.name ?? "auto"}</span>
          <ChevronDownIcon className="size-3.5 shrink-0 text-muted-foreground" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="w-64">
        <DropdownMenuRadioGroup value={value} onValueChange={onChange}>
          {any && <DropdownMenuRadioItem value="auto">Any machine, the least busy</DropdownMenuRadioItem>}
          {hosts.map((h) => (
            <DropdownMenuRadioItem key={h.id} value={h.id} disabled={!h.connected}>
              <span>{h.name}</span>
              {!h.connected && <span className="text-muted-foreground">offline</span>}
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

// NewRun is the start line: the task, and beside it the repository, the
// profile and the machine the run gets. The plus in the toolbar focuses it
// (the composer listens for factory:new-run). In a project the run works in
// the project's repository and starts from its profile and machine.
export function NewRun({ catalog, profileData, project }: { catalog?: Catalog; profileData?: ProfilesView; project?: Project }) {
  // A phone would raise its keyboard over the page as it opens.
  const phone = usePhone()
  const [, navigate] = useLocation()
  const [owner] = useOwner()
  const workers = (profileData?.profiles ?? []).filter((p) => p.role === "worker")
  const advisors = (profileData?.profiles ?? []).filter((p) => p.role === "advisor")
  const [picked, setPicked] = useState(project?.defaults.profile)
  // The advisor follows its setting until it is picked here.
  const [advisorPick, setAdvisorPick] = useState<string>()
  const advisorDefault = profileData?.roles.advisor?.on ? (advisors.find((p) => p.default)?.id ?? "off") : "off"
  const advisor = advisorPick ?? advisorDefault
  const advisorProfile = advisors.find((p) => p.id === advisor)
  const current = workers.find((p) => p.id === picked) ?? workers.find((p) => p.default)
  // The credential follows the profile until it is picked here.
  const cred = useCredentialChoice(owner, current?.credential)
  // The run starts with the profile's choices; what is picked here goes on top.
  const base = useMemo(() => withConfig(catalog?.options ?? [], current?.config), [catalog?.options, current?.id, current?.updated])
  const config = useConfigChoices(base, undefined)
  const { snapshot } = useHosts()
  const hosts = (snapshot?.hosts ?? []).filter((h) => !h.removed)
  const [host, setHost] = useState(project?.defaults.host ?? "auto")
  // A machine removed since is no choice.
  const machine = hosts.some((h) => h.id === host) ? host : "auto"
  const [repo, setRepo] = useRepoChoice()
  const model = selectOptions(config.options).find((o) => o.category === "model")
  const profile = [
    current?.name ?? agentName(catalog?.agent.name),
    model && choiceLabel(model),
    cred.name,
    advisorProfile && `with ${advisorProfile.name}`,
  ].filter(Boolean).join(" · ")
  // What is shown is what the run gets: the host's last values, or what was
  // picked here. A new session would otherwise start with the agent's
  // defaults.
  const chosen = () => Object.fromEntries(config.options.map((o) => [o.id, o.currentValue]))
  return (
    // The composer is shared with the run page. Its frame fades whenever
    // anything in it is disabled, which includes the send button while the
    // task is empty; it fades here only when it really is.
    <section aria-label="New run">
      <Composer
        variant="home"
        autoFocus={!phone}
        options={config.options}
        commands={catalog?.commands ?? []}
        profile={profile}
        placeholder={owner ? "Describe a task for an agent…" : "Tell us your name first, at the bottom left"}
        disabled={!owner}
        extra={
          <>
            {!project && <RepoPicker value={repo} onChange={setRepo} disabled={!owner} />}
            {hosts.length > 1 && <MachinePicker hosts={hosts} value={machine} onChange={setHost} disabled={!owner} any={machine === "auto" || !project?.defaults.host} />}
          </>
        }
        groupsFirst={(workers.length > 1 ? [{
          id: "profile",
          label: "Profile",
          value: current?.id ?? "",
          onChange: (v: string) => { setPicked(v); config.reset() },
          choices: workers.map((p) => ({ value: p.id, name: p.name })),
        }] : []).concat(cred.group ?? [])}
        groups={advisors.length > 0 ? [{
          id: "advisor",
          label: "Advisor",
          value: advisor,
          onChange: setAdvisorPick,
          choices: [{ value: "off", name: "None" }, ...advisors.map((p) => ({ value: p.id, name: p.name }))],
        }] : []}
        onSubmit={async (prompt, images) => {
          try {
            const run = await api.start({ prompt, images, owner, config: chosen(), profile: current?.id, credential: cred.picked,
              roles: advisors.length > 0 ? { advisor: advisor === "off" ? "" : advisor } : undefined, host: machine === "auto" ? undefined : machine,
              ...(project ? { project: project.id } : { repo: repo.repo || undefined, base: repo.repo && repo.base ? repo.base : undefined }) })
            navigate(`/runs/${run.id}`)
          } catch (e: any) {
            toast.error(e.message)
            throw e
          }
        }}
        onConfig={config.set}
      />
    </section>
  )
}

// useOverview loads what the overview says about the configuration. Each
// part is its own request, so one that fails leaves the rest standing.
function useOverview() {
  const { user } = useAuth()
  const admin = user?.role === "admin"
  return {
    admin,
    profiles: usePolled(api.profiles, 30000).data,
    credentials: usePolled(api.credentials, 30000).data,
    git: usePolled(api.git, 60000).data,
    egress: usePolled(() => api.egress(undefined, 1), 30000).data,
    images: usePolled(api.images, 60000).data,
    settings: usePolled(api.settings, 60000).data,
    users: usePolled(() => (admin ? api.users() : Promise.resolve(undefined)), 60000, [admin]).data,
    domains: usePolled(api.domains, 60000).data,
    version: usePolled(api.version, 300000).data,
  }
}

// Home is the overview: what the server does right now in one sentence, a
// line to start a run, the runs that wait for an answer, the week, the
// machines and the subscription, and below what happened next to how the
// platform is set up.
export function Home({ catalog }: { catalog?: Catalog }) {
  const { data: runs } = useRuns()
  const [owner] = useOwner()
  const { snapshot } = useHosts()
  const o = useOverview()
  const all = (runs ?? []).slice().sort((a, b) => b.updated.localeCompare(a.updated))
  const waiting = all.filter((r) => bucket(r) === "needs-you")

  const areas: PlatformArea[] = [
    { title: "Agent profiles", href: "/settings/profiles", icon: BotIcon, line: o.profiles && profilesLine(o.profiles.profiles) },
    { title: "Credentials", href: "/settings/credentials", icon: KeyRoundIcon, line: o.credentials && credentialsLine(o.credentials.credentials) },
    { title: "Git and GitHub", href: "/settings/git", icon: GitBranchIcon, line: o.git && gitLine(o.git, repositoriesInUse(all)) },
    { title: "Network", href: "/settings/network", icon: GlobeIcon, line: o.egress && networkLine(o.egress) },
    { title: "Sandbox image", href: "/settings/image", icon: BoxIcon, line: o.images && imageLine(o.images) },
    { title: "Sandboxes", href: "/settings/sandboxes", icon: ClockIcon, line: o.settings && lifetimesLine(o.settings) },
    ...(o.admin ? [{ title: "Members", href: "/settings/people", icon: UsersIcon, line: o.users && membersLine(o.users.users, o.users.invites.length) }] : []),
    { title: "Domains and HTTPS", href: "/settings/domains", icon: ShieldIcon, line: o.domains && domainsLine(o.domains) },
  ]
  const address = o.domains?.web.domain || window.location.host
  // As many lines of activity as Platform has, so the two boxes end together.
  const entries = runs && activity({
    runs: all,
    me: owner,
    profiles: o.profiles?.profiles,
    agents: o.profiles?.agents,
    hosts: snapshot?.hosts,
    credentials: o.credentials?.credentials,
    kinds: o.credentials?.kinds,
    users: o.users?.users,
    images: o.images,
  }).slice(0, areas.length)

  return (
    <Page width="max-w-none" className="@container gap-7 pt-7 pb-10">
      <PageHeader title="Overview" sub={runs ? statusSentence(all) : undefined} />
      <NewRun catalog={catalog} profileData={o.profiles} />
      {/* Getting started draws its own box with lines between the steps; on
          this page it sits flush like the other boxes. */}
      <div className="empty:hidden [&_li]:border-t-0 [&>section]:mt-0">
        <GettingStarted hasRuns={all.length > 0} />
      </div>
      <NeedsYou runs={waiting} />
      <div className="grid gap-4 @3xl:grid-cols-3">
        <ThisWeek runs={all} credentials={o.credentials?.credentials} />
        <Machines />
        <Usage catalog={catalog} credentials={o.credentials?.credentials} />
      </div>
      <div className="grid gap-4 @3xl:grid-cols-2">
        <Activity entries={entries} />
        <Platform areas={areas} note={[address, o.version?.version].filter(Boolean).join(" · ")} />
      </div>
    </Page>
  )
}
