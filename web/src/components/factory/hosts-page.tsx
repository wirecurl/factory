import { useEffect, useMemo, useState } from "react"
import { toast } from "sonner"
import { Link } from "wouter"
import { CheckIcon, CopyIcon, DotsThreeIcon } from "@phosphor-icons/react"

import {
  AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription,
  AlertDialogFooter, AlertDialogHeader, AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { useHosts, type Sample } from "@/hooks/use-hosts"
import { usePolled } from "@/hooks/use-run"
import { api, type ConnKind, type ConnStatus, type HostView, type JoinToken, type LinkEvent } from "@/lib/api"
import { isolationLabel } from "@/lib/states"
import { cn } from "@/lib/utils"

import { Empty, Facts, LabeledMeter, ListCard, Page, PageHeader, Row, RowText, SectionLabel } from "./bits"
import { bytes, countdown } from "./format"
import { BackToSettings } from "./settings-page"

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
  return new Date(iso).toLocaleString([], { dateStyle: "medium", timeStyle: "short" })
}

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

// state says in words how a host is connected.
export function hostState(h: HostView): string {
  if (h.removed) return "Removed"
  if (!h.connected) return "Not connected"
  if (h.conns.length < 2) return "Connected, one channel missing"
  if (h.sync.state !== "live") return "Connected, mirroring not live"
  if (h.info && !h.info.imageReady) return "Connected, sandbox image missing"
  return "Connected"
}

function load(h: HostView) {
  const i = h.info
  if (!i) return undefined
  return {
    cpu: i.cpus > 0 ? (i.load1 / i.cpus) * 100 : 0,
    memory: i.memTotal > 0 ? ((i.memTotal - i.memFree) / i.memTotal) * 100 : 0,
    disk: i.diskTotal > 0 ? ((i.diskTotal - i.diskFree) / i.diskTotal) * 100 : 0,
  }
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
  const left = made ? Date.parse(made.token.expires) - now : 0
  const create = () => api.newToken(name.trim()).then(setMade, (e) => toast.error(e.message))
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>Add a host</DialogTitle>
          <DialogDescription>
            Any Linux machine with Docker can become a host. It connects out to this server and needs no open port.
          </DialogDescription>
        </DialogHeader>
        {!made ? (
          <form className="flex flex-col gap-3" onSubmit={(e) => { e.preventDefault(); create() }}>
            <label htmlFor="host-name" className="font-medium text-muted-foreground text-sm">Name</label>
            <Input id="host-name" autoFocus value={name} placeholder="For example fab-02" onChange={(e) => setName(e.target.value)} />
            <Button type="submit" size="lg" className="self-start">Create join command</Button>
          </form>
        ) : (
          <div className="flex flex-col gap-3">
            <p>Run this on the new machine as root or with sudo:</p>
            <div className="relative">
              <pre className="mono max-h-48 overflow-auto whitespace-pre-wrap break-all rounded-sm bg-code p-3 pr-11">{made.command}</pre>
              <Button
                size="icon-sm"
                variant="ghost"
                className="absolute top-1.5 right-1.5"
                aria-label="Copy the command"
                onClick={() => navigator.clipboard.writeText(made.command).then(() => { setCopied(true); toast.success("Command copied") }, () => toast.error("Could not copy"))}
              >
                {copied ? <CheckIcon weight="bold" /> : <CopyIcon weight="bold" />}
              </Button>
            </div>
            <p className="text-muted-foreground text-sm tnum">
              {left > 0 ? <>Works once, for the next <span className="text-foreground">{countdown(left)}</span>.</> : "The command has expired. Create a new one."}
              {" "}The machine must reach {made.server}. It checks what it downloads, makes its own key and trusts this server only by
              the fingerprint in the command.
            </p>
            <div className="flex items-center gap-2 rounded-lg border p-3">
              {joined ? (
                <><CheckIcon weight="bold" className="size-4" /> {joined.name} joined{joined.connected ? " and is connected." : ". Waiting for its connection."}</>
              ) : (
                <><span className="size-2 animate-state-pulse rounded-full bg-foreground" /> Waiting for the host to join</>
              )}
            </div>
          </div>
        )}
      </DialogContent>
    </Dialog>
  )
}

function OpenJoins({ now }: { now: number }) {
  const { data: tokens, refresh } = usePolled(api.tokens, 10000)
  const open = (tokens ?? []).filter((t) => !t.used && Date.parse(t.expires) > now)
  if (open.length === 0) return null
  return (
    <section className="flex flex-col gap-2.5">
      <SectionLabel className="px-1">Open join commands</SectionLabel>
      <ListCard>
        {open.map((t) => (
          <Row key={t.hash}>
            <RowText title={t.name || "Unnamed host"} sub={`Created ${time(t.created)}`} />
            <span className="text-muted-foreground text-sm tnum">expires in {countdown(Date.parse(t.expires) - now)}</span>
            <Button variant="outline" onClick={() => api.revokeToken(t.hash).then(refresh, (e) => toast.error(e.message))}>Revoke</Button>
          </Row>
        ))}
      </ListCard>
    </section>
  )
}

export function HostsPage() {
  const { snapshot } = useHosts()
  const [adding, setAdding] = useState(false)
  const [removing, setRemoving] = useState<HostView>()
  const now = snapshot ? Date.parse(snapshot.time) : Date.now()
  const hosts = snapshot?.hosts ?? []
  const active = hosts.filter((h) => !h.removed)
  const removed = hosts.filter((h) => h.removed)

  return (
    <Page>
      <PageHeader
        back={<BackToSettings />}
        title="Hosts"
        sub="The machines that run sandboxes. Each connects out to this server."
        action={<Button size="lg" onClick={() => setAdding(true)}>Add host</Button>}
      />
      {!snapshot && <Empty title="Loading" />}
      {active.length > 0 && (
        <ListCard>
          {active.map((h) => {
            const l = load(h)
            const iso = isolationLabel(h.info?.runtime)
            return (
              <div key={h.id} className="flex min-h-(--row-h) items-center gap-3 pr-2 hover:bg-muted">
                <Link href={`/settings/hosts/${h.id}`} className="flex min-w-0 flex-1 flex-wrap items-center gap-3 py-2.5 pl-4">
                  <RowText
                    className="basis-40"
                    title={<>{h.name}{h.local && <span className="font-normal text-muted-foreground"> · this server</span>}</>}
                    sub={[hostState(h), h.info && `${h.info.sandboxes} ${h.info.sandboxes === 1 ? "sandbox" : "sandboxes"}`, h.info && iso.name].filter(Boolean).join(" · ")}
                  />
                  {l && h.connected && (
                    <>
                      <LabeledMeter label="CPU" value={l.cpu} className="w-24" />
                      <LabeledMeter label="Memory" value={l.memory} className="w-24" />
                      <LabeledMeter label="Disk" value={l.disk} className="w-24" />
                    </>
                  )}
                </Link>
                {!h.local && (
                  <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                      <Button variant="ghost" size="icon" aria-label={`Actions for ${h.name}`}><DotsThreeIcon weight="bold" /></Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="end" className="w-48">
                      <DropdownMenuItem asChild><Link href={`/settings/hosts/${h.id}`}>Details</Link></DropdownMenuItem>
                      <DropdownMenuItem onSelect={() => setRemoving(h)}>Revoke</DropdownMenuItem>
                    </DropdownMenuContent>
                  </DropdownMenu>
                )}
              </div>
            )
          })}
        </ListCard>
      )}
      <OpenJoins now={now} />
      {removed.length > 0 && (
        <section className="flex flex-col gap-2.5">
          <SectionLabel className="px-1">Revoked</SectionLabel>
          <ListCard>
            {removed.map((h) => (
              <Row key={h.id}>
                <RowText strong={false} title={h.name} sub={`${time(h.removed)} · ${h.removedWhy}`} />
              </Row>
            ))}
          </ListCard>
        </section>
      )}
      <AddHost open={adding} onOpenChange={setAdding} hosts={hosts} now={now} />
      <RemoveHost host={removing} onClose={() => setRemoving(undefined)} />
    </Page>
  )
}

const channels: Record<ConnKind, { name: string; what: string }> = {
  control: { name: "Control", what: "commands and events" },
  data: { name: "Data", what: "previews" },
  egress: { name: "Egress", what: "model APIs and internet for sandboxes, asked by the host" },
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
      <Row>
        <RowText title={name} sub={own ? `Not connected · the host says ${own.state}, attempt ${own.attempts}${own.lastError ? `: ${own.lastError}` : ""}` : `Not connected · ${what}`} />
      </Row>
    )
  }
  return (
    <Row className="flex-wrap">
      <RowText className="basis-40" title={name} sub={`Open for ${span(c.since, now)} · ${what}`} />
      <span className="flex w-28 flex-col text-sm">
        <span className="tnum">{rtt ? `${rtt.toFixed(1)} ms` : "–"}</span>
        <Sparkline values={samples.map((s) => s.rtt).filter((v) => v > 0)} />
      </span>
      <span className="flex w-24 flex-col text-sm tnum">
        <span>{rate(samples.at(-1)?.inRate ?? 0)}</span>
        <span className="text-muted-foreground text-xs">in, {bytes(c.bytesIn)}</span>
      </span>
      <span className="flex w-24 flex-col text-sm tnum">
        <span>{rate(samples.at(-1)?.outRate ?? 0)}</span>
        <span className="text-muted-foreground text-xs">out, {bytes(c.bytesOut)}</span>
      </span>
      <span className="w-20 text-right text-muted-foreground text-sm tnum">{c.streamsActive} of {c.maxStreams}</span>
    </Row>
  )
}

function Log({ events, now }: { events: LinkEvent[]; now: number }) {
  if (events.length === 0) return null
  return (
    <section className="flex flex-col gap-2.5">
      <SectionLabel className="px-1">Connection log</SectionLabel>
      <ListCard className="max-h-96 overflow-y-auto">
        {events.map((e, i) => (
          <div key={i} className="flex items-baseline gap-3 px-4 py-2 text-sm">
            <span className="w-14 shrink-0 text-muted-foreground tnum">{span(e.time, now)}</span>
            <span className={cn("shrink-0", /refused|interrupted|removed/.test(e.what) && "font-medium")}>{e.kind ? `${e.kind} ${e.what}` : e.what}</span>
            <span className="min-w-0 truncate text-muted-foreground">{e.detail}</span>
          </div>
        ))}
      </ListCard>
    </section>
  )
}

export function HostPage({ id }: { id: string }) {
  const { snapshot, history } = useHosts()
  const [removing, setRemoving] = useState<HostView>()
  const now = snapshot ? Date.parse(snapshot.time) : Date.now()
  const host = snapshot?.hosts.find((h) => h.id === id)
  const events = useMemo(() => (snapshot?.log ?? []).filter((e) => e.host === id).slice(-50).reverse(), [snapshot, id])
  if (!snapshot) return <Page><Empty title="Loading" /></Page>
  if (!host) return <Page><PageHeader back={<BackToSettings to="/settings/hosts" label="Hosts" />} title="No such host" /></Page>
  const info = host.info
  const l = load(host)
  const iso = isolationLabel(info?.runtime)
  return (
    <Page>
      <PageHeader
        back={<BackToSettings to="/settings/hosts" label="Hosts" />}
        title={host.name}
        sub={`${hostState(host)}${!host.connected && host.lastSeen ? `, last seen ${span(host.lastSeen, now)} ago` : ""}`}
        action={!host.local && !host.removed && <Button variant="outline" size="lg" onClick={() => setRemoving(host)}>Revoke</Button>}
      />

      {!host.removed && (
        <section className="flex flex-col gap-2.5">
          <SectionLabel className="px-1">Connections</SectionLabel>
          <ListCard>
            <Channel host={host} kind="control" now={now} history={history} />
            <Channel host={host} kind="data" now={now} history={history} />
            <Channel host={host} kind="egress" now={now} history={history} />
          </ListCard>
        </section>
      )}

      <section className="flex flex-col gap-2.5">
        <SectionLabel className="px-1">Machine</SectionLabel>
        <ListCard>
          {info ? (
            <>
              <Row className="flex-wrap">
                <RowText className="basis-40" title={`${info.cpus} CPUs · ${info.os}/${info.arch}`} sub={`Load ${info.load1.toFixed(2)} · measured ${span(host.infoAt, now)} ago`} />
                {l && (
                  <>
                    <LabeledMeter label="CPU" value={l.cpu} className="w-24" />
                    <LabeledMeter label="Memory" value={l.memory} note={`${bytes(info.memTotal - info.memFree)} of ${bytes(info.memTotal)}`} className="w-32" />
                    <LabeledMeter label="Disk" value={l.disk} note={`${bytes(info.diskTotal - info.diskFree)} of ${bytes(info.diskTotal)}`} className="w-32" />
                  </>
                )}
              </Row>
              <Row>
                <RowText title={`${iso.name}, ${iso.detail}`} sub={`Docker ${info.docker || "–"} · runtime ${info.runtime}`} />
                <span className="text-muted-foreground text-sm">{info.sandboxes} {info.sandboxes === 1 ? "sandbox" : "sandboxes"} awake</span>
              </Row>
              <Row>
                <RowText title={info.image} sub={info.imageReady ? "Sandbox image is ready" : "Sandbox image is missing. Build it on the host."} />
              </Row>
              {info.egress && (
                <Row className="flex-wrap">
                  <RowText
                    className="basis-60"
                    title={info.egress.problem ? "Sandboxes have no way out" : `Sandboxes reach out through ${info.egress.gateway}`}
                    sub={info.egress.problem ?? `Network ${info.egress.network} · firewall ${info.egress.firewall}`}
                  />
                  {!info.egress.problem && (
                    <Link href="/settings/network" className="text-muted-foreground text-sm tnum hover:text-foreground">
                      {info.egress.requests.toLocaleString()} requests · {info.egress.denied} refused · {info.egress.active} open
                    </Link>
                  )}
                </Row>
              )}
              {info.errors?.map((e) => <Row key={e}><RowText strong={false} title={e} /></Row>)}
            </>
          ) : (
            <Row><RowText strong={false} title={host.infoError ?? "No report yet"} /></Row>
          )}
        </ListCard>
      </section>

      <section className="flex flex-col gap-2.5">
        <SectionLabel className="px-1">Mirroring and identity</SectionLabel>
        <div className="rounded-lg border bg-card p-4 shadow-card">
          <Facts
            className="grid-cols-[160px_minmax(0,1fr)]"
            items={[
              ["Mirroring", `${host.sync.state} for ${span(host.sync.since, now)}`],
              ["Events this session", host.sync.events.toLocaleString()],
              ["Last event", host.sync.lastEvent ? `${span(host.sync.lastEvent, now)} ago` : "–"],
              ["Runs on this host", String(host.runs)],
              ...(host.sync.lastError ? [["Last error", host.sync.lastError] as [string, string]] : []),
              ["Host version", <span className="mono">{info?.version ?? host.conns[0]?.hostVersion ?? "–"}</span>],
              ["Joined", time(host.created)],
              ["Certificate", <span className="mono">{host.certSerial}</span>],
              ["Fingerprint", <span className="mono" title={host.certFingerprint}>{host.certFingerprint}</span>],
              ["Valid until", time(host.certExpires)],
              ["Encryption", host.conns[0] ? `${host.conns[0].tlsVersion} · ${host.conns[0].cipher}` : "–"],
              ["Connects from", <span className="mono">{host.conns[0]?.remote ?? "–"}</span>],
            ]}
          />
        </div>
      </section>

      <Log events={events} now={now} />
      <RemoveHost host={removing} onClose={() => setRemoving(undefined)} />
    </Page>
  )
}
