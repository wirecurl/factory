import { useEffect, useMemo, useState } from "react"
import { toast } from "sonner"
import { CheckIcon, CopyIcon, PlusIcon, ServerIcon, Trash2Icon } from "lucide-react"

import {
  AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription,
  AlertDialogFooter, AlertDialogHeader, AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { useHosts, type Sample } from "@/hooks/use-hosts"
import { api, type ConnStatus, type HostView, type JoinToken, type LinkEvent } from "@/lib/api"
import { cn } from "@/lib/utils"

import { bytes } from "./format"

// span says how long ago an instant was, relative to now, to the second.
export function span(iso: string | undefined, now: number): string {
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
  return new Date(iso).toLocaleString()
}

function Sparkline({ values, className }: { values: number[]; className?: string }) {
  if (values.length < 2) return <span className={cn("inline-block h-5 w-24", className)} />
  const max = Math.max(...values, 0.001)
  const pts = values.map((v, i) => `${(i / (values.length - 1)) * 96},${18 - (v / max) * 16}`).join(" ")
  return (
    <svg viewBox="0 0 96 20" className={cn("inline-block h-5 w-24 text-primary", className)} preserveAspectRatio="none">
      <polyline points={pts} fill="none" stroke="currentColor" strokeWidth="1.5" vectorEffect="non-scaling-stroke" />
    </svg>
  )
}

type Health = "connected" | "partial" | "offline" | "removed"

function health(h: HostView): Health {
  if (h.removed) return "removed"
  if (!h.connected) return "offline"
  return h.conns.length < 2 || h.sync.state !== "live" ? "partial" : "connected"
}

const healthText: Record<Health, string> = {
  connected: "Connected",
  partial: "Connected, not complete",
  offline: "Not connected",
  removed: "Removed",
}

export function HealthDot({ h }: { h: Health }) {
  return (
    <span className="relative flex size-2.5">
      {h === "connected" && <span className="absolute inline-flex size-full animate-ping rounded-full bg-emerald-400 opacity-60" />}
      <span className={cn("relative inline-flex size-2.5 rounded-full",
        h === "connected" && "bg-emerald-500", h === "partial" && "bg-amber-500",
        h === "offline" && "bg-red-500", h === "removed" && "bg-muted-foreground")} />
    </span>
  )
}

function Row({ label, children, mono }: { label: string; children: React.ReactNode; mono?: boolean }) {
  return (
    <div className="flex justify-between gap-4 py-1 text-sm">
      <span className="shrink-0 text-muted-foreground">{label}</span>
      <span className={cn("min-w-0 truncate text-right", mono && "font-mono text-xs leading-5")}>{children}</span>
    </div>
  )
}

function Meter({ used, total }: { used: number; total: number }) {
  const p = total > 0 ? Math.min(100, (used / total) * 100) : 0
  return (
    <span className="inline-flex items-center gap-2">
      <span className="inline-block h-1.5 w-20 overflow-hidden rounded-full bg-muted">
        <span className={cn("block h-full rounded-full", p > 90 ? "bg-red-500" : p > 75 ? "bg-amber-500" : "bg-primary")} style={{ width: `${p}%` }} />
      </span>
      {bytes(used)} / {bytes(total)}
    </span>
  )
}

function Section({ title, children, className }: { title: string; children: React.ReactNode; className?: string }) {
  return (
    <section className={cn("rounded-lg border p-3", className)}>
      <h3 className="mb-1.5 font-medium text-muted-foreground text-xs uppercase tracking-wide">{title}</h3>
      {children}
    </section>
  )
}

function ConnTable({ host, now, history }: { host: HostView; now: number; history: Map<string, Sample[]> }) {
  const byKind = new Map(host.conns.map((c) => [c.kind, c]))
  const own = new Map((host.info?.extra?.link ?? []).map((d) => [d.kind, d]))
  return (
    <div className="overflow-x-auto">
      <table className="w-full min-w-[720px] text-sm">
        <thead className="text-left text-muted-foreground text-xs">
          <tr>
            <th className="py-1 pr-3 font-normal">Channel</th>
            <th className="pr-3 font-normal">State</th>
            <th className="pr-3 font-normal">Round trip</th>
            <th className="pr-3 font-normal">Received</th>
            <th className="pr-3 font-normal">Sent</th>
            <th className="pr-3 font-normal">Streams</th>
            <th className="pr-3 font-normal">From</th>
            <th className="font-normal">Encryption</th>
          </tr>
        </thead>
        <tbody>
          {(["control", "data"] as const).map((kind) => {
            const c: ConnStatus | undefined = byKind.get(kind)
            const samples = history.get(`${host.id}/${kind}`) ?? []
            const d = own.get(kind)
            return (
              <tr key={kind} className="border-t align-top">
                <td className="py-2 pr-3">
                  <div className="font-medium">{kind === "control" ? "Control" : "Data"}</div>
                  <div className="text-muted-foreground text-xs">{kind === "control" ? "commands, events" : "previews"}</div>
                </td>
                {c ? (
                  <>
                    <td className="py-2 pr-3">
                      <div className="text-emerald-600 dark:text-emerald-400">open {span(c.since, now)}</div>
                      <div className="text-muted-foreground text-xs">
                        ping {span(c.lastPing, now)} ago{c.pingFailures > 0 && <span className="text-amber-600"> · {c.pingFailures} missed</span>}
                      </div>
                    </td>
                    <td className="py-2 pr-3">
                      <div className="tabular-nums">{c.rttMillis.toFixed(2)} ms</div>
                      <Sparkline values={samples.map((s) => s.rtt)} />
                    </td>
                    <td className="py-2 pr-3 tabular-nums">
                      <div>{bytes(c.bytesIn)}</div>
                      <div className="text-muted-foreground text-xs">{rate(samples.at(-1)?.inRate ?? 0)}</div>
                    </td>
                    <td className="py-2 pr-3 tabular-nums">
                      <div>{bytes(c.bytesOut)}</div>
                      <div className="text-muted-foreground text-xs">{rate(samples.at(-1)?.outRate ?? 0)}</div>
                    </td>
                    <td className="py-2 pr-3 tabular-nums">{c.streamsActive} <span className="text-muted-foreground text-xs">of {c.maxStreams}</span></td>
                    <td className="py-2 pr-3 font-mono text-xs">{c.remote}</td>
                    <td className="py-2 text-xs">{c.tlsVersion}<div className="text-muted-foreground">{c.cipher}</div></td>
                  </>
                ) : (
                  <td colSpan={7} className="py-2 text-red-600 dark:text-red-400">
                    not connected
                    {d && (
                      <span className="text-muted-foreground">
                        {" "}· host says: {d.state}, attempt {d.attempts}
                        {d.lastError && <>, last error: {d.lastError}</>}
                      </span>
                    )}
                  </td>
                )}
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}

function HostCard({ host, now, history, log, onRemove }: {
  host: HostView; now: number; history: Map<string, Sample[]>; log: LinkEvent[]; onRemove: () => void
}) {
  const h = health(host)
  const info = host.info
  const ownLink = info?.extra?.link ?? []
  const events = log.filter((e) => e.host === host.id).slice(-30).reverse()
  const infoAge = host.infoAt ? (now - Date.parse(host.infoAt)) / 1000 : Infinity
  return (
    <article className="space-y-3 rounded-xl border bg-card p-4 shadow-xs">
      <header className="flex flex-wrap items-center gap-3">
        <HealthDot h={h} />
        <div className="min-w-0">
          <div className="flex items-center gap-2">
            <h2 className="truncate font-semibold">{host.name}</h2>
            {host.local && <Badge variant="secondary">this server</Badge>}
          </div>
          <div className="font-mono text-muted-foreground text-xs">{host.id}</div>
        </div>
        <div className="text-sm">
          {healthText[h]}
          {h === "offline" && host.lastSeen && <span className="text-muted-foreground"> · last seen {span(host.lastSeen, now)} ago</span>}
          {h === "removed" && <span className="text-muted-foreground"> · {host.removedWhy}</span>}
        </div>
        {!host.local && !host.removed && (
          <Button variant="ghost" size="sm" className="ml-auto text-destructive" onClick={onRemove}>
            <Trash2Icon /> Remove
          </Button>
        )}
      </header>

      {!host.removed && <ConnTable host={host} now={now} history={history} />}

      <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
        <Section title="Mirroring to the server">
          <Row label="State">
            <span className={cn(host.sync.state === "live" ? "text-emerald-600 dark:text-emerald-400" : host.sync.state === "retrying" ? "text-amber-600" : "")}>
              {host.sync.state}
            </span>{" "}
            <span className="text-muted-foreground">for {span(host.sync.since, now)}</span>
          </Row>
          <Row label="Events this session">{host.sync.events.toLocaleString()}</Row>
          <Row label="Last event">{host.sync.lastEvent ? `${span(host.sync.lastEvent, now)} ago` : "–"}</Row>
          <Row label="Last heartbeat">{host.sync.lastTick ? `${span(host.sync.lastTick, now)} ago` : "–"}</Row>
          <Row label="Runs on this host">{host.runs}</Row>
          {host.sync.lastError && <Row label="Last error"><span className="text-destructive">{host.sync.lastError}</span></Row>}
        </Section>

        <Section title="Machine">
          {info ? (
            <>
              <Row label="System">{info.os}/{info.arch}, {info.cpus} CPUs, load {info.load1.toFixed(2)}</Row>
              <Row label="Memory"><Meter used={info.memTotal - info.memFree} total={info.memTotal} /></Row>
              <Row label="Disk"><Meter used={info.diskTotal - info.diskFree} total={info.diskTotal} /></Row>
              <Row label="Docker">{info.docker || "–"} · {info.runtime}</Row>
              <Row label="Image">
                <span className={info.imageReady ? "" : "text-destructive"}>{info.image} {info.imageReady ? "✓" : "missing"}</span>
              </Row>
              <Row label="Sandboxes awake">{info.sandboxes}</Row>
              <Row label="Measured">
                <span className={infoAge > 30 ? "text-amber-600" : ""}>{span(host.infoAt, now)} ago</span>
              </Row>
              {info.errors?.map((e) => <div key={e} className="text-destructive text-xs">{e}</div>)}
            </>
          ) : (
            <p className="text-muted-foreground text-sm">{host.infoError ?? "No report yet."}</p>
          )}
        </Section>

        <Section title="Identity">
          <Row label="Host version" mono>{info?.version ?? host.conns[0]?.hostVersion ?? "–"}</Row>
          <Row label="Host running for">{info ? span(info.started, now) : "–"}</Row>
          <Row label="Joined">{time(host.created)}</Row>
          <Row label="Certificate" mono>{host.certSerial}</Row>
          <Row label="Fingerprint" mono><span title={host.certFingerprint}>{host.certFingerprint.slice(0, 24)}…</span></Row>
          <Row label="Valid until">{time(host.certExpires)}</Row>
        </Section>
      </div>

      {ownLink.length > 0 && (
        <p className="text-muted-foreground text-xs">
          The host's own view:{" "}
          {ownLink.map((d) => `${d.kind} ${d.state} for ${span(d.since, now)}, ${d.attempts} ${d.attempts === 1 ? "attempt" : "attempts"}`).join(" · ")}
        </p>
      )}

      {events.length > 0 && (
        <details className="text-sm">
          <summary className="cursor-pointer text-muted-foreground text-xs">Connection log ({events.length})</summary>
          <LogTable events={events} />
        </details>
      )}
    </article>
  )
}

function LogTable({ events, names }: { events: LinkEvent[]; names?: Map<string, string> }) {
  return (
    <table className="mt-2 w-full text-xs">
      <tbody>
        {events.map((e, i) => (
          <tr key={i} className="border-t align-top">
            <td className="whitespace-nowrap py-1 pr-3 text-muted-foreground tabular-nums">{new Date(e.time).toLocaleTimeString()}</td>
            {names && <td className="whitespace-nowrap pr-3">{e.host ? (names.get(e.host) ?? e.host) : "–"}</td>}
            <td className="whitespace-nowrap pr-3">{e.kind ?? ""}</td>
            <td className={cn("whitespace-nowrap pr-3 font-medium", /refused|interrupted|removed/.test(e.what) && "text-destructive")}>{e.what}</td>
            <td className="text-muted-foreground">{e.detail}</td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

function AddHost({ open, onOpenChange, hosts, now }: { open: boolean; onOpenChange: (o: boolean) => void; hosts: HostView[]; now: number }) {
  const [name, setName] = useState("")
  const [made, setMade] = useState<{ token: JoinToken; command: string; server: string }>()
  const [copied, setCopied] = useState(false)
  useEffect(() => {
    if (!open) {
      setMade(undefined)
      setName("")
      setCopied(false)
    }
  }, [open])
  const joined = made && hosts.find((h) => Date.parse(h.created) >= Date.parse(made.token.created) && h.name === (made.token.name || h.name))
  const left = made ? Math.max(0, Math.round((Date.parse(made.token.expires) - now) / 1000)) : 0
  const create = () =>
    api.newToken(name.trim()).then(setMade, (e) => toast.error(e.message))
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>Add a host</DialogTitle>
          <DialogDescription>
            Any Linux machine with Docker can become a host. It connects out to this server; it needs no open port.
          </DialogDescription>
        </DialogHeader>
        {!made ? (
          <div className="space-y-3">
            <div className="grid gap-1.5">
              <Label htmlFor="host-name">Name</Label>
              <Input id="host-name" autoFocus value={name} placeholder="e.g. build-2" onChange={(e) => setName(e.target.value)}
                onKeyDown={(e) => e.key === "Enter" && create()} />
            </div>
            <Button onClick={create}>Create join command</Button>
          </div>
        ) : (
          <div className="space-y-3">
            <p className="text-sm">Run this on the new machine as root or with sudo:</p>
            <div className="relative">
              <pre className="max-h-48 overflow-auto whitespace-pre-wrap break-all rounded-md bg-muted p-3 pr-10 font-mono text-xs">{made.command}</pre>
              <Button size="icon-sm" variant="ghost" className="absolute top-1.5 right-1.5" aria-label="Copy the command"
                onClick={() => navigator.clipboard.writeText(made.command).then(() => { setCopied(true); toast.success("Command copied") }, () => toast.error("Could not copy"))}>
                {copied ? <CheckIcon /> : <CopyIcon />}
              </Button>
            </div>
            <ul className="list-disc space-y-1 pl-5 text-muted-foreground text-xs">
              <li>It downloads Factory from this server and checks its checksum, so the self-signed connection is safe.</li>
              <li>The host makes its own key, which never leaves it, and trusts this server only by the fingerprint in the command.</li>
              <li>It sets itself up as the systemd service factory-host. The machine must reach {made.server}.</li>
              <li>{left > 0 ? `The command works once, within the next ${Math.floor(left / 60)}:${String(left % 60).padStart(2, "0")} minutes.` : "The command has expired; create a new one."}</li>
            </ul>
            <div className={cn("flex items-center gap-2 rounded-md border p-3 text-sm", joined && "border-emerald-500/50 bg-emerald-500/5")}>
              {joined ? (
                <><HealthDot h={health(joined)} /> {joined.name} joined{joined.connected ? " and is connected." : "; waiting for its connection…"}</>
              ) : (
                <><span className="size-2.5 animate-pulse rounded-full bg-amber-500" /> Waiting for the host to join…</>
              )}
            </div>
          </div>
        )}
      </DialogContent>
    </Dialog>
  )
}

export function HostsPage() {
  const { snapshot, connected, history } = useHosts()
  const [adding, setAdding] = useState(false)
  const [removing, setRemoving] = useState<HostView>()
  const now = snapshot ? Date.parse(snapshot.time) : Date.now()
  const hosts = snapshot?.hosts ?? []
  const names = useMemo(() => new Map(hosts.map((h) => [h.id, h.name])), [hosts])
  const active = hosts.filter((h) => !h.removed)
  const removed = hosts.filter((h) => h.removed)
  const log = snapshot?.log ?? []

  return (
    <div className="h-full overflow-y-auto">
      <div className="mx-auto max-w-6xl space-y-6 p-6">
        <header className="flex flex-wrap items-center gap-3">
          <ServerIcon className="size-5" />
          <h1 className="font-semibold text-lg">Hosts</h1>
          <span className="text-muted-foreground text-sm">
            {active.filter((h) => h.connected).length} of {active.length} connected
          </span>
          <span className={cn("flex items-center gap-1.5 text-xs", connected ? "text-muted-foreground" : "text-amber-600")}>
            <span className={cn("size-1.5 rounded-full", connected ? "bg-emerald-500" : "bg-amber-500")} />
            {connected ? "live, every second" : "reconnecting…"}
          </span>
          <Button className="ml-auto" onClick={() => setAdding(true)}>
            <PlusIcon /> Add host
          </Button>
        </header>

        {!snapshot && <p className="text-muted-foreground text-sm">Loading…</p>}
        {active.map((h) => (
          <HostCard key={h.id} host={h} now={now} history={history} log={log} onRemove={() => setRemoving(h)} />
        ))}

        <section className="space-y-2">
          <h2 className="font-medium text-sm">All connection events</h2>
          <p className="text-muted-foreground text-xs">Since the server started, newest first. Refused attempts appear here too.</p>
          {log.length === 0 ? (
            <p className="text-muted-foreground text-sm">None yet.</p>
          ) : (
            <div className="max-h-80 overflow-y-auto rounded-lg border px-3">
              <LogTable events={log.slice().reverse()} names={names} />
            </div>
          )}
        </section>

        {removed.length > 0 && (
          <section className="space-y-2">
            <h2 className="font-medium text-sm">Removed hosts</h2>
            {removed.map((h) => (
              <div key={h.id} className="flex items-center gap-3 text-muted-foreground text-sm">
                <HealthDot h="removed" /> {h.name} <span className="font-mono text-xs">{h.id}</span> · {time(h.removed)} · {h.removedWhy}
              </div>
            ))}
          </section>
        )}
      </div>

      <AddHost open={adding} onOpenChange={setAdding} hosts={hosts} now={now} />
      <AlertDialog open={!!removing} onOpenChange={(o) => !o && setRemoving(undefined)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Remove {removing?.name}?</AlertDialogTitle>
            <AlertDialogDescription>
              Its connections close now and it cannot connect again. Its {removing?.runs ?? 0} runs stay readable here but cannot
              continue, because their work state is on that machine. To use the machine again, give it a new join command.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Keep it</AlertDialogCancel>
            <AlertDialogAction variant="destructive"
              onClick={() => removing && api.removeHost(removing.id).then(() => toast.success(`${removing.name} removed`), (e) => toast.error(e.message))}>
              Remove
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
