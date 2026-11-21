import { useEffect, useMemo, useState } from "react"
import { toast } from "sonner"
import { Link } from "wouter"
import { ArrowSquareOutIcon, CaretLeftIcon, CaretRightIcon } from "@phosphor-icons/react"

import {
  AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription,
  AlertDialogFooter, AlertDialogHeader, AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Input } from "@/components/ui/input"
import { Switch } from "@/components/ui/switch"
import { useHosts } from "@/hooks/use-hosts"
import { useAuth } from "@/hooks/use-auth"
import { usePolled, useRuns } from "@/hooks/use-run"
import { api, type DomainsView, type GCAction, type Run, type ServerConfig, type ServerInfo, type Settings } from "@/lib/api"
import { stateLabel, viewState } from "@/lib/states"

import { Avatar, Empty, ListCard, Page, PageHeader, Row, RowText, SectionLabel } from "./bits"
import { age, runTitle, until } from "./format"
import { StateGlyph } from "./glyph"

export function BackToSettings({ to = "/settings", label = "Settings" }: { to?: string; label?: string }) {
  return (
    <Link href={to} className="-ml-1 inline-flex items-center gap-1 self-start rounded-full px-1 text-muted-foreground text-sm hover:text-foreground">
      <CaretLeftIcon weight="bold" className="size-3.5" />
      {label}
    </Link>
  )
}

function httpsFact(d: DomainsView): string {
  if (!d.web.https) return "HTTPS off"
  if (d.certificates.some((c) => c.state === "failed")) return "HTTPS on, a certificate failed"
  if (d.certificates.length && d.certificates.every((c) => c.state === "valid")) return "HTTPS on, certificates valid"
  return "HTTPS on"
}

// SettingsPage lists the settings pages. Environments and API clients
// follow once the server has them.
export function SettingsPage() {
  const { snapshot } = useHosts()
  const { data: runs } = useRuns()
  const { data: settings } = usePolled(api.settings, 0)
  const { data: creds } = usePolled(api.credentials, 0)
  const { data: egress } = usePolled(() => api.egress(undefined, 1), 0)
  const { data: profiles } = usePolled(api.profiles, 0)
  const { data: lib } = usePolled(api.library, 0)
  const { data: domains } = usePolled(api.domains, 0)
  const { data: git } = usePolled(api.git, 0)
  const defaultWorker = profiles?.profiles.find((p) => p.role === "worker" && p.default)
  const credFact = creds
    ? creds.credentials.length === 0
      ? "none yet, runs cannot start"
      : `${creds.credentials.length} connected`
    : ""
  const hosts = (snapshot?.hosts ?? []).filter((h) => !h.removed)
  const awake = (runs ?? []).filter((r) => r.container).length
  const { user } = useAuth()
  const admin = user?.role === "admin"
  const pages = [
    { href: "/settings/profiles", title: "Agent profiles", sub: "Agent, model, effort, mode and credential, per role", fact: profiles ? `${profiles.profiles.length} · new runs use ${defaultWorker?.name ?? "none"}` : "" },
    { href: "/settings/library", title: "Skills and helpers", sub: "Instructions and smaller agents that profiles give their agents", fact: lib ? `${lib.skills.length} skills · ${lib.helpers.length} helpers` : "" },
    { href: "/settings/credentials", title: "Credentials", sub: "Subscriptions and API keys the agents borrow", fact: credFact },
    { href: "/settings/git", title: "Git and GitHub", sub: "Repositories runs work in, their branches and pull requests", fact: git ? (git.token ? `connected as ${git.git.login}` : "not connected") : "" },
    { href: "/settings/network", title: "Network", sub: "Where sandboxes may connect, and what went out", fact: egress ? (egress.policy.open ? "any public address" : `${egress.policy.allow.length} destinations allowed`) : "" },
    { href: "/settings/hosts", title: "Hosts", sub: "Machines that run sandboxes, and adding new ones", fact: hosts.length ? `${hosts.filter((h) => h.connected).length} of ${hosts.length} online` : "" },
    { href: "/settings/image", title: "Sandbox image", sub: "What sandboxes start from, and getting it to every host", fact: "" },
    { href: "/settings/sandboxes", title: "Sandboxes and runs", sub: "What is awake, what is kept, and cleaning up", fact: runs ? `${awake} awake · ${runs.length} runs` : "" },
    { href: "/settings/lifetimes", title: "Lifetime defaults", sub: "How long sandboxes stay awake and work is kept", fact: settings ? `sleeps after ${settings.idleTimeout}` : "" },
    { href: "/settings/domains", title: "Domains and HTTPS", sub: "Where the interface and previews are reached, and their certificates", fact: domains ? httpsFact(domains) : "" },
    ...(admin ? [{ href: "/settings/people", title: "People and access", sub: "Who may use Factory, and invitations", fact: "" }] : []),
    { href: "/settings/integrations", title: "Integrations", sub: "Factory as an MCP server for other agents, and webhooks", fact: "" },
    { href: "/settings/account", title: "Your account", sub: "Your passkeys and API keys", fact: user?.name ?? "" },
    { href: "/settings/server", title: "Server", sub: "Where hosts connect, and how the service was started", fact: "" },
  ]
  return (
    <Page>
      <PageHeader title="Settings" sub="For everyone who uses this server." />
      <ListCard>
        {pages.map((p) => (
          <Row key={p.href} href={p.href}>
            <RowText title={p.title} sub={p.sub} />
            {p.fact && <span className="text-muted-foreground text-sm tnum">{p.fact}</span>}
            <CaretRightIcon weight="bold" className="size-3.5 text-muted-foreground" />
          </Row>
        ))}
      </ListCard>
      <ListCard>
        <a href="/docs/" target="_blank" rel="noreferrer" className="flex min-h-(--row-h) w-full items-center gap-3 px-4 py-2.5 text-left transition-colors duration-(--duration-quick) hover:bg-muted">
          <RowText title="Documentation" sub="How Factory works, how to run it, and the reference for its API and events" />
          <ArrowSquareOutIcon weight="bold" className="size-3.5 text-muted-foreground" />
        </a>
      </ListCard>
    </Page>
  )
}

const lifetimes: { key: Exclude<keyof Settings, "wakeOnVisit" | "compactAt">; label: string; help: string }[] = [
  { key: "idleTimeout", label: "Idle timeout", help: "How long a sandbox waits for the next message before it sleeps. 0s sleeps right away, never stays awake." },
  { key: "maxLifetime", label: "Longest sandbox life", help: "A sandbox is replaced after this long, even while it works." },
  { key: "maxTurnRuntime", label: "Longest turn", help: "A turn that runs longer is stopped. Time spent waiting for an answer does not count." },
  { key: "keep", label: "Retention", help: "How long a run's work state stays after its last turn." },
]

export function LifetimesPage() {
  const [settings, setSettings] = useState<Settings>()
  const [draft, setDraft] = useState<Partial<Settings>>({})
  useEffect(() => {
    api.settings().then(setSettings, (e) => toast.error(e.message))
  }, [])
  const save = () =>
    api.saveSettings(draft).then((s) => { setSettings(s); setDraft({}); toast.success("Saved. Every connected host has it now.") }, (e) => toast.error(e.message))
  const changed = Object.keys(draft).length > 0
  return (
    <Page>
      <PageHeader
        back={<BackToSettings />}
        title="Lifetime defaults"
        sub="For every host. Durations like 30s, 15m, 12h or 7d. A run can choose its own idle timeout and retention."
        action={<Button size="lg" onClick={save} disabled={!changed}>Save</Button>}
      />
      {settings && (
        <ListCard>
          {lifetimes.map((f) => (
            <Row key={f.key} className="flex-wrap">
              <RowText className="basis-64" title={<label htmlFor={f.key}>{f.label}</label>} sub={<span className="whitespace-normal">{f.help}</span>} />
              <Input
                id={f.key}
                className="mono w-32"
                value={draft[f.key] ?? settings[f.key]}
                onChange={(e) => setDraft((d) => ({ ...d, [f.key]: e.target.value }))}
                onKeyDown={(e) => e.key === "Enter" && changed && save()}
              />
            </Row>
          ))}
        </ListCard>
      )}
      {settings && (
        <section className="flex flex-col gap-2.5">
          <SectionLabel className="px-1">Context before sleep</SectionLabel>
          <ListCard>
            <Row className="flex-wrap">
              <RowText
                className="basis-64"
                title={<label htmlFor="compactAt">Compact from</label>}
                sub={<span className="whitespace-normal">Tokens in the agent's context. A sandbox about to sleep with more has its agent compact the context first, while the prompt cache is still warm, so the next message does not pay for all of it again. 0 never. Agents without a compact command sleep as they are.</span>}
              />
              <Input
                id="compactAt"
                inputMode="numeric"
                className="mono w-32"
                value={draft.compactAt ?? settings.compactAt}
                onChange={(e) => setDraft((d) => ({ ...d, compactAt: Number(e.target.value.replace(/\D/g, "")) }))}
                onKeyDown={(e) => e.key === "Enter" && changed && save()}
              />
            </Row>
          </ListCard>
        </section>
      )}
      {settings && (
        <section className="flex flex-col gap-2.5">
          <SectionLabel className="px-1">Previews after sleep</SectionLabel>
          <ListCard>
            <label className="flex min-h-(--row-h) items-center gap-3 px-4 py-2.5">
              <RowText
                title="Wake a sleeping sandbox when its preview is opened"
                sub={<span className="whitespace-normal">It starts again with the servers the run remembers, at most once a minute. Anyone who has a preview's address can then wake its sandbox. A run can choose otherwise in its preview.</span>}
              />
              <Switch
                checked={draft.wakeOnVisit ?? settings.wakeOnVisit}
                onCheckedChange={(wakeOnVisit) => setDraft((d) => ({ ...d, wakeOnVisit }))}
                aria-label="Wake a sleeping sandbox when its preview is opened"
              />
            </label>
          </ListCard>
        </section>
      )}
    </Page>
  )
}

export function ServerPage() {
  const [data, setData] = useState<{ info: ServerInfo; config: ServerConfig }>()
  const [draft, setDraft] = useState<ServerConfig>()
  useEffect(() => {
    api.server().then((d) => { setData(d); setDraft(d.config) }, (e) => toast.error(e.message))
  }, [])
  const changed = !!data && JSON.stringify(draft) !== JSON.stringify(data.config)
  const save = () =>
    draft && api.saveServerConfig(draft).then((d) => { setData(d); setDraft(d.config); toast.success("Saved. It applies at once.") }, (e) => toast.error(e.message))
  const info = data?.info
  return (
    <Page>
      <PageHeader
        back={<BackToSettings />}
        title="Server"
        sub="These apply at once, without a restart."
        action={<Button size="lg" onClick={save} disabled={!changed}>Save</Button>}
      />
      {info && draft && (
        <>
          <ListCard>
            <Row className="flex-wrap">
              <RowText className="basis-64" title={<label htmlFor="linkPublic">Address hosts connect to</label>} sub={<span className="whitespace-normal">host:port, written into join commands. Use a name every new host can reach.</span>} />
              <Input id="linkPublic" className="mono w-64" value={draft.linkPublic} onChange={(e) => setDraft({ ...draft, linkPublic: e.target.value })} />
            </Row>
            <Row href="/settings/domains">
              <RowText title="Domains and HTTPS" sub={draft.previewDomain ? `Previews under ${draft.previewDomain}` : "The interface's domain, previews and certificates"} />
              <CaretRightIcon weight="bold" className="size-3.5 text-muted-foreground" />
            </Row>
          </ListCard>
          <section className="flex flex-col gap-2.5">
            <SectionLabel className="px-1">Set when the service starts</SectionLabel>
            <ListCard>
              {([
                ["Version", info.version],
                ["API and web interface", info.apiAddr],
                ["Link port, where hosts connect", info.linkListen],
                ["Preview listener", info.previewAddr || "off"],
                ["Authority fingerprint", info.caFingerprint],
                ["Binary checksum", info.binarySum],
                ["Data directory", info.dataDir],
              ] as [string, string][]).map(([k, v]) => (
                <Row key={k}>
                  <RowText strong={false} title={k} className="basis-56 shrink-0 grow-0" />
                  <span className="mono min-w-0 flex-1 truncate text-right" title={v}>{v}</span>
                </Row>
              ))}
            </ListCard>
          </section>
        </>
      )}
    </Page>
  )
}

function expiry(r: Run): string {
  if (r.state === "expired") return "removed"
  if (r.expiresAt) return `work removed ${until(r.expiresAt)}`
  return "work kept while active"
}

// SandboxesPage lists every run with its sandbox and work state, for bulk
// sleep and delete, and runs the cleanup with a dry run first.
export function SandboxesPage() {
  const { data: runs, refresh } = useRuns()
  const { snapshot } = useHosts()
  const names = new Map((snapshot?.hosts ?? []).map((h) => [h.id, h.name]))
  const [picked, setPicked] = useState<Set<string>>(new Set())
  const [actions, setActions] = useState<GCAction[]>()
  const [dry, setDry] = useState(true)
  const [confirm, setConfirm] = useState(false)
  const [busy, setBusy] = useState(false)
  const list = useMemo(
    () => (runs ?? []).slice().sort((a, b) => Number(!!b.container) - Number(!!a.container) || b.updated.localeCompare(a.updated)),
    [runs],
  )
  const live = list.filter((r) => r.state !== "expired")
  const chosen = list.filter((r) => picked.has(r.id))
  const toggle = (id: string, on: boolean) =>
    setPicked((s) => {
      const n = new Set(s)
      if (on) n.add(id)
      else n.delete(id)
      return n
    })
  const bulk = async (what: "sleep" | "remove") => {
    setBusy(true)
    const targets = chosen.filter((r) => (what === "sleep" ? !!r.container : r.state !== "expired"))
    const results = await Promise.allSettled(targets.map((r) => (what === "sleep" ? api.sleep(r.id) : api.remove(r.id))))
    const failed = results.filter((x) => x.status === "rejected").length
    if (failed) toast.error(`${failed} of ${targets.length} did not work`)
    else toast.success(what === "sleep" ? `${targets.length} put to sleep` : `Work of ${targets.length} deleted`)
    setPicked(new Set())
    setBusy(false)
    refresh()
  }
  const gc = (dryRun: boolean) =>
    api.gc(dryRun).then((a) => { setActions(a); setDry(dryRun); if (!dryRun) refresh() }, (e) => toast.error(e.message))

  return (
    <Page>
      <PageHeader
        back={<BackToSettings />}
        title="Sandboxes and runs"
        sub="What is awake and what is kept, on every host. Cleanup also runs every minute on its own."
        action={<Button size="lg" variant="secondary" onClick={() => gc(true)}>Preview cleanup</Button>}
      />

      {actions && (
        <section className="flex flex-col gap-2.5 rounded-xl border bg-card p-4 shadow-float">
          <div className="flex flex-wrap items-center gap-2">
            <span className="flex-1 font-semibold">
              {actions.length === 0 ? "Nothing to clean up" : dry ? `Cleanup would do ${actions.length} ${actions.length === 1 ? "thing" : "things"}` : `Cleaned up ${actions.length} ${actions.length === 1 ? "thing" : "things"}`}
            </span>
            {dry && actions.length > 0 && <Button onClick={() => gc(false)}>Clean up now</Button>}
            <Button variant="ghost" onClick={() => setActions(undefined)}>Close</Button>
          </div>
          {actions.length > 0 && (
            <ListCard className="shadow-none">
              {actions.map((a, i) => (
                <Row key={i}>
                  <RowText title={<>{a.do} <span className="mono font-normal">{a.kind} {a.name}</span></>} sub={a.error ? `${a.reason} · failed: ${a.error}` : a.reason} />
                </Row>
              ))}
            </ListCard>
          )}
        </section>
      )}

      <div className="flex flex-wrap items-center gap-2">
        <label className="flex items-center gap-2.5 px-1 text-muted-foreground text-sm">
          <Checkbox
            checked={live.length > 0 && live.every((r) => picked.has(r.id)) ? true : picked.size > 0 ? "indeterminate" : false}
            onCheckedChange={(on) => setPicked(on ? new Set(live.map((r) => r.id)) : new Set())}
            aria-label="Choose all"
          />
          {picked.size > 0 ? `${picked.size} chosen` : `${live.length} runs with work state`}
        </label>
        <span className="flex-1" />
        <Button variant="secondary" disabled={busy || !chosen.some((r) => r.container)} onClick={() => bulk("sleep")}>Put to sleep</Button>
        <Button variant="outline" disabled={busy || !chosen.some((r) => r.state !== "expired")} onClick={() => setConfirm(true)}>Delete work</Button>
      </div>

      {runs && list.length === 0 ? (
        <Empty title="No runs yet" />
      ) : (
        <ListCard>
          {list.map((r) => {
            const s = viewState(r)
            return (
              <div key={r.id} className="flex min-h-(--row-h) items-center gap-3 px-4 py-2.5">
                <Checkbox checked={picked.has(r.id)} disabled={r.state === "expired"} onCheckedChange={(on) => toggle(r.id, !!on)} aria-label={`Choose ${runTitle(r)}`} />
                <StateGlyph state={s} size={18} />
                <Link href={`/runs/${r.id}`} className="min-w-0 flex-1 hover:underline">
                  <RowText title={runTitle(r)} sub={`${stateLabel[s]} · ${r.container ? "sandbox awake" : "no sandbox"} · ${expiry(r)}`} />
                </Link>
                <span className="hidden w-28 truncate text-right text-muted-foreground text-sm md:block">{r.host ? (names.get(r.host) ?? r.host) : ""}</span>
                <span className="w-14 text-right text-muted-foreground text-sm tnum">{age(r.created)}</span>
                <Avatar name={r.owner} />
              </div>
            )
          })}
        </ListCard>
      )}

      <AlertDialog open={confirm} onOpenChange={setConfirm}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete the work of {chosen.length} {chosen.length === 1 ? "run" : "runs"}?</AlertDialogTitle>
            <AlertDialogDescription>
              Their sandboxes stop and their work state is removed. The conversations stay readable, but the runs cannot continue.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Keep them</AlertDialogCancel>
            <AlertDialogAction variant="destructive" onClick={() => bulk("remove")}>Delete</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Page>
  )
}
