import { useMemo, useState } from "react"
import { toast } from "sonner"
import { useLocation } from "wouter"
import { ChevronDownIcon, FoldersIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuSeparator, DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { useAuth } from "@/hooks/use-auth"
import { useHosts } from "@/hooks/use-hosts"
import { usePhone } from "@/hooks/use-media"
import { useOwner } from "@/hooks/use-run"
import { api, type Catalog, type HostView, type ProfilesView, type Project } from "@/lib/api"
import { personalStart } from "@/lib/run-defaults"
import { noProject, repoShort } from "@/lib/run-groups"
import { agentName } from "@/lib/states"

import { choiceLabel, Composer, selectOptions } from "./composer"
import { useCredentialChoice } from "./credential-switch"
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

// ProjectPicker is the project a new run starts in, or none, with the
// repository each one works in.
function ProjectPicker({ projects, value, onChange, disabled }: { projects: Project[]; value?: Project; onChange: (id: string) => void; disabled?: boolean }) {
  const sorted = projects.slice().sort((a, b) => a.name.localeCompare(b.name))
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button type="button" variant="secondary" size="lg" disabled={disabled} className="min-w-0 shrink" aria-label="Project">
          <FoldersIcon className="size-4 shrink-0" />
          <span className="truncate">{value?.name ?? "No project"}</span>
          <ChevronDownIcon className="size-3.5 shrink-0 text-muted-foreground" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="max-h-96 w-72">
        <DropdownMenuRadioGroup value={value?.id ?? noProject} onValueChange={onChange}>
          {sorted.map((p) => (
            <DropdownMenuRadioItem key={p.id} value={p.id}>
              <span className="min-w-0 flex-1 truncate">{p.name}</span>
              {p.repo && <span className="max-w-32 shrink-0 truncate text-muted-foreground">{repoShort(p.repo.name)}</span>}
            </DropdownMenuRadioItem>
          ))}
          <DropdownMenuSeparator />
          <DropdownMenuRadioItem value={noProject}>No project</DropdownMenuRadioItem>
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

// NewRun is the start line: the task, and beside it where the run works
// and the profile and machine it gets. "New run" focuses it (the composer
// listens for factory:new-run). In a project the run works in the project's
// repository and starts from its profile and machine; with projects to pick
// from, the project is a choice beside the task.
export function NewRun({ catalog, profileData, project, projects, onProject }: {
  catalog?: Catalog
  profileData?: ProfilesView
  project?: Project
  projects?: Project[]
  onProject?: (id: string) => void
}) {
  // A phone would raise its keyboard over the page as it opens.
  const phone = usePhone()
  const [, navigate] = useLocation()
  const [owner] = useOwner()
  const workers = (profileData?.profiles ?? []).filter((p) => p.role === "worker")
  const advisors = (profileData?.profiles ?? []).filter((p) => p.role === "advisor")
  // Profile and machine follow the project until they are picked here; a
  // project picked anew brings its own.
  const [picked, setPicked] = useState<string>()
  const [hostPick, setHostPick] = useState<string>()
  const [shown, setShown] = useState(project?.id)
  if (shown !== project?.id) {
    setShown(project?.id)
    setPicked(undefined)
    setHostPick(undefined)
  }
  // The advisor follows its setting until it is picked here.
  const [advisorPick, setAdvisorPick] = useState<string>()
  const advisorDefault = profileData?.roles.advisor?.on ? (advisors.find((p) => p.default)?.id ?? "off") : "off"
  const advisor = advisorPick ?? advisorDefault
  const advisorProfile = advisors.find((p) => p.id === advisor)
  const { user } = useAuth()
  const named = picked ?? project?.defaults.profile
  const defaults = user?.defaults
  const profiles = profileData?.profiles
  const start = useMemo(() => personalStart((profiles ?? []).filter((p) => p.role === "worker"), named, defaults), [profiles, named, defaults])
  const current = start.profile
  // The credential follows the profile until it is picked here.
  const cred = useCredentialChoice(owner, current?.credential)
  // The run starts with the profile's choices, and the person's for their
  // own profile; what is picked here goes on top.
  const options = catalog?.options
  const base = useMemo(() => withConfig(options ?? [], start.config), [options, start])
  const config = useConfigChoices(base, undefined)
  const { snapshot } = useHosts()
  const hosts = (snapshot?.hosts ?? []).filter((h) => !h.removed)
  const host = hostPick ?? project?.defaults.host ?? "auto"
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
            {onProject && projects && projects.length > 0 && <ProjectPicker projects={projects} value={project} onChange={onProject} disabled={!owner} />}
            {!project && <RepoPicker value={repo} onChange={setRepo} disabled={!owner} />}
            {hosts.length > 1 && <MachinePicker hosts={hosts} value={machine} onChange={setHostPick} disabled={!owner} any={machine === "auto" || !project?.defaults.host} />}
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
