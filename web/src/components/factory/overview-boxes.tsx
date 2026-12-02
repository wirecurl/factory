// The three boxes in the middle of the overview: what happened this week,
// the machines and how busy they are, and how much of the subscription is
// used. Each leads to the page behind it through its head.

import { Link } from "wouter"
import { ChartNoAxesColumnIcon, ClockIcon, ServerIcon } from "lucide-react"

import { useHosts } from "@/hooks/use-hosts"
import type { Catalog, Credential, Run } from "@/lib/api"
import { healthy, hostLoad, plural } from "@/lib/hosts"
import { gigabytes, resetWords, weekFigures, weekTokens } from "@/lib/overview"
import { cn } from "@/lib/utils"

import { Box, BoxHead, MiniMeter } from "./bits"
import { useUsage, type UsageWindow } from "./credentials-page"
import { spendLine, tokens } from "./format"

function Figure({ label, value }: { label: string; value: string | number }) {
  return (
    <div className="flex h-9 min-w-0 items-center justify-between gap-3">
      <dt className="truncate">{label}</dt>
      <dd className="shrink-0 tnum">{value}</dd>
    </div>
  )
}

export function ThisWeek({ runs, credentials }: { runs: Run[]; credentials?: Credential[] }) {
  const w = weekFigures(runs)
  const used = credentials && weekTokens(credentials)
  return (
    <Box>
      <BoxHead icon={<ChartNoAxesColumnIcon />} title="This week" href="/runs" />
      <dl className="flex flex-col">
        <Figure label="Runs started" value={w.started} />
        {used !== undefined && <Figure label="Tokens" value={tokens(used)} />}
        <Figure label="Pull requests opened" value={w.prsOpened} />
        <Figure label="Pull requests merged" value={w.prsMerged} />
        <Figure label="Failed runs" value={w.failed} />
      </dl>
    </Box>
  )
}

// How many sandboxes a machine row shows as squares before it counts the
// rest; the row has to fit a third of the content at 1434px.
const squares = 6

// Machines lists every machine with a square per sandbox awake on it and
// its load. The server knows no slots, so there are no empty squares.
export function Machines() {
  const { snapshot } = useHosts()
  const hosts = (snapshot?.hosts ?? []).filter((h) => !h.removed)
  const shown = hosts.slice(0, 5)
  const awake = hosts.reduce((n, h) => n + (h.connected ? (h.info?.sandboxes ?? 0) : 0), 0)
  const only = hosts.length === 1 && hosts[0].connected ? hosts[0] : undefined
  const onlyLoad = only && hostLoad(only)
  return (
    <Box>
      <BoxHead icon={<ServerIcon />} title="Machines" href="/settings/hosts" />
      {snapshot && hosts.length === 0 && <p className="text-muted-foreground">No machine is connected yet. Add one under Machines.</p>}
      {shown.length > 0 && (
        <div className="grid grid-cols-[minmax(0,max-content)_auto_minmax(0,1fr)] gap-y-1">
          {shown.map((h) => {
            const n = h.connected ? (h.info?.sandboxes ?? 0) : 0
            const load = hostLoad(h)
            const well = h.connected && healthy(h)
            // A lone machine shows its load as meters below instead.
            const line = !h.connected ? "Offline" : !healthy(h) ? "Needs a look" : h === only && onlyLoad ? "" : load ? `CPU ${Math.round(load.cpu)}% · RAM ${Math.round(load.memory)}%` : "Connected"
            return (
              <Link
                key={h.id}
                href={`/settings/hosts/${h.id}`}
                title={`${h.name} · ${h.connected ? `${plural(n, "sandbox", "sandboxes")} awake` : "offline"}`}
                className="-mx-2 col-span-3 grid h-8 grid-cols-subgrid items-center gap-x-2.5 rounded-[10px] px-2 transition-colors duration-(--duration-quick) hover:bg-accent"
              >
                <span className="max-w-32 truncate">{h.name}</span>
                <span aria-hidden className="flex items-center gap-0.75">
                  {Array.from({ length: Math.min(n, squares) }, (_, i) => <span key={i} className="size-2.5 rounded-[2px] bg-foreground" />)}
                  {n > squares && <span className="ml-0.5 text-dim text-xs tnum">+{n - squares}</span>}
                </span>
                <span className={cn("truncate text-right text-xs", well ? "text-dim" : "font-medium text-foreground")}>{line}</span>
              </Link>
            )
          })}
        </div>
      )}
      {/* One machine leaves room for how full it is. */}
      {only && onlyLoad && (
        <div className="flex flex-col gap-3 pt-1">
          <Gauge label="CPU" pct={Math.round(onlyLoad.cpu)} note={plural(only.info!.cpus, "core")} />
          <Gauge label="Memory" pct={Math.round(onlyLoad.memory)} note={`of ${gigabytes(only.info!.memTotal)}`} />
          <Gauge label="Disk" pct={Math.round(onlyLoad.disk)} note={`${gigabytes(only.info!.diskFree)} free`} />
        </div>
      )}
      {hosts.length > 0 && (
        <p className="note mt-auto pt-1">
          {awake === 0 ? "No sandbox awake" : `${plural(awake, "sandbox", "sandboxes")} awake`}{hosts.length > shown.length ? ` · ${hosts.length - shown.length} more machines` : ""}
        </p>
      )}
    </Box>
  )
}

// Gauge is a share in percent with its name, a quiet note and a meter.
function Gauge({ label, pct, note }: { label: string; pct: number; note?: string }) {
  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      <div className="flex min-w-0 justify-between gap-2.5 text-[12.5px]">
        <span className="shrink-0 text-muted-foreground">{label}</span>
        <span className="truncate tnum">
          <span className={cn(pct >= 90 && "font-semibold")}>{pct}%</span>
          {note && <span className="text-dim"> · {note}</span>}
        </span>
      </div>
      <MiniMeter value={pct} />
    </div>
  )
}

function Window({ label, w }: { label: string; w: UsageWindow }) {
  return <Gauge label={label} pct={Math.round((w.utilization ?? 0) * 100)} note={[w.full && "used up", resetWords(w.resetsAt)].filter(Boolean).join(" · ")} />
}

// Usage shows the subscription's two windows. Without a subscription it
// shows what the API keys cost this week instead.
export function Usage({ catalog, credentials, members }: { catalog?: Catalog; credentials?: Credential[]; members?: number }) {
  const { used, five, week } = useUsage(catalog)
  const main = (used.find((x) => x.c.default) ?? used[0])?.c
  if (five || week) {
    const shared = main && (main.ownerName ? `belongs to ${main.ownerName}` : members ? `shared by ${plural(members, "member")}` : "shared by every member")
    return (
      <Box className="gap-4">
        <BoxHead icon={<ClockIcon />} title="Subscription usage" href="/settings/credentials" />
        {five && <Window label="5-hour window" w={five} />}
        {week && <Window label="This week" w={week} />}
        {main && <p className="note mt-auto truncate">{main.name} · {shared}</p>}
      </Box>
    )
  }
  const keys = (credentials ?? []).filter((c) => c.factory)
  return (
    <Box>
      <BoxHead icon={<ClockIcon />} title={keys.length > 0 ? "API usage" : "Usage"} href="/settings/credentials" />
      {credentials && keys.length === 0 && (
        <p className="text-muted-foreground text-pretty">
          {credentials.length === 0 ? "Connect a subscription or an API key, and what runs use of it shows here." : "Nothing used yet."}
        </p>
      )}
      {keys.slice(0, 4).map((c) => (
        <div key={c.id} className="flex min-w-0 flex-col">
          <span className="truncate font-medium">{c.name}</span>
          <span className="note truncate">{spendLine(c.factory!.week)} this week</span>
        </div>
      ))}
    </Box>
  )
}
