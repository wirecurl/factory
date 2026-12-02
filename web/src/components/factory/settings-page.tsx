import { useEffect, useState } from "react"
import { toast } from "sonner"
import { Link } from "wouter"
import { CaretLeftIcon, CaretRightIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { useRuns } from "@/hooks/use-run"
import { api, type GCAction, type ServerConfig, type ServerInfo, type Settings, type UpdateChannel } from "@/lib/api"
import { useUpdate } from "@/hooks/use-update"

import { ListCard, Page, PageHeader, Row, SaveBar, RowText, SectionLabel } from "./bits"
import { UpdatePanel } from "./update"

// BackToSettings leads from a page beneath a page back to it: from one host
// to the hosts. The pages of the navigation itself need no way back, the
// navigation is beside them.
export function BackToSettings({ to, label }: { to?: string; label?: string }) {
  if (!to) return null
  return (
    <Link href={to} className="-ml-1 inline-flex items-center gap-1 self-start rounded-md px-1 text-muted-foreground text-sm hover:text-foreground">
      <CaretLeftIcon weight="bold" className="size-3.5" />
      {label}
    </Link>
  )
}

const lifetimes: { key: Exclude<keyof Settings, "wakeOnVisit" | "compactAt" | "handOverAt">; label: string; help: string }[] = [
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
    <Page bar={<SaveBar changed={changed} onSave={save} onDiscard={() => setDraft({})} />}>
      <PageHeader
        title="Lifetime defaults"
        sub="For every host. Durations like 30s, 15m, 12h or 7d. A run can choose its own idle timeout and retention."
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
          <SectionLabel className="px-1">The agent's context</SectionLabel>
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
            <Row className="flex-wrap">
              <RowText
                className="basis-64"
                title={<label htmlFor="handOverAt">Fresh session from</label>}
                sub={<span className="whitespace-normal">Tokens in the agent's context after a turn. With more, the agent writes a handover and the run goes on in a fresh session that starts from it and from what Factory knows of the run, so later steps no longer read the whole conversation. 0 never. Works for every agent.</span>}
              />
              <Input
                id="handOverAt"
                inputMode="numeric"
                className="mono w-32"
                value={draft.handOverAt ?? settings.handOverAt}
                onChange={(e) => setDraft((d) => ({ ...d, handOverAt: Number(e.target.value.replace(/\D/g, "")) }))}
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
  const update = useUpdate()
  const [draft, setDraft] = useState<ServerConfig>()
  useEffect(() => {
    api.server().then((d) => { setData(d); setDraft(d.config) }, (e) => toast.error(e.message))
  }, [])
  const changed = !!data && JSON.stringify(draft) !== JSON.stringify(data.config)
  const save = () =>
    draft && api.saveServerConfig(draft).then((d) => { setData(d); setDraft(d.config); update.check(); toast.success("Saved. It applies at once.") }, (e) => toast.error(e.message))
  const info = data?.info
  const updates = draft?.updates ?? {}
  const setUpdates = (u: Partial<typeof updates>) => draft && setDraft({ ...draft, updates: { ...updates, ...u } })
  return (
    <Page bar={<SaveBar changed={changed} onSave={save} onDiscard={() => data && setDraft(data.config)} />}>
      <PageHeader
        title="Server"
        sub="These apply at once, without a restart."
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
            <SectionLabel className="px-1">Updates</SectionLabel>
            <ListCard>
              <div className="px-4 py-3.5">
                <UpdatePanel update={update} />
              </div>
              <Row className="flex-wrap">
                <RowText
                  className="basis-64"
                  title="Channel"
                  sub={<span className="whitespace-normal">Development builds are made from every commit on main that passes the tests, and are looked for every five minutes. They are not releases.</span>}
                />
                <Select value={updates.channel ?? "stable"} onValueChange={(channel) => setUpdates({ channel: channel as UpdateChannel })}>
                  <SelectTrigger className="w-48" aria-label="Channel"><SelectValue /></SelectTrigger>
                  <SelectContent>
                    <SelectItem value="stable">Releases</SelectItem>
                    <SelectItem value="dev">Development builds</SelectItem>
                  </SelectContent>
                </Select>
              </Row>
              <label className="flex min-h-(--row-h) items-center gap-3 px-4 py-2.5">
                <RowText
                  title="Update by itself"
                  sub={<span className="whitespace-normal">Once no sandbox on this machine is in a turn, the server updates and restarts. Other machines follow between their turns.</span>}
                />
                <Switch checked={!!updates.auto} onCheckedChange={(auto) => setUpdates({ auto })} aria-label="Update by itself" />
              </label>
            </ListCard>
          </section>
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

// CleanupPage runs the cleanup by hand, with a dry run first. Putting runs
// to sleep and deleting their work is done on the Runs page.
export function CleanupPage() {
  const { refresh } = useRuns()
  const [actions, setActions] = useState<GCAction[]>()
  const [dry, setDry] = useState(true)
  const [busy, setBusy] = useState(false)
  const gc = (dryRun: boolean) => {
    setBusy(true)
    api.gc(dryRun).then((a) => { setActions(a); setDry(dryRun); if (!dryRun) refresh() }, (e) => toast.error(e.message)).finally(() => setBusy(false))
  }
  const things = (n: number) => `${n} ${n === 1 ? "thing" : "things"}`

  return (
    <Page>
      <PageHeader
        title="Cleanup"
        sub="Removes sandboxes and work state whose time is up, on every host. It also runs every minute on its own."
        action={<Button size="lg" variant="secondary" disabled={busy} onClick={() => gc(true)}>Preview cleanup</Button>}
      />
      {!actions ? (
        <ListCard>
          <Row>
            <RowText strong={false} title="Nothing is removed by looking" sub="The preview lists what a cleanup would remove now, and why." />
          </Row>
          <Row href="/runs">
            <RowText title="Runs" sub="Put sandboxes to sleep or delete the work of single runs" />
            <CaretRightIcon weight="bold" className="size-3.5 text-muted-foreground" />
          </Row>
          <Row href="/settings/lifetimes">
            <RowText title="Lifetime defaults" sub="How long sandboxes stay awake and work is kept" />
            <CaretRightIcon weight="bold" className="size-3.5 text-muted-foreground" />
          </Row>
        </ListCard>
      ) : (
        <section className="flex flex-col gap-2.5">
          <div className="flex flex-wrap items-center gap-2 px-1">
            <SectionLabel className="flex-1 text-foreground">
              {actions.length === 0 ? "Nothing to clean up" : dry ? `Cleanup would do ${things(actions.length)}` : `Cleaned up ${things(actions.length)}`}
            </SectionLabel>
            {dry && actions.length > 0 && <Button disabled={busy} onClick={() => gc(false)}>Clean up now</Button>}
            <Button variant="ghost" onClick={() => setActions(undefined)}>Close</Button>
          </div>
          {actions.length > 0 && (
            <ListCard>
              {actions.map((a, i) => (
                <Row key={i}>
                  <RowText title={<>{a.do} <span className="mono font-normal">{a.kind} {a.name}</span></>} sub={a.error ? `${a.reason} · failed: ${a.error}` : a.reason} />
                </Row>
              ))}
            </ListCard>
          )}
        </section>
      )}
    </Page>
  )
}
