// One machine as the Machines page shows it: name and state, its size, how
// loaded it is, the sandboxes awake on it and the runs they belong to, and
// which version of Factory it runs. See design/factory-ui-e/SPEC.md,
// "Machines".

import type { ReactNode } from "react"
import { Link } from "wouter"
import { EllipsisIcon, InfoIcon, ServerIcon, UnplugIcon } from "lucide-react"

import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import type { HostMemory, HostView, Run } from "@/lib/api"
import { hostLoad, plural } from "@/lib/hosts"
import { behind, gbOf, problem, runsOn, seen, specLine, standing, standingWord } from "@/lib/machines"
import { stateWord, viewState } from "@/lib/states"
import { cn } from "@/lib/utils"

import { IconButton, Meter } from "./bits"
import { runTitle } from "./format"
import { StateMark } from "./glyph"

// Pill is a small round label: the state of a machine, a value. Anything
// that is not well is inverted and semibold, the way the design marks what
// needs someone.
function Pill({ strong, className, children }: { strong?: boolean; className?: string; children: ReactNode }) {
  return (
    <span
      className={cn(
        "inline-flex h-6 shrink-0 items-center whitespace-nowrap rounded-full px-2.5 text-xs leading-none",
        strong ? "bg-foreground font-semibold text-background" : "bg-secondary text-muted-foreground",
        className,
      )}
    >
      {children}
    </span>
  )
}

export function StandingPill({ host }: { host: HostView }) {
  const s = standing(host)
  return <Pill strong={s !== "online"}>{standingWord[s]}</Pill>
}

// sandboxUse is what the awake sandboxes use together.
function sandboxUse(m: HostMemory): number {
  return m.sandboxes.reduce((sum, s) => sum + s.used, 0)
}

function MeterRow({ label, value, text, title }: { label: string; value: number; text: string; title?: string }) {
  return (
    <div className="flex items-center gap-3" title={title}>
      <span className="w-10 shrink-0 text-[12.5px] text-muted-foreground">{label}</span>
      <Meter value={value} className="h-1 flex-1" />
      <span className="w-27 shrink-0 whitespace-nowrap text-right tnum">{text}</span>
    </div>
  )
}

// Load is CPU, memory and disk as meters with their figures. A machine
// that is not connected has no figures: what it said last is no longer
// true.
function Load({ host }: { host: HostView }) {
  const info = host.info
  const load = hostLoad(host)
  if (!host.connected) {
    return <p className="text-muted-foreground text-sm text-pretty">Not connected. Its sandboxes are out of reach until it connects again.</p>
  }
  if (!info || !load) {
    return <p className="text-muted-foreground text-sm text-pretty">{host.infoError ?? "Connected. Its first report is on the way."}</p>
  }
  return (
    <div className="flex flex-col gap-2.5">
      <MeterRow label="CPU" value={load.cpu} text={`${Math.round(load.cpu)}%`} title={`Load ${info.load1.toFixed(2)} on ${plural(info.cpus, "core")}`} />
      <MeterRow label="RAM" value={load.memory} text={gbOf(info.memTotal - info.memFree, info.memTotal)} />
      {info.memory && info.memory.budget > 0 && (
        <MeterRow
          label="Runs"
          value={Math.min(100, (sandboxUse(info.memory) / info.memory.budget) * 100)}
          text={gbOf(sandboxUse(info.memory), info.memory.budget)}
          title="What the awake sandboxes use of what they may use together; the rest is kept for the system and Factory. What does not fit waits for room."
        />
      )}
      <MeterRow label="Disk" value={load.disk} text={gbOf(info.diskTotal - info.diskFree, info.diskTotal)} />
    </div>
  )
}

// Squares draws one small square per sandbox awake. There are no empty
// ones: a machine has no fixed number of places. Many wrap into a second
// row rather than push the heading aside.
function Squares({ n }: { n: number }) {
  const shown = Math.min(n, 24)
  return (
    <span aria-hidden className="flex min-w-0 flex-wrap justify-end gap-0.75">
      {Array.from({ length: shown }, (_, i) => <i key={i} className="size-2.5 rounded-[2px] bg-foreground" />)}
    </span>
  )
}

const shownRuns = 6

// Sandboxes are the sandboxes awake on a machine, the runs they belong to,
// most urgent first, and how many runs sleep there with their work kept.
function Sandboxes({ host, runs }: { host: HostView; runs: Run[] }) {
  const { awake, asleep } = runsOn(runs, host.id)
  const n = host.info?.sandboxes ?? 0
  return (
    <div className="flex min-w-0 flex-col gap-0.5">
      <div className="flex items-center gap-2.5 pb-1.5">
        <h3 className="flex-1 font-semibold">Sandboxes</h3>
        {host.connected && n > 0 && <Squares n={n} />}
        <span className="shrink-0 text-[12.5px] text-dim tnum">{!host.connected ? "out of reach" : n > 0 ? `${n} awake` : "none awake"}</span>
      </div>
      {awake.slice(0, shownRuns).map((r) => {
        const state = viewState(r)
        return (
          <Link
            key={r.id}
            href={`/runs/${r.id}`}
            className="-mx-2 flex h-8.5 min-w-0 items-center gap-2.5 rounded-[10px] px-2 transition-colors duration-(--duration-quick) hover:bg-accent"
          >
            <StateMark state={state} />
            <span className="min-w-0 flex-1 truncate">{runTitle(r)}</span>
            <span className="shrink-0 text-[12.5px] text-dim">{stateWord[state]}</span>
          </Link>
        )
      })}
      {awake.length > shownRuns && (
        <Link href="/runs" className="self-start pt-0.5 text-[12.5px] text-dim hover:text-foreground">and {awake.length - shownRuns} more awake</Link>
      )}
      <span className="pt-1.5 text-[12.5px] text-dim">
        {asleep > 0 ? `${plural(asleep, "sandbox", "sandboxes")} asleep here` : "No sandboxes asleep here"}
      </span>
    </div>
  )
}

// MachineFigures is the body of a machine: its load beside or above its
// sandboxes, depending on how wide the box around it is.
export function MachineFigures({ host, runs }: { host: HostView; runs: Run[] }) {
  return (
    <div className="grid gap-4 @3xl:grid-cols-2 @3xl:gap-x-10">
      <Load host={host} />
      <Sandboxes host={host} runs={runs} />
    </div>
  )
}

// AgentLine says which version of Factory a machine runs and when it was
// last heard of. A machine on another version than the server loads the
// server's by itself.
export function AgentLine({ host, now, server, className }: { host: HostView; now: number; server?: string; className?: string }) {
  const version = host.info?.version ?? host.conns[0]?.hostVersion
  const last = seen(host, now)
  const parts: ReactNode[] = []
  if (version) parts.push(`Agent ${version}`)
  if (behind(host, server)) {
    parts.push(
      <span key="update" title={`It loads ${server} from the server over its own connection and restarts once none of its sandboxes is in a turn.`}>
        update follows
      </span>,
    )
  }
  if (last) parts.push(`last seen ${last}`)
  if (parts.length === 0) return null
  return (
    <p className={cn("text-[12.5px] text-dim tnum", className)}>
      {/* A line too long breaks between its parts, not inside one. */}
      {parts.map((p, i) => <span key={i}>{i > 0 && " · "}<span className="whitespace-nowrap">{p}</span></span>)}
    </p>
  )
}

function MachineMenu({ host, onRevoke }: { host: HostView; onRevoke: (h: HostView) => void }) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <IconButton label="Machine actions" className="-my-1 -mr-1.5 ml-auto"><EllipsisIcon /></IconButton>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-48">
        <DropdownMenuItem asChild>
          <Link href={`/settings/hosts/${host.id}`}><InfoIcon />Open details</Link>
        </DropdownMenuItem>
        {!host.local && (
          <DropdownMenuItem onSelect={() => onRevoke(host)}><UnplugIcon />Revoke…</DropdownMenuItem>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

// MachineCard is one machine in the grid of the Machines page.
export function MachineCard({ host, runs, now, server, onRevoke }: {
  host: HostView
  runs: Run[]
  now: number
  server?: string
  onRevoke: (h: HostView) => void
}) {
  const trouble = problem(host)
  return (
    <section aria-label={host.name} className="@container flex min-w-0 flex-col gap-4 rounded-box bg-card p-4.5">
      <div className="flex flex-col gap-1.5">
        <div className="flex min-w-0 items-center gap-2.5">
          <span aria-hidden className="grid size-8 shrink-0 place-items-center rounded-[10px] bg-secondary text-muted-foreground">
            <ServerIcon className="size-4" />
          </span>
          <Link
            href={`/settings/hosts/${host.id}`}
            title={host.name}
            className="min-w-0 truncate font-semibold text-[15px] underline-offset-3 hover:underline"
          >
            {host.name}
          </Link>
          <StandingPill host={host} />
          <MachineMenu host={host} onRevoke={onRevoke} />
        </div>
        <span className="truncate text-[12.5px] text-dim" title={specLine(host)}>{specLine(host)}</span>
        {trouble && <span className="font-medium text-[12.5px] text-foreground">{trouble}</span>}
      </div>
      <MachineFigures host={host} runs={runs} />
      <AgentLine host={host} now={now} server={server} className="mt-auto" />
    </section>
  )
}
