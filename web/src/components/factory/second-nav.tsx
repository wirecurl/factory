import type { ReactNode } from "react"
import { Link, useLocation, useRoute } from "wouter"
import { ArrowUpDownIcon, ExternalLinkIcon, ListFilterIcon } from "lucide-react"

import {
  DropdownMenu, DropdownMenuContent, DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Popover, PopoverContent, PopoverDescription, PopoverHeader, PopoverTitle, PopoverTrigger } from "@/components/ui/popover"
import { useAuth } from "@/hooks/use-auth"
import { useHosts } from "@/hooks/use-hosts"
import { useLayout } from "@/hooks/use-layout"
import { usePolled, useRuns } from "@/hooks/use-run"
import { api, type HostView, type Profile, type Run } from "@/lib/api"
import { healthy, hostLoad, plural } from "@/lib/hosts"
import { awakeOn, duration, sleepAfter } from "@/lib/machines"
import { secondNavOf, settingsPages, type AreaId } from "@/lib/nav"
import { inScope, runNote, sidebarGroups, type GroupBy, type RunGroup, type Scope } from "@/lib/run-groups"
import { activeSetting } from "@/lib/settings-nav"
import { since } from "@/lib/since"
import { bucket, viewState } from "@/lib/states"
import { cn } from "@/lib/utils"

import { IconButton } from "./bits"
import { runTitle } from "./format"
import { StateMark } from "./glyph"

// The second navigation lists the objects of the area that is open, with
// live data: the runs by state, the machines with their load, the profiles
// with what runs on them. It has no lines; groups are told apart by their
// labels, and the object that is open is filled and semibold.

function Column({ label, title, actions, live, footer, page, children }: {
  label: string
  title: string
  actions?: ReactNode
  // whether the list is live, and one figure: a dot beside the title
  live?: { on: boolean; text: string }
  footer?: ReactNode
  // On a phone the list is the page: it has the whole width and the title
  // of a page, and scrolls as one with its head.
  page?: boolean
  children: ReactNode
}) {
  const head = (
    <div className={cn("flex shrink-0 items-center gap-0.5", page ? "h-14 pr-2 pl-4" : "h-15 pt-2 pr-3 pl-5")}>
      <h2 className={cn("min-w-0 truncate font-semibold tracking-[-.01em]", page ? "text-[28px] leading-9" : "text-[17px]")}>{title}</h2>
      {live && <LiveDot {...live} />}
      <span className="flex-1" />
      {actions}
    </div>
  )
  if (page) {
    return (
      <div className="flex min-w-0 flex-1 flex-col">
        {head}
        <nav aria-label={label} className="flex flex-col gap-3 px-1 pt-1 pb-6">{children}</nav>
      </div>
    )
  }
  return (
    <aside aria-label={label} className="flex w-(--w-nav2) shrink-0 flex-col bg-nav2">
      {head}
      <nav aria-label={label} className="flex min-h-0 flex-1 flex-col gap-2.5 overflow-y-auto px-2.5 pt-2 pb-4">{children}</nav>
      {footer}
    </aside>
  )
}

// LiveDot says whether the list follows the server: a small quiet dot while
// it does, a ring while it does not. What it stands for is in its popover.
function LiveDot({ on, text }: { on: boolean; text: string }) {
  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          aria-label={on ? `Live, ${text}` : text}
          className="group/live flex size-3.5 shrink-0 -translate-y-1 cursor-pointer items-center justify-center rounded-full outline-none focus-visible:outline-2 focus-visible:outline-ring"
        >
          <span
            aria-hidden
            className={cn(
              "size-1.5 rounded-full transition-colors duration-(--duration-quick)",
              on ? "bg-dim group-hover/live:bg-muted-foreground group-aria-expanded/live:bg-foreground" : "shadow-[inset_0_0_0_1px_var(--dim)] group-hover/live:shadow-[inset_0_0_0_1px_var(--muted-foreground)]",
            )}
          />
        </button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-64">
        <PopoverHeader>
          <PopoverTitle>{on ? "Live" : "Not connected"}</PopoverTitle>
          <PopoverDescription>
            {on ? `${text[0].toUpperCase()}${text.slice(1)}. The list follows the server as things change.` : "The list shows what was known last, until the server answers again."}
          </PopoverDescription>
        </PopoverHeader>
      </PopoverContent>
    </Popover>
  )
}

function Group({ label, count, hint, children }: { label: string; count?: number; hint?: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-px">
      <h3 className="flex items-baseline gap-2 px-2.5 py-1.5 max-md:px-3">
        <span className="label truncate">{label}</span>
        {count !== undefined && <span className="text-dim text-xs tnum">{count}</span>}
        {hint && <span className="ml-auto truncate text-dim text-xs">{hint}</span>}
      </h3>
      {children}
    </section>
  )
}

// Item is one object of a list: its name, one line about it, and a short
// fact on the right. The name is semibold where the object is open or needs
// the user, regular where it rests.
function Item({ href, on, mark, title, note, meta, weight = "medium", tip, external }: {
  href: string
  on?: boolean
  mark?: ReactNode
  title: string
  note?: string
  meta?: ReactNode
  weight?: "regular" | "medium" | "semibold"
  tip?: string
  external?: boolean
}) {
  // On the near-white of the light theme the selection takes the soft
  // grey of inputs; --accent there reads as a block.
  const className = cn(
    "flex items-start gap-2.5 rounded-[14px] px-2.5 py-1.75 transition-colors duration-(--duration-quick) hover:bg-secondary/60 active:bg-secondary dark:hover:bg-accent/60 dark:active:bg-accent max-md:px-3 max-md:py-2.5",
    on && "bg-secondary hover:bg-secondary dark:bg-accent dark:hover:bg-accent",
  )
  const body = (
    <>
      {mark}
      <span className="flex min-w-0 flex-1 flex-col">
        <span className={cn("truncate", on || weight === "semibold" ? "font-semibold" : weight === "medium" && "font-medium")}>{title}</span>
        {note && <span className="note truncate">{note}</span>}
      </span>
      {meta && <span className="shrink-0 text-dim text-xs leading-5 tnum">{meta}</span>}
    </>
  )
  if (external) return <a href={href} target="_blank" rel="noreferrer" title={tip} className={className}>{body}</a>
  return <Link href={href} aria-current={on ? "page" : undefined} title={tip} className={className}>{body}</Link>
}

function RunItem({ run, on }: { run: Run; on: boolean }) {
  const state = viewState(run)
  const b = bucket(run)
  return (
    <Item
      href={`/runs/${run.id}`}
      on={on}
      mark={<StateMark state={state} className={b === "needs-you" ? "text-foreground" : undefined} />}
      title={runTitle(run)}
      note={runNote(run)}
      meta={since(run.updated)}
      weight={b === "needs-you" ? "semibold" : state === "sleeping" || state === "expired" ? "regular" : "medium"}
      tip={`${runTitle(run)} · ${run.owner}`}
    />
  )
}

function percent(n: number): string {
  return `${Math.round(n)}%`
}

// hostLine says how a machine is in a few words: its load, or what is wrong.
function hostLine(h: HostView): string {
  if (!h.connected) return "Offline"
  if (!healthy(h)) return "Needs a look"
  const load = hostLoad(h)
  return load ? `CPU ${percent(load.cpu)} · RAM ${percent(load.memory)}` : "Connected"
}

function liveHosts(hosts?: HostView[]): HostView[] {
  return (hosts ?? []).filter((h) => !h.removed)
}

// awake counts the sandboxes on the machines that are connected; what an
// offline machine said last is not counted.
function awake(hosts: HostView[]): number {
  return awakeOn(hosts).sandboxes
}

// Fleet is the foot of the run list: every machine with one square per
// sandbox awake on it, and its load.
function Fleet() {
  const { snapshot } = useHosts()
  const hosts = liveHosts(snapshot?.hosts)
  const shown = hosts.slice(0, 6)
  if (hosts.length === 0) return null
  return (
    <div className="flex shrink-0 flex-col gap-1 px-5 py-3.5">
      {shown.map((h) => {
        const n = h.connected ? (h.info?.sandboxes ?? 0) : 0
        const well = h.connected && healthy(h)
        return (
          <Link key={h.id} href={`/settings/hosts/${h.id}`} title={`${h.name} · ${plural(n, "sandbox", "sandboxes")} awake`} className="flex h-6.5 items-center gap-2.5 rounded-md">
            <span className="max-w-28 shrink-0 truncate">{h.name}</span>
            <span aria-hidden className="flex shrink-0 gap-0.75">
              {Array.from({ length: Math.min(n, 8) }, (_, i) => <span key={i} className="size-2.5 rounded-[2px] bg-foreground" />)}
            </span>
            {n > 8 && <span className="text-dim text-xs tnum">+{n - 8}</span>}
            <span className={cn("ml-auto truncate text-xs", well ? "text-dim" : "font-semibold text-foreground")}>{hostLine(h)}</span>
          </Link>
        )
      })}
      {hosts.length > shown.length && <Link href="/settings/hosts" className="note pt-1">and {hosts.length - shown.length} more machines</Link>}
    </div>
  )
}

function RunGroups({ groups, current }: { groups: RunGroup[]; current?: string }) {
  return (
    <>
      {groups.map((g) => (
        <Group key={g.id} label={g.label} count={g.total} hint={g.hint}>
          {g.runs.map((r) => <RunItem key={r.id} run={r} on={current === r.id} />)}
          {g.more > 0 && <Link href="/runs" className="note px-2.5 py-1 hover:text-foreground">and {g.more} more</Link>}
        </Group>
      ))}
    </>
  )
}

// Runs lists every run by state, or by repository. Above the list: whose
// runs, and how they are grouped. Both choices are kept per person.
function Runs({ page }: { page?: boolean }) {
  const { data: runs, error } = useRuns()
  const { user } = useAuth()
  const { layout, set } = useLayout()
  const [, params] = useRoute("/runs/:id")
  const all = runs ?? []
  const me = user?.name ?? ""
  // The choice between one's own and everyone's runs only shows once there
  // is someone else.
  const others = all.some((r) => r.owner.trim().toLowerCase() !== me.trim().toLowerCase())
  const scope: Scope = others ? layout.scope : "everyone"
  const shown = inScope(all, scope, me)
  const groups = sidebarGroups(shown, layout.groupBy, page ? Infinity : undefined)
  const active = shown.filter((r) => bucket(r) === "working").length
  return (
    <Column
      label="Runs"
      title="Runs"
      page={page}
      live={{ on: !error, text: error ? "Not connected" : active > 0 ? `${active} active` : "nothing running" }}
      actions={
        <>
          {others && (
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <IconButton label="Filter runs"><ListFilterIcon /></IconButton>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end" className="w-44">
                <DropdownMenuRadioGroup value={layout.scope} onValueChange={(v) => set({ scope: v as Scope })}>
                  <DropdownMenuRadioItem value="everyone">Everyone's runs</DropdownMenuRadioItem>
                  <DropdownMenuRadioItem value="mine">My runs</DropdownMenuRadioItem>
                </DropdownMenuRadioGroup>
              </DropdownMenuContent>
            </DropdownMenu>
          )}
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <IconButton label="Group runs"><ArrowUpDownIcon /></IconButton>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="w-44">
              <DropdownMenuRadioGroup value={layout.groupBy} onValueChange={(v) => set({ groupBy: v as GroupBy })}>
                <DropdownMenuRadioItem value="status">By status</DropdownMenuRadioItem>
                <DropdownMenuRadioItem value="repository">By repository</DropdownMenuRadioItem>
              </DropdownMenuRadioGroup>
            </DropdownMenuContent>
          </DropdownMenu>
        </>
      }
      footer={page ? undefined : <Fleet />}
    >
      <RunGroups groups={groups} current={params?.id} />
      {runs && shown.length === 0 && (
        <p className="note px-2.5 py-1.5">{all.length === 0 ? "No runs yet. Start one from the overview." : "None of the runs are yours."}</p>
      )}
    </Column>
  )
}

// Machines lists the fleet: all of it, then each machine with its load and
// the sandboxes awake on it.
function Machines() {
  const { snapshot, connected } = useHosts()
  const { data: settings } = usePolled(api.settings, 60000)
  const [location] = useLocation()
  const [, params] = useRoute("/settings/hosts/:id")
  const hosts = liveHosts(snapshot?.hosts)
  const sandboxes = plural(awake(hosts), "sandbox", "sandboxes")
  const image = hosts.find((h) => h.info?.image)?.info?.image
  const limits = settings && [
    `sleep ${sleepAfter(settings.idleTimeout).toLowerCase()}`,
    settings.keep && `keep ${duration(settings.keep)}`,
  ].filter(Boolean).join(" · ")
  return (
    <Column label="Machines" title="Machines" live={{ on: connected, text: connected ? `${sandboxes} awake` : "Not connected" }}>
      <Group label="Fleet" count={snapshot ? hosts.length : undefined}>
        <Item href="/settings/hosts" on={location === "/settings/hosts"} title="All machines" note={`${plural(hosts.length, "machine")} · ${sandboxes} awake`} />
        {hosts.map((h) => (
          <Item key={h.id} href={`/settings/hosts/${h.id}`} on={params?.id === h.id} title={h.name} note={hostLine(h)}
            meta={h.connected && h.info ? h.info.sandboxes : undefined} tip={h.connected && h.info ? `${plural(h.info.sandboxes, "sandbox", "sandboxes")} awake` : undefined} />
        ))}
      </Group>
      <Group label="Scheduling">
        <Item href="/settings/lifetimes" on={location === "/settings/lifetimes"} title="Placement and limits" note={limits || "Sleep, keep and the longest turn"} />
        <Item href="/settings/image" on={location === "/settings/image"} title="Sandbox image" note={image ?? "What every sandbox starts from"} />
      </Group>
    </Column>
  )
}

function profileNote(p: Profile, running: number): string {
  return [p.config?.model, p.default && "default", running > 0 && `${plural(running, "run")} now`].filter(Boolean).join(" · ")
}

// Profiles lists the agent profiles with their model and the runs working
// on them right now, then what they share.
function Profiles() {
  const { data } = usePolled(api.profiles, 10000)
  const { data: library } = usePolled(api.library, 60000)
  const { data: runs } = useRuns()
  const [location] = useLocation()
  const [, params] = useRoute("/settings/profiles/:id")
  const working = (runs ?? []).filter((r) => bucket(r) === "working")
  const on = (p: Profile) => working.filter((r) => r.profile === p.id).length
  const roles: { role: Profile["role"]; label: string }[] = [
    { role: "worker", label: "Agent profiles" },
    { role: "advisor", label: "Advisors" },
  ]
  return (
    <Column label="Profiles" title="Profiles" live={{ on: true, text: working.length > 0 ? `${plural(working.length, "run")} now` : "nothing running" }}>
      {roles.map(({ role, label }) => {
        const list = (data?.profiles ?? []).filter((p) => p.role === role)
        if (list.length === 0) return null
        return (
          <Group key={role} label={label} count={list.length}>
            {list.map((p) => <Item key={p.id} href={`/settings/profiles/${p.id}`} on={params?.id === p.id} title={p.name} note={profileNote(p, on(p))} />)}
          </Group>
        )
      })}
      <Group label="Shared">
        <Item
          href="/settings/library"
          on={location === "/settings/library"}
          title="Skills and helpers"
          note={library ? `${plural(library.skills.length, "skill")} · ${plural(library.helpers.length, "helper")}` : undefined}
        />
      </Group>
    </Column>
  )
}

// Settings lists the pages that are no area of their own.
function SettingsPages() {
  const { user } = useAuth()
  const [location] = useLocation()
  const nav = settingsPages(user?.role === "admin")
  const active = activeSetting(location, nav)
  return (
    <Column label="Settings" title="Settings">
      {nav.map((g) => (
        <Group key={g.label} label={g.label}>
          {g.links.map((l) => <Item key={l.href} href={l.href} on={active === l} title={l.title} />)}
        </Group>
      ))}
      <Group label="Help">
        <Item href="/docs/" external title="Documentation" meta={<ExternalLinkIcon className="mt-0.75 size-3.5" />} />
      </Group>
    </Column>
  )
}

// RunList is the list of runs as a page of its own, for phones.
export function RunList() {
  return <Runs page />
}

export function SecondNav({ area }: { area: AreaId }) {
  switch (secondNavOf(area)) {
    case "machines":
      return <Machines />
    case "profiles":
      return <Profiles />
    case "settings":
      return <SettingsPages />
    case "runs":
      return <Runs />
  }
}
