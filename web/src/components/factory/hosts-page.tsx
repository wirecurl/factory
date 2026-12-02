import { useMemo, useState, type ReactNode } from "react"
import { toast } from "sonner"
import { Link } from "wouter"
import { CableIcon, CpuIcon, FingerprintIcon, GaugeIcon, PlusIcon, ScrollTextIcon, SlidersHorizontalIcon, UnplugIcon } from "lucide-react"

import {
  AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription,
  AlertDialogFooter, AlertDialogHeader, AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { useHosts, type Sample } from "@/hooks/use-hosts"
import { useNow, usePolled, useRuns } from "@/hooks/use-run"
import { api, type ConnKind, type ConnStatus, type HostView, type LinkEvent } from "@/lib/api"
import { plural } from "@/lib/hosts"
import { ago, fleetLine, problem, specLine, specs, standing } from "@/lib/machines"
import { isolationLabel } from "@/lib/states"
import { cn } from "@/lib/utils"

import { Box, BoxHead, Empty, Facts, IconButton, Page, PageHeader } from "./bits"
import { bytes } from "./format"
import { AgentLine, MachineCard, MachineFigures, StandingPill } from "./machines-card"
import { AddMachineBox, AddMachineDialog } from "./machines-join"
import { LimitsBox } from "./machines-limits"

// The Machines area: every machine with its load and the sandboxes on it,
// the defaults they all follow, and how to add one. One machine has its own
// page with its connections, its report and its log.

// span says how long ago an instant was, relative to now, to the second.
function span(iso: string | undefined, now: number): string {
  if (!iso || iso.startsWith("0001")) return "–"
  let s = Math.max(0, Math.round((now - Date.parse(iso)) / 1000))
  if (s < 60) return `${s}s`
  const parts: string[] = []
  const d = Math.floor(s / 86400); s -= d * 86400
  const h = Math.floor(s / 3600); s -= h * 3600
  const m = Math.floor(s / 60); s -= m * 60
  if (d) parts.push(`${d}d`)
  if (h) parts.push(`${h}h`)
  if (m && !d) parts.push(`${m}m`)
  if (!d && !h) parts.push(`${s}s`)
  return parts.join(" ")
}

function rate(n: number) {
  return n < 1 ? "0 B/s" : `${bytes(n)}/s`
}

function time(iso?: string) {
  if (!iso || iso.startsWith("0001")) return "–"
  return new Date(iso).toLocaleString([], { dateStyle: "medium", timeStyle: "short" })
}

// Every page of the area runs in the full width of the content, with the
// padding of the design.
const pageClass = "gap-7 pt-7 pb-10"

function Sparkline({ values, className }: { values: number[]; className?: string }) {
  if (values.length < 2) return <span className={cn("inline-block h-5 w-24", className)} />
  const max = Math.max(...values, 0.001)
  const pts = values.map((v, i) => `${(i / (values.length - 1)) * 96},${18 - (v / max) * 16}`).join(" ")
  return (
    <svg viewBox="0 0 96 20" aria-hidden className={cn("inline-block h-5 w-24 text-muted-foreground", className)} preserveAspectRatio="none">
      <polyline points={pts} fill="none" stroke="currentColor" strokeWidth="1.5" vectorEffect="non-scaling-stroke" />
    </svg>
  )
}

// hostState says in words how a host is connected.
function hostState(h: HostView): string {
  if (h.removed) return "Removed"
  if (!h.connected) return "Not connected"
  if (h.conns.length < 2) return "Connected, one channel missing"
  if (h.sync.state !== "live") return "Connected, mirroring not live"
  if (h.info && !h.info.imageReady) return "Connected, sandbox image missing"
  return "Connected"
}

function RemoveHost({ host, onClose }: { host?: HostView; onClose: () => void }) {
  return (
    <AlertDialog open={!!host} onOpenChange={(o) => !o && onClose()}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Revoke {host?.name}?</AlertDialogTitle>
          <AlertDialogDescription>
            Its connections close now and it cannot connect again. Its {host?.runs ?? 0} runs stay readable here but cannot
            continue, because their work state is on that machine. To use the machine again, give it a new join command.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Keep it</AlertDialogCancel>
          <AlertDialogAction
            variant="destructive"
            onClick={() => host && api.removeHost(host.id).then(() => toast.success(`${host.name} revoked`), (e) => toast.error(e.message))}
          >
            Revoke
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}

// Revoked lists the machines that may not connect any more, and why.
function Revoked({ hosts }: { hosts: HostView[] }) {
  if (hosts.length === 0) return null
  return (
    <Box className="gap-2 p-4.5">
      <BoxHead icon={<UnplugIcon />} title="Revoked" note={plural(hosts.length, "machine")} />
      <div className="flex flex-col">
        {hosts.map((h) => (
          <div key={h.id} className="flex min-h-8 min-w-0 items-center gap-3">
            <span className="w-40 shrink-0 truncate">{h.name}</span>
            <span className="min-w-0 truncate text-[12.5px] text-dim">{[time(h.removed), h.removedWhy].filter(Boolean).join(" · ")}</span>
          </div>
        ))}
      </div>
    </Box>
  )
}

export function HostsPage() {
  const { snapshot } = useHosts()
  const { data: runs } = useRuns()
  const { data: version } = usePolled(api.version, 0)
  const { data: settings } = usePolled(api.settings, 60000)
  const { data: images } = usePolled(api.images, 60000)
  const { data: tokens, refresh: refreshTokens } = usePolled(api.tokens, 10000)
  const [adding, setAdding] = useState(false)
  const [removing, setRemoving] = useState<HostView>()
  // The server's clock says how old things are; without its stream the
  // countdowns still tick.
  const tick = useNow()
  const now = snapshot ? Date.parse(snapshot.time) : tick
  const hosts = snapshot?.hosts ?? []
  const active = hosts.filter((h) => !h.removed)

  return (
    <Page width="max-w-none" className={pageClass}>
      <PageHeader
        title="Machines"
        sub={`Servers that run sandboxes. Each run gets its own sandbox on one machine.${snapshot ? ` ${fleetLine(hosts)}` : ""}`}
        action={
          <div className="flex items-center gap-4">
            <IconButton label="Lifetime defaults" variant="secondary" asChild>
              <Link href="/settings/lifetimes"><SlidersHorizontalIcon /></Link>
            </IconButton>
            <IconButton label="Add a machine" variant="default" className="rounded-full" onClick={() => setAdding(true)}>
              <PlusIcon />
            </IconButton>
          </div>
        }
      />
      {!snapshot && <Empty title="Loading" />}
      {active.length > 0 && (
        // As many machines across as fit at 260px, at least three at the
        // narrowest window; fewer machines share the width between them.
        <div className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,260px),1fr))] gap-4">
          {active.map((h) => (
            <MachineCard key={h.id} host={h} runs={runs ?? []} now={now} server={version?.version} onRevoke={setRemoving} />
          ))}
        </div>
      )}
      {snapshot && active.length === 0 && <Empty title="No machine has joined yet">Add one with the command below.</Empty>}
      <div className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,400px),1fr))] items-start gap-4">
        <LimitsBox settings={settings} images={images} />
        <AddMachineBox hosts={hosts} tokens={tokens ?? []} now={now} refreshTokens={refreshTokens} />
      </div>
      <Revoked hosts={hosts.filter((h) => h.removed)} />
      <AddMachineDialog open={adding} onOpenChange={setAdding} hosts={hosts} now={now} onMade={refreshTokens} />
      <RemoveHost host={removing} onClose={() => setRemoving(undefined)} />
    </Page>
  )
}

const channels: Record<ConnKind, { name: string; what: string }> = {
  control: { name: "Control", what: "commands and events" },
  data: { name: "Data", what: "previews" },
  egress: { name: "Egress", what: "model APIs and internet for sandboxes, asked by the host" },
}

function Figure({ value, sub, className }: { value: string; sub: ReactNode; className?: string }) {
  return (
    <span className={cn("flex w-28 shrink-0 flex-col", className)}>
      <span className="tnum">{value}</span>
      <span className="text-[12.5px] text-dim tnum">{sub}</span>
    </span>
  )
}

function Channel({ host, kind, now, history }: { host: HostView; kind: ConnKind; now: number; history: Map<string, Sample[]> }) {
  const c: ConnStatus | undefined = host.conns.find((x) => x.kind === kind)
  const samples = history.get(`${host.id}/${kind}`) ?? []
  const own = host.info?.extra?.link?.find((d) => d.kind === kind)
  const { name, what } = channels[kind]
  // On egress the host asks, so the host measures the round trip.
  const rtt = kind === "egress" ? own?.rttMillis : c?.rttMillis
  if (!c) {
    return (
      <div className="flex min-h-11 flex-col justify-center py-1">
        <span className="font-semibold">{name} is not connected</span>
        <span className="text-[12.5px] text-dim">
          {own ? `The host says ${own.state}, attempt ${own.attempts}${own.lastError ? `: ${own.lastError}` : ""}` : what}
        </span>
      </div>
    )
  }
  return (
    <div className="flex min-h-11 flex-wrap items-center gap-x-6 gap-y-2 py-1">
      <span className="flex min-w-48 flex-1 flex-col">
        <span className="font-medium">{name}</span>
        <span className="text-[12.5px] text-dim">Open for {span(c.since, now)} · {what}</span>
      </span>
      <Figure value={rtt ? `${rtt.toFixed(1)} ms` : "–"} sub={<Sparkline className="h-4.5" values={samples.map((s) => s.rtt).filter((v) => v > 0)} />} />
      <Figure value={rate(samples.at(-1)?.inRate ?? 0)} sub={`in, ${bytes(c.bytesIn)}`} />
      <Figure value={rate(samples.at(-1)?.outRate ?? 0)} sub={`out, ${bytes(c.bytesOut)}`} />
      <Figure value={`${c.streamsActive} of ${c.maxStreams}`} sub="streams" className="w-20 text-right" />
    </div>
  )
}

// Log is the connection log of one machine, newest first. Rows are parted
// by space only.
function Log({ events, now }: { events: LinkEvent[]; now: number }) {
  if (events.length === 0) return null
  return (
    <Box className="gap-2 p-4.5">
      <BoxHead icon={<ScrollTextIcon />} title="Connection log" note={`last ${plural(events.length, "event")}`} />
      <div className="-mx-1 flex max-h-96 flex-col overflow-y-auto px-1">
        {events.map((e, i) => (
          <div key={i} className="flex min-h-7.5 min-w-0 items-baseline gap-3 py-1 text-sm">
            <span className="w-16 shrink-0 text-dim tnum">{span(e.time, now)}</span>
            <span className={cn("shrink-0", /refused|interrupted|removed|closed/.test(e.what) && "font-semibold")}>{e.kind ? `${e.kind} ${e.what}` : e.what}</span>
            <span className="min-w-0 truncate text-muted-foreground" title={e.detail}>{e.detail}</span>
          </div>
        ))}
      </div>
    </Box>
  )
}

// headline is the sentence under a machine's name: how it is, and since
// when.
function headline(host: HostView, now: number): string {
  switch (standing(host)) {
    case "revoked":
      return `Revoked ${time(host.removed)}${host.removedWhy ? `: ${host.removedWhy}` : ""}.`
    case "offline": {
      const last = ago(host.lastSeen, now)
      return `Not connected${last ? `, last seen ${last}` : ""}.`
    }
    case "attention":
      return `${problem(host) ?? hostState(host)}.`
    case "online": {
      const control = host.conns.find((c) => c.kind === "control")
      return `Connected for ${span(control?.since, now)}. All three connections are up and mirroring is live.`
    }
  }
}

// About is what the machine reports of itself: size, isolation, image and
// the way out for its sandboxes.
function About({ host, now }: { host: HostView; now: number }) {
  const info = host.info
  const rows: [string, ReactNode][] = []
  if (!info) rows.push(["Report", host.infoError ?? "No report yet"])
  else {
    const iso = isolationLabel(info.runtime)
    rows.push(
      ["Size", specs(info)],
      ["Load", `${info.load1.toFixed(2)}, measured ${ago(host.infoAt, now) ?? "–"}`],
      ["Isolation", `${iso.name}, ${iso.detail}`],
      ["Docker", <span key="docker" className="mono">{info.docker || "–"} · runtime {info.runtime || "–"}</span>],
      ["Sandbox image", <span key="image" title={info.image}><span className="mono">{info.image}</span>{info.imageReady ? " · ready" : " · missing"}</span>],
    )
    const out = info.egress
    if (out?.problem) rows.push(["Way out", `None: ${out.problem}`])
    else if (out) {
      rows.push(
        ["Way out", `Through ${out.gateway} · network ${out.network} · firewall ${out.firewall}`],
        ["Requests out", (
          <Link key="requests" href="/settings/network" className="tnum underline-offset-3 hover:underline">
            {out.requests.toLocaleString()} · {out.denied} refused · {out.active} open
          </Link>
        )],
      )
    }
    const errors = info.errors ?? []
    errors.forEach((e, i) => rows.push([errors.length > 1 ? `Error ${i + 1}` : "Error", <span key={e} title={e}>{e}</span>]))
  }
  return (
    <Box className="gap-3 p-4.5">
      <BoxHead icon={<CpuIcon />} title="Machine" note={info ? `${info.os}/${info.arch}` : undefined} />
      <Facts className="grid-cols-[120px_minmax(0,1fr)] gap-x-3 gap-y-2.5" items={rows} />
    </Box>
  )
}

// Identity is how the machine mirrors its runs to the server and how it
// proves who it is.
function Identity({ host, now }: { host: HostView; now: number }) {
  const conn = host.conns[0]
  const sync = host.sync
  const rows: [string, ReactNode][] = [
    ["Events", `${sync.events.toLocaleString()} this session${sync.lastEvent ? `, the last ${span(sync.lastEvent, now)} ago` : ""}`],
    ["Runs here", String(host.runs)],
  ]
  if (sync.lastError) rows.push(["Last error", <span key="error" title={sync.lastError}>{sync.lastError}</span>])
  rows.push(
    ["Joined", time(host.created)],
    ["Certificate", <span key="serial" className="mono">{host.certSerial || "–"}</span>],
    ["Fingerprint", <span key="fingerprint" className="mono" title={host.certFingerprint}>{host.certFingerprint || "–"}</span>],
    ["Valid until", time(host.certExpires)],
    ["Encryption", conn ? [conn.tlsVersion && `TLS ${conn.tlsVersion}`, conn.cipher].filter(Boolean).join(" · ") || "–" : "–"],
    ["Connects from", <span key="remote" className="mono">{conn?.remote || "–"}</span>],
  )
  return (
    <Box className="gap-3 p-4.5">
      <BoxHead icon={<FingerprintIcon />} title="Mirroring and identity" note={`${sync.state} for ${span(sync.since, now)}`} />
      <Facts className="grid-cols-[120px_minmax(0,1fr)] gap-x-3 gap-y-2.5" items={rows} />
    </Box>
  )
}

export function HostPage({ id }: { id: string }) {
  const { snapshot, history } = useHosts()
  const { data: runs } = useRuns()
  const { data: version } = usePolled(api.version, 0)
  const [removing, setRemoving] = useState<HostView>()
  const now = snapshot ? Date.parse(snapshot.time) : 0
  const host = snapshot?.hosts.find((h) => h.id === id)
  const events = useMemo(() => (snapshot?.log ?? []).filter((e) => e.host === id).slice(-50).reverse(), [snapshot, id])
  if (!snapshot) return <Page width="max-w-none" className={pageClass}><Empty title="Loading" /></Page>
  if (!host) {
    return (
      <Page width="max-w-none" className={pageClass}>
        <PageHeader title="No such machine" sub="It is not in this fleet. The machines that are have their own pages under Machines." />
      </Page>
    )
  }
  return (
    <Page width="max-w-none" className={pageClass}>
      <PageHeader
        title={host.name}
        badge={<StandingPill host={host} />}
        sub={headline(host, now)}
        action={!host.local && !host.removed && (
          <IconButton label="Revoke this machine" variant="secondary" onClick={() => setRemoving(host)}><UnplugIcon /></IconButton>
        )}
      />
      <div className="flex flex-col gap-4">
        <Box className="@container gap-4 p-4.5">
          <BoxHead icon={<GaugeIcon />} title="Load and sandboxes" note={specLine(host)} />
          <MachineFigures host={host} runs={runs ?? []} />
          <AgentLine host={host} now={now} server={version?.version} />
        </Box>
        {!host.removed && (
          <Box className="gap-2 p-4.5">
            <BoxHead icon={<CableIcon />} title="Connections" note={`${host.conns.length} of 3 open`} />
            <div className="flex flex-col gap-1">
              <Channel host={host} kind="control" now={now} history={history} />
              <Channel host={host} kind="data" now={now} history={history} />
              <Channel host={host} kind="egress" now={now} history={history} />
            </div>
          </Box>
        )}
        <div className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,400px),1fr))] gap-4">
          <About host={host} now={now} />
          <Identity host={host} now={now} />
        </div>
        <Log events={events} now={now} />
      </div>
      <RemoveHost host={removing} onClose={() => setRemoving(undefined)} />
    </Page>
  )
}
