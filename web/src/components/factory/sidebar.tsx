import { useState, type ReactNode } from "react"
import { Link, useLocation } from "wouter"
import { ChevronRightIcon, EllipsisIcon, PlusIcon, SearchIcon, SlidersHorizontalIcon, SquarePenIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuRadioGroup, DropdownMenuRadioItem,
  DropdownMenuSeparator, DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { useAuth } from "@/hooks/use-auth"
import { useLayout } from "@/hooks/use-layout"
import { useProjects, useRuns } from "@/hooks/use-run"
import type { RunScope } from "@/lib/api"
import { newRun, openSearch } from "@/lib/intents"
import { needsYou, projectGroups, type RunGroup } from "@/lib/run-groups"
import { bucket } from "@/lib/states"
import { cn } from "@/lib/utils"

import { Avatar, IconButton, Kbd } from "./bits"
import { Mark } from "./glyph"
import { Column, Group, RunItem } from "./nav-parts"
import { NewProjectDialog } from "./new-project"

function UserMenu() {
  const { user, signOut } = useAuth()
  const owner = user?.name ?? ""
  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          aria-label={`Account of ${owner}`}
          className="flex h-9 min-w-0 flex-1 cursor-pointer items-center gap-2.5 rounded-full pr-3 pl-1.5 text-left transition-colors duration-(--duration-quick) hover:bg-secondary/60 aria-expanded:bg-secondary dark:hover:bg-accent/60 dark:aria-expanded:bg-accent"
        >
          <Avatar name={owner} className="size-6.5 bg-secondary text-[11px]" />
          <span className="min-w-0 flex-1 truncate text-sm">{owner}</span>
        </button>
      </PopoverTrigger>
      <PopoverContent side="top" align="start" className="w-72">
        <div className="flex flex-col gap-1">
          <span className="truncate text-sm">
            Signed in as <span className="font-medium">{owner}</span>
            {user?.role === "admin" && <span className="text-muted-foreground"> · admin</span>}
          </span>
          <div className="-ml-3 flex gap-1">
            <Button variant="ghost" size="sm" asChild><Link href="/settings/account">Account</Link></Button>
            <Button variant="ghost" size="sm" asChild><Link href="/settings/appearance">Appearance</Link></Button>
            <Button variant="ghost" size="sm" onClick={signOut}>Sign out</Button>
          </div>
        </div>
      </PopoverContent>
    </Popover>
  )
}

// Action is one of the lines at the top of the sidebar: an icon, a name and
// its shortcut.
function Action({ icon, title, keys, onClick }: { icon: ReactNode; title: string; keys?: string; onClick: () => void }) {
  return (
    <button
      type="button"
      onClick={onClick}
      className="flex h-8.5 cursor-pointer items-center gap-2.5 rounded-[14px] px-2.5 text-left transition-colors duration-(--duration-quick) hover:bg-secondary/60 active:bg-secondary dark:hover:bg-accent/60 dark:active:bg-accent [&_svg]:size-4 [&_svg]:shrink-0"
    >
      {icon}
      <span className="min-w-0 flex-1 truncate font-medium">{title}</span>
      {keys && <Kbd>{keys}</Kbd>}
    </button>
  )
}

// ProjectGroup is a project with its runs folded out: what needs the user
// and works, then the newest few, and the way to all of them.
function ProjectGroup({ group, open, onToggle, run, project }: {
  group: RunGroup
  open: boolean
  onToggle: () => void
  // the run and the project that are open
  run?: string
  project?: string
}) {
  const href = `/projects/${group.id}`
  const on = project === group.id
  return (
    <section className="flex flex-col gap-px">
      <div
        className={cn(
          "flex items-center gap-0.5 rounded-[14px] transition-colors duration-(--duration-quick) hover:bg-secondary/60 dark:hover:bg-accent/60",
          on && "bg-secondary hover:bg-secondary dark:bg-accent dark:hover:bg-accent",
        )}
      >
        <button
          type="button"
          aria-expanded={open}
          aria-label={open ? `Fold ${group.label}` : `Unfold ${group.label}`}
          onClick={onToggle}
          className="flex size-8.5 shrink-0 cursor-pointer items-center justify-center rounded-[12px] text-muted-foreground hover:text-foreground"
        >
          <ChevronRightIcon className={cn("size-3.5 transition-transform duration-(--duration-quick)", open && "rotate-90")} />
        </button>
        <Link href={href} aria-current={on ? "page" : undefined} className="flex h-8.5 min-w-0 flex-1 items-center gap-2 pr-2.5">
          <span className={cn("min-w-0 flex-1 truncate", on || group.waiting > 0 ? "font-semibold" : "font-medium")}>{group.label}</span>
          {group.waiting > 0 && <span title={`${group.waiting} need you`} className="size-1.5 shrink-0 rounded-full bg-foreground" />}
          <span className="text-dim text-xs tnum">{group.total || ""}</span>
        </Link>
      </div>
      {open && (
        <div className="flex flex-col gap-px pl-3">
          {group.runs.map((r) => <RunItem key={r.id} run={r} on={run === r.id} />)}
          {group.more > 0 && <Link href={href} className="note px-2.5 py-1 hover:text-foreground">All {group.total}</Link>}
        </div>
      )}
    </section>
  )
}

// Sidebar holds the work: a new run, search, what needs the user, and the
// projects with their runs; at its foot Settings and the person signed in.
// Its menu chooses whose runs it lists, for admins.
export function Sidebar() {
  const { data: runs, error } = useRuns()
  const { data: projects } = useProjects()
  const { user } = useAuth()
  const { layout, set } = useLayout()
  const [location, navigate] = useLocation()
  const [creating, setCreating] = useState(false)
  const all = runs ?? []
  const groups = projectGroups(projects ?? [], all)
  const waiting = needsYou(all)
  const run = /^\/runs\/([^/]+)/.exec(location)?.[1]
  const project = /^\/projects\/([^/]+)/.exec(location)?.[1]
  const admin = user?.role === "admin"
  const active = all.filter((r) => bucket(r) === "working").length
  const toggle = (id: string) =>
    set({ folded: layout.folded.includes(id) ? layout.folded.filter((f) => f !== id) : [...layout.folded, id] })
  return (
    <Column
      label="Sidebar"
      title="Factory"
      lead={
        <Link href="/" aria-label="Overview" className="flex size-9 shrink-0 items-center justify-center rounded-full">
          <Mark className="size-5.5" />
        </Link>
      }
      live={{ on: !error, text: error ? "Not connected" : active > 0 ? `${active} active` : "nothing running" }}
      actions={
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <IconButton label="Sidebar options"><EllipsisIcon /></IconButton>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="w-52">
            {admin && (
              <>
                <DropdownMenuLabel>Show</DropdownMenuLabel>
                <DropdownMenuRadioGroup value={layout.scope} onValueChange={(v) => set({ scope: v as RunScope })}>
                  <DropdownMenuRadioItem value="mine">My runs</DropdownMenuRadioItem>
                  <DropdownMenuRadioItem value="all">All runs</DropdownMenuRadioItem>
                </DropdownMenuRadioGroup>
                <DropdownMenuSeparator />
              </>
            )}
            <DropdownMenuItem asChild><Link href="/runs">Every run in a table</Link></DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      }
      footer={
        <div className="flex shrink-0 flex-col gap-1 px-2.5 py-3">
          <Link
            href="/settings"
            className="flex h-8.5 items-center gap-2.5 rounded-[14px] px-2.5 font-medium transition-colors duration-(--duration-quick) hover:bg-secondary/60 dark:hover:bg-accent/60"
          >
            <SlidersHorizontalIcon className="size-4 shrink-0" />
            Settings
          </Link>
          <UserMenu />
        </div>
      }
    >
      <div className="flex flex-col gap-px">
        <Action icon={<SquarePenIcon />} title="New run" keys="C" onClick={() => newRun(navigate, location)} />
        <Action icon={<SearchIcon />} title="Search" keys="⌘K" onClick={openSearch} />
      </div>
      {waiting.length > 0 && (
        <Group label="Needs you" count={waiting.length}>
          {waiting.map((r) => <RunItem key={r.id} run={r} on={run === r.id} />)}
        </Group>
      )}
      <section aria-label="Projects" className="flex flex-col gap-1">
        <h3 className="flex items-center gap-2 py-0.5 pr-0.5 pl-2.5">
          <span className="label flex-1 truncate">{layout.scope === "all" && admin ? "All projects" : "Projects"}</span>
          <IconButton label="New project" className="size-7 [&_svg]:size-4" onClick={() => setCreating(true)}><PlusIcon /></IconButton>
        </h3>
        {groups.map((g) => (
          <ProjectGroup key={g.id} group={g} open={!layout.folded.includes(g.id)} onToggle={() => toggle(g.id)} run={run} project={project} />
        ))}
        {projects && groups.length === 0 && (
          <p className="note px-2.5 py-1.5">No projects yet. A project holds runs, with or without a repository.</p>
        )}
      </section>
      <NewProjectDialog open={creating} onOpenChange={setCreating} />
    </Column>
  )
}
