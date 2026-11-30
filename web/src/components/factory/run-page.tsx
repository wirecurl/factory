import { useCallback, useEffect, useRef, useState, type CSSProperties } from "react"
import { toast } from "sonner"
import { Link } from "wouter"
import { CaretDownIcon, SidebarSimpleIcon, TicketIcon } from "@phosphor-icons/react"

import {
  AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription,
  AlertDialogFooter, AlertDialogHeader, AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { useHosts } from "@/hooks/use-hosts"
import { columns, useLayout, workspaceBounds } from "@/hooks/use-layout"
import { useNow, useOwner, usePolled, useRun, useRunView } from "@/hooks/use-run"
import { api, type Catalog, type ConfigOption, type CredentialKind, type HostView, type Run, type RunSource, type RunUsage } from "@/lib/api"
import { agentShortName, isolationLabel, viewState, type ViewState } from "@/lib/states"
import { cn } from "@/lib/utils"

import { CredentialSelect, LimitDock } from "./credential-switch"
import { Facts } from "./bits"
import { PullRequestChip, RepoLine } from "./branch"
import { Chat } from "./chat"
import { Composer } from "./composer"
import { age, countdown, parseDuration, runTitle, tokens, until, spendLine } from "./format"
import { StateGlyph } from "./glyph"
import { ResizeHandle } from "./resize-handle"
import { openRequest, RequestDock } from "./requests"
import { ContextDock } from "./context-dock"
import { useTabs, Workspace, WorkspaceProvider } from "./workspace"

const idleChoices: [string, string][] = [
  ["default", "As set for all hosts"],
  ["0s", "Sleep right away"],
  ["5m", "5 minutes"],
  ["15m", "15 minutes"],
  ["1h", "1 hour"],
  ["never", "Until put to sleep"],
]
const keepChoices: [string, string][] = [
  ["1d", "1 day"],
  ["7d", "7 days"],
  ["30d", "30 days"],
]

// The header names the state in words; the glyph carries the shape.
const statePill: Record<ViewState, string> = {
  waiting: "Waiting for you",
  running: "Working",
  starting: "Starting",
  queued: "Queued",
  idle: "Idle",
  sleeping: "Sleeping",
  failed: "Failed",
  interrupted: "Interrupted",
  expired: "Expired",
}

// Source names the system and item a run came from, e.g. a ticket.
function Source({ source }: { source: RunSource }) {
  const text = [source.name, source.ref].filter(Boolean).join(" ")
  const inner = <><TicketIcon weight="bold" className="size-3.5 shrink-0" /><span className="truncate">{text}</span></>
  const cls = "inline-flex min-w-0 items-center gap-1.5"
  return source.url ? (
    <a href={source.url} target="_blank" rel="noreferrer" className={cn(cls, "transition-colors duration-(--duration-quick) hover:text-foreground")} title={`Started from ${text}`}>{inner}</a>
  ) : (
    <span className={cls} title={`Started from ${text}`}>{inner}</span>
  )
}

// Dot parts the facts of the header's second line.
function Dot() {
  return <span aria-hidden className="shrink-0 opacity-50">·</span>
}

// spendTitle breaks a run's use down by model and kind of token.
function spendTitle(use: RunUsage, kind?: CredentialKind): string {
  const lines = Object.entries(use.models)
    .sort(([, a], [, b]) => b.cost - a.cost)
    .map(([model, u]) => `${model}: ${spendLine(u)}, ${u.requests} requests`)
  const t = use.tokens
  lines.push(`Read ${tokens(t.input)} new, ${tokens(t.cacheRead)} from cache, ${tokens(t.cacheWrite + (t.cacheHour ?? 0))} into cache; wrote ${tokens(t.output)}`)
  lines.push(kind === "claude-subscription"
    ? "Cost is what the tokens would cost with an API key; the subscription is paid flat."
    : "Cost is at the provider's list prices.")
  return lines.join("\n")
}

// sleepsAt is when an idle sandbox goes to sleep, if it will.
function sleepsAt(run: Run, defaultIdle?: string): number | undefined {
  if (!run.container || run.state !== "idle") return undefined
  const ms = parseDuration(run.idleTimeout ?? defaultIdle)
  if (ms === undefined || ms === Infinity) return undefined
  return Date.parse(run.updated) + ms
}

function SandboxButton({ run, host, onChange }: { run: Run; host?: HostView; onChange: () => void }) {
  const now = useNow()
  const { data: settings } = usePolled(api.settings, 60000)
  const { data: creds } = usePolled(api.credentials, 60000)
  const { data: profiles } = usePolled(api.profiles, 60000)
  const { data: use } = usePolled(() => api.runUsage(run.id), 15000, [run.id])
  const prof = profiles?.profiles.find((p) => p.id === run.profile)
  const cred = creds?.credentials.find((c) => c.id === run.credential) ?? creds?.credentials.find((c) => c.default)
  const [confirm, setConfirm] = useState(false)
  const state = viewState(run)
  const expired = state === "expired"
  const awake = !!run.container
  const at = sleepsAt(run, settings?.idleTimeout)
  const idle = run.idleTimeout ?? settings?.idleTimeout
  const iso = isolationLabel(run.runtime)
  const act = (p: Promise<unknown>, ok?: string) =>
    p.then(() => { if (ok) toast.success(ok); onChange() }, (e) => toast.error(e.message))

  const where = host ? `on ${host.name}` : ""
  return (
    <>
      <Popover>
        <PopoverTrigger asChild>
          <Button variant="ghost" title="The sandbox: machine, profile, lifetime, sleep and delete">
            <StateGlyph state={awake ? "running" : expired ? "expired" : "sleeping"} size={14} label={false} still />
            <span className="text-foreground">{expired ? "Work state removed" : awake ? (host?.name ?? "Sandbox") : `Asleep${where ? ` ${where}` : ""}`}</span>
            {at && <span className="font-normal tnum max-md:hidden">sleeps in {countdown(at - now)}</span>}
            <CaretDownIcon weight="bold" className="size-3" />
          </Button>
        </PopoverTrigger>
        <PopoverContent align="end" className="w-82">
          <div className="flex flex-col gap-0.5">
            <span className="font-semibold">{expired ? "The work state is gone" : awake ? "Running in a sandbox" : "The sandbox is asleep"}</span>
            <span className="text-muted-foreground text-sm">
              {expired
                ? (run.expiredWhy ?? "Only the conversation is kept.")
                : awake
                  ? idle === "never"
                    ? "Stays awake until you put it to sleep. Your work is kept."
                    : `Sleeps after ${idle ?? "a while"} without activity. Your work is kept.`
                  : "Your work is kept. It wakes up when you reply."}
            </span>
          </div>
          <Facts
            items={[
              ["Machine", host ? <>{host.name}{!host.connected && <span className="text-muted-foreground"> · offline</span>}</> : "–"],
              ["Isolation", <>{iso.name} <span className="text-muted-foreground">· {iso.detail}</span></>],
              ["Profile", prof ? <Link href={`/settings/profiles/${prof.id}`} className="underline-offset-2 hover:underline">{prof.name}</Link> : run.profile ? "a deleted profile" : "–"],
              ["Credential", cred ? <>{cred.name}{cred.id !== run.credential && <span className="text-muted-foreground"> · default</span>}</> : "none connected"],
              ["Model use", use && use.requests > 0
                ? <span className="tnum" title={spendTitle(use, cred?.kind)}>{spendLine(use)}</span>
                : <span className="text-muted-foreground">nothing yet</span>],
              ["Started", <span className="tnum">{new Date(run.created).toLocaleString([], { dateStyle: "medium", timeStyle: "short" })}</span>],
              ...(at ? [["Sleeps in", <span className="tnum">{countdown(at - now)}</span>] as [string, React.ReactNode]] : []),
              ["Work kept", expired ? "–" : run.expiresAt ? `until removed ${until(run.expiresAt)}` : `${run.keep} after the last turn`],
            ]}
          />
          {!expired && (
            <div className="grid grid-cols-[96px_minmax(0,1fr)] items-center gap-y-2 text-sm">
              <span className="text-muted-foreground">Stay awake</span>
              <Select value={run.idleTimeout ?? "default"} onValueChange={(v) => act(api.update(run.id, { idleTimeout: v }))}>
                <SelectTrigger size="sm" className="w-full"><SelectValue /></SelectTrigger>
                <SelectContent>{idleChoices.map(([v, l]) => <SelectItem key={v} value={v}>{l}</SelectItem>)}</SelectContent>
              </Select>
              {(profiles?.profiles ?? []).some((p) => p.role === "advisor") && (
                <>
                  <span className="text-muted-foreground">Advisor</span>
                  <Select value={run.roles?.advisor ?? "off"} onValueChange={(v) => act(api.update(run.id, { roles: { advisor: v === "off" ? "" : v } }))}>
                    <SelectTrigger size="sm" className="w-full"><SelectValue /></SelectTrigger>
                    <SelectContent>
                      <SelectItem value="off">None</SelectItem>
                      {profiles!.profiles.filter((p) => p.role === "advisor").map((p) => <SelectItem key={p.id} value={p.id}>{p.name}</SelectItem>)}
                    </SelectContent>
                  </Select>
                </>
              )}
              <CredentialSelect run={run} busy={run.state === "running" || run.state === "waiting"} onChange={onChange} />
              <span className="text-muted-foreground">Keep work</span>
              <Select value={run.keep} onValueChange={(v) => act(api.update(run.id, { keep: v }))}>
                <SelectTrigger size="sm" className="w-full"><SelectValue /></SelectTrigger>
                <SelectContent>
                  {keepChoices.map(([v, l]) => <SelectItem key={v} value={v}>{l} after the last turn</SelectItem>)}
                  {!keepChoices.some(([v]) => v === run.keep) && <SelectItem value={run.keep}>{run.keep} after the last turn</SelectItem>}
                </SelectContent>
              </Select>
            </div>
          )}
          <div className="flex flex-wrap gap-1.5">
            <Button variant="secondary" disabled={!awake} onClick={() => act(api.sleep(run.id), "The sandbox is asleep")}>Sleep now</Button>
            <Button variant="secondary" disabled={awake || expired} onClick={() => act(api.wake(run.id), "The sandbox is awake")}>Wake</Button>
            <span className="flex-1" />
            <Button variant="outline" disabled={expired} onClick={() => setConfirm(true)}>Delete run</Button>
          </div>
        </PopoverContent>
      </Popover>
      <AlertDialog open={confirm} onOpenChange={setConfirm}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete the work of this run?</AlertDialogTitle>
            <AlertDialogDescription>
              The sandbox stops and its work state is removed. The conversation stays readable, but the run cannot continue.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Keep it</AlertDialogCancel>
            <AlertDialogAction variant="destructive" onClick={() => act(api.remove(run.id), "Work state deleted")}>Delete</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}

// useConfigChoices shows a change at once, before the agent confirms it or
// while the sandbox sleeps and the change waits for the next one.
export function useConfigChoices(base: ConfigOption[], chosen: Record<string, string> | undefined) {
  const [local, setLocal] = useState<Record<string, string>>({})
  useEffect(() => setLocal({}), [base])
  const options = base.map((o) => {
    const v = local[o.id] ?? chosen?.[o.id]
    return v && o.options?.some((c) => c.value === v) ? { ...o, currentValue: v } : o
  })
  return {
    options,
    set: (id: string, value: string) => setLocal((l) => ({ ...l, [id]: value })),
    reset: () => setLocal({}),
  }
}

// The width the conversation gets beside an open workspace on a wide
// screen: its column of 820px and the padding around it.
const conversationPane = 900

export function RunPage({ id, catalog }: { id: string; catalog?: Catalog }) {
  const { data: run, refresh } = useRun(id)
  const { view } = useRunView(id)
  const [owner] = useOwner()
  const { snapshot } = useHosts()
  const host = snapshot?.hosts.find((h) => h.id === run?.host)
  // A sleeping run shows the options its last sandbox reported, or the
  // host's, with the run's own choices on top.
  const config = useConfigChoices(view.options.length ? view.options : (catalog?.options ?? []), run?.config)

  const state = run ? viewState(run) : undefined
  const busy = view.openTurns.length > 0 || state === "running" || state === "waiting"
  const expired = state === "expired"
  const title = view.title || run?.title || (run ? runTitle(run) : "")
  const commands = view.commands.length ? view.commands : (catalog?.commands ?? [])
  const pending = openRequest(view)
  const agent = agentShortName(view.agent?.name ?? catalog?.agent.name)
  const { layout, set } = useLayout()
  const body = useRef<HTMLDivElement>(null)
  const [live, setLive] = useState<number>()
  const [bodyWidth, setBodyWidth] = useState(1600)
  useEffect(() => {
    const el = body.current
    if (!el) return
    const ro = new ResizeObserver(([e]) => setBodyWidth(e.contentRect.width))
    ro.observe(el)
    return () => ro.disconnect()
  }, [])
  // The workspace takes room when there is something in it: changes, a
  // preview, an open file, a branch. A run that only talks keeps the whole
  // width for the conversation, and the button in the header still opens
  // the workspace. Hiding it by hand hides it for every run until it is
  // shown again.
  const [content, setContent] = useState<{ run: string; has?: boolean }>({ run: id })
  const [asked, setAsked] = useState<string>()
  const has = content.run === id ? content.has : undefined
  const onContent = useCallback((h: boolean | undefined) => setContent({ run: id, has: h }), [id])
  const open = layout.workspaceOpen && (has === true || asked === id)
  const show = () => {
    setAsked(id)
    if (!layout.workspaceOpen) set({ workspaceOpen: true })
  }
  const hide = () => {
    setAsked(undefined)
    if (has) set({ workspaceOpen: false })
  }
  // The conversation keeps its column and the workspace takes the rest, at
  // least 46% and at most what leaves the conversation 400px.
  const wsMax = Math.max(workspaceBounds.min, bodyWidth - 400)
  const wsDefault = Math.max(bodyWidth * 0.46, bodyWidth - conversationPane)
  const wsPx = Math.round(Math.min(wsMax, Math.max(workspaceBounds.min, live ?? layout.workspace ?? wsDefault)))
  // settled once the run's changes are known and drawn
  const known = has !== undefined
  const [settledFor, setSettledFor] = useState<string>()
  useEffect(() => {
    if (!known) return
    const t = setTimeout(() => setSettledFor(id), 50)
    return () => clearTimeout(t)
  }, [known, id])
  const settled = known && settledFor === id
  const tabs = useTabs(id)
  const workspace = { openFile: (path: string) => { tabs.open(path); show() } }

  // ⌘\ or Ctrl+\ shows and hides the workspace.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key === "\\") {
        e.preventDefault()
        if (open) hide()
        else show()
      }
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  })

  return (
    <WorkspaceProvider value={workspace}>
    <div className="flex h-full min-h-0 flex-col">
      {/* Two lines: what the run is, then where it stands and where it
          works. On the right only what is acted on. */}
      <header className="flex min-h-14 shrink-0 items-center gap-1.5 border-b py-2 pr-2 pl-6">
        <div className="flex min-w-0 flex-1 flex-col gap-px">
          <h1 className="truncate font-semibold text-[15px] leading-5">{title}</h1>
          <div className="flex min-w-0 items-center gap-2 overflow-hidden text-muted-foreground text-xs leading-4.5">
            {state && (
              <span className={cn("inline-flex shrink-0 items-center gap-1.5 font-medium", (state === "waiting" || state === "failed") && "text-foreground")}>
                <StateGlyph state={state} size={12} label={false} />
                {statePill[state]}
                {run && <span className="font-normal tnum">· {age(run.updated)}</span>}
              </span>
            )}
            {run?.repo && <><Dot /><RepoLine repo={run.repo} /></>}
            {run?.owner && <><Dot /><span className="truncate">{run.owner}</span></>}
            {run?.source && <><Dot /><Source source={run.source} /></>}
          </div>
        </div>
        {run?.repo?.pullRequest && <PullRequestChip pr={run.repo.pullRequest} className="mr-1" />}
        {run && <SandboxButton run={run} host={host} onChange={refresh} />}
        {!open && (
          <Button
            variant="ghost"
            size="icon"
            aria-label="Show the workspace"
            title="Show the workspace (⌘\)"
            onClick={show}
          >
            <SidebarSimpleIcon weight="bold" className="-scale-x-100" />
          </Button>
        )}
      </header>
      <div ref={body} className="flex min-h-0 flex-1 flex-col overflow-hidden lg:flex-row">
        <section aria-label="Conversation" className="flex min-h-0 min-w-0 flex-1 flex-col">
          <Chat run={id} view={view} openKey={pending?.key} width={columns.conversation} />
          <div className="w-full px-6 pb-4">
            <div className={cn("mx-auto flex w-full flex-col gap-2.5", columns.conversation)}>
              {pending && <RequestDock key={pending.key} run={id} owner={owner} item={pending} />}
              {!pending && run && view.limitHit && view.openTurns.length === 0 && (
                <LimitDock run={run} owner={owner} message={view.limitHit.message} prompt={view.limitHit.prompt} onDone={refresh} />
              )}
              {!pending && run && !view.limitHit && !busy && !expired && (
                <ContextDock key={id} run={id} owner={owner} usage={view.usage} commands={commands} onDone={refresh} />
              )}
              <Composer
                variant="run"
                options={config.options}
                commands={commands}
                busy={busy}
                disabled={expired}
                context={view.usage}
                placeholder={expired ? "This run has expired; its work state is gone." : busy ? `Steer ${agent} while it works` : `Message ${agent}`}
                onSubmit={(text, images) => api.send(id, text, owner, images).then(refresh, (e) => { toast.error(e.message); throw e })}
                onStop={() => api.cancel(id).catch((e) => toast.error(e.message))}
                onConfig={(k, v) => {
                  config.set(k, v)
                  api.setConfig(id, { [k]: v }).then(refresh, (e) => toast.error(e.message))
                }}
              />
            </div>
          </div>
        </section>
        {/* The workspace slides in from the right and takes its width from
            the conversation; closed, it keeps its state but takes no room. */}
        <div
          aria-hidden={!open}
          inert={!open}
          style={{ "--ws-slot": `${open ? wsPx : 0}px` } as CSSProperties}
          className={cn(
            "flex min-h-0 shrink-0 overflow-hidden max-lg:h-1/2 lg:w-(--ws-slot)",
            // No slide while a run opens: the workspace is there or it is not.
            live === undefined && settled && "lg:transition-[width] lg:duration-200 lg:ease-out motion-reduce:transition-none",
            !open && "max-lg:hidden",
          )}
        >
          <ResizeHandle
            className="-mr-2 max-lg:hidden"
            label="Workspace width"
            value={wsPx}
            min={workspaceBounds.min}
            max={wsMax}
            direction={-1}
            onChange={(w, done) => {
              if (done) {
                setLive(undefined)
                set({ workspace: w })
              } else setLive(w)
            }}
            onReset={() => set({ workspace: undefined })}
          />
          <Workspace run={id} record={run} onRunChange={refresh} view={view} tabs={tabs} width={wsPx} onCollapse={hide} onContent={onContent}
            repo={run?.repo} title={title} busy={busy} owner={owner} />
        </div>
      </div>
    </div>
    </WorkspaceProvider>
  )
}
