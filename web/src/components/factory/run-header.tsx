import { useState, type ReactNode } from "react"
import { toast } from "sonner"
import { Link } from "wouter"
import {
  BotIcon, ChartNoAxesColumnIcon, ClockIcon, EllipsisIcon, ExternalLinkIcon, GitBranchIcon, GitCommitHorizontalIcon,
  GitPullRequestIcon, Link2Icon, MoonIcon, PlugIcon, PanelRightCloseIcon, PanelRightOpenIcon, ServerIcon, SquareIcon, TicketIcon,
} from "lucide-react"

import {
  AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription,
  AlertDialogFooter, AlertDialogHeader, AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { useAuth } from "@/hooks/use-auth"
import { useNow, usePolled } from "@/hooks/use-run"
import { api, type ConfigOption, type CredentialKind, type HostView, type Run, type RunUsage } from "@/lib/api"
import { branchSummary, needsPush } from "@/lib/branch"
import { groupLinks } from "@/lib/links"
import { keepWords, statusLine } from "@/lib/run-status"
import type { RunView } from "@/lib/run-view"
import { isolationLabel, stateWord, viewState, type ViewState } from "@/lib/states"
import { cn } from "@/lib/utils"

import { Facts, IconButton } from "./bits"
import { Branch, type BranchState } from "./branch"
import { inMinutes, parseDuration, spendLine, tokens, tokenTotal, usd } from "./format"
import type { RequestItem } from "./requests"
import { LinkList, useRunLinks } from "./run-links"

const idleChoices: [string, string][] = [
  ["default", "As set for all machines"],
  ["0s", "Sleep right away"],
  ["5m", "5 minutes"],
  ["15m", "15 minutes"],
  ["1h", "1 hour"],
  ["never", "Until put to sleep"],
]
const keepChoices: [string, string][] = [
  ["1d", "1 day"],
  ["7d", "7 days"],
  ["14d", "14 days"],
  ["30d", "30 days"],
]

// sleepsAt is when an idle sandbox goes to sleep, if it will.
function sleepsAt(run: Run, defaultIdle?: string): number | undefined {
  if (!run.container || run.state !== "idle") return undefined
  const ms = parseDuration(run.idleTimeout ?? defaultIdle)
  if (ms === undefined || ms === Infinity) return undefined
  return Date.parse(run.updated) + ms
}

// spendLines break a run's use down by model and kind of token.
function spendLines(use: RunUsage, kind?: CredentialKind): string[] {
  const lines = Object.entries(use.models)
    .sort(([, a], [, b]) => b.cost - a.cost)
    .map(([model, u]) => `${model}: ${spendLine(u)}, ${u.requests} requests`)
  const t = use.tokens
  lines.push(`Read ${tokens(t.input)} new, ${tokens(t.cacheRead)} from cache, ${tokens(t.cacheWrite + (t.cacheHour ?? 0))} into cache; wrote ${tokens(t.output)}`)
  lines.push(kind === "claude-subscription"
    ? "Cost is what the tokens would cost with an API key; the subscription is paid flat."
    : "Cost is at the provider's list prices.")
  return lines
}

// StateLabel is the word of a run's state beside its title. What needs the
// user is inverted; every other state is a quiet pill. A detail, the
// sentence of what the run is doing, shows on hover, and on a tap where
// there is no hover.
export function StateLabel({ state, detail, className }: { state: ViewState; detail?: string; className?: string }) {
  const [open, setOpen] = useState(false)
  const pill = cn(
    "inline-flex h-6 shrink-0 items-center rounded-full px-2.5 font-medium text-[12px]",
    state === "waiting" ? "bg-foreground text-background" : "bg-secondary text-muted-foreground",
    className,
  )
  if (!detail) return <span className={pill}>{stateWord[state]}</span>
  return (
    <Tooltip open={open} onOpenChange={setOpen}>
      <TooltipTrigger asChild>
        <button type="button" className={cn(pill, "cursor-default")} aria-label={`${stateWord[state]}: ${detail}`} onClick={() => setOpen(true)}>
          {stateWord[state]}
        </button>
      </TooltipTrigger>
      <TooltipContent side="bottom" sideOffset={6}>{detail}</TooltipContent>
    </Tooltip>
  )
}

// MetaChip is one fact of the run in the line under its title, with its
// icon. It opens a popover with the details.
function MetaChip({ icon, children, label, popover, width = "w-80" }: {
  icon?: ReactNode
  children: ReactNode
  label: string
  popover: ReactNode
  width?: string
}) {
  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          aria-label={label}
          className={cn(
            "inline-flex h-7 max-w-full min-w-0 shrink-0 cursor-pointer items-center gap-1.75 rounded-full bg-secondary pr-3 text-[13px] text-foreground transition-colors duration-(--duration-quick) hover:bg-accent aria-expanded:bg-accent",
            icon ? "pl-2.25" : "pl-3",
          )}
        >
          {icon && <span aria-hidden className="flex shrink-0 text-muted-foreground [&_svg]:size-3.5">{icon}</span>}
          <span className="flex min-w-0 items-center gap-1 truncate">{children}</span>
        </button>
      </PopoverTrigger>
      <PopoverContent align="start" className={width}>{popover}</PopoverContent>
    </Popover>
  )
}

function Dim({ children }: { children: ReactNode }) {
  return <span className="font-sans text-dim">{children}</span>
}

function PopoverHead({ title, sub }: { title: ReactNode; sub?: ReactNode }) {
  return (
    <div className="flex flex-col gap-0.5">
      <span className="font-semibold">{title}</span>
      {sub && <span className="text-muted-foreground text-sm">{sub}</span>}
    </div>
  )
}

// modelOf is the model a run uses: its own choice, or what its sandbox
// reports.
function modelOf(run: Run, options: ConfigOption[]): string | undefined {
  const o = options.find((x) => x.category === "model" || x.id === "model")
  const v = run.config?.[o?.id ?? "model"] ?? o?.currentValue
  if (!v) return undefined
  return o?.options?.find((c) => c.value === v)?.name ?? v
}

// CommitAndPush hands the branch over: commit what is uncommitted with a
// message, and push what GitHub does not have yet.
function CommitAndPush({ run, b, busy, owner }: { run: string; b: BranchState; busy: boolean; owner: string }) {
  const [message, setMessage] = useState("")
  const st = b.git?.status
  if (!st) return null
  const dirty = st.changeCount
  const blocked = busy ? "The agent is working; wait for it, or stop it first." : undefined
  const go = () => {
    if (dirty > 0) {
      b.act("commit", api.gitCommit(run, message).then(() => api.gitPush(run)), () => { setMessage(""); return "Committed and pushed." })
    } else {
      b.push()
    }
  }
  return (
    <div className="flex flex-col gap-3">
      <PopoverHead title={dirty > 0 ? "Commit and push" : "Push"} sub={branchSummary(st)} />
      <form className="flex flex-col gap-2" onSubmit={(e) => { e.preventDefault(); go() }}>
        {dirty > 0 && <Input value={message} onChange={(e) => setMessage(e.target.value)} placeholder="Commit message" aria-label="Commit message" disabled={!!blocked} autoFocus />}
        <div className="flex items-center gap-1.5">
          <Button type="submit" disabled={!!b.working || !!blocked || (dirty > 0 && !message.trim())} title={blocked}>
            {b.working ? "Working…" : dirty > 0 ? "Commit and push" : "Push"}
          </Button>
          {dirty > 0 && (
            <Button type="button" variant="ghost" disabled={busy} title={blocked}
              onClick={() => b.act("ask", api.send(run, "Commit your work with clear commit messages and push the branch.", owner), () => "Asked the agent to commit and push.")}>
              Ask the agent
            </Button>
          )}
        </div>
      </form>
    </div>
  )
}

// RunHeader tops the run page: the title with the state's word, the icon
// actions and the one primary action, and below it one line of chips that
// say where the run stands. There is no column of details beside the
// conversation; each chip opens its own.
export function RunHeader({ run, view, title, host, b, busy, owner, pending, changed, options, resultOpen, onToggleResult, onOpenPull, onChange }: {
  run: Run
  view: RunView
  title: string
  host?: HostView
  b: BranchState
  busy: boolean
  owner: string
  pending?: RequestItem
  // how many files the run changed, once known
  changed?: number
  options: ConfigOption[]
  // whether the result box is shown; its one toggle is at the end of the facts
  resultOpen: boolean
  onToggleResult: () => void
  onOpenPull: () => void
  onChange: () => void
}) {
  const now = useNow(15000)
  const { data: settings } = usePolled(api.settings, 60000)
  const { data: creds } = usePolled(api.credentials, 60000)
  const { data: profiles } = usePolled(api.profiles, 60000)
  const { data: use } = usePolled(() => api.runUsage(run.id), 15000, [run.id])
  const { user } = useAuth()
  const [confirm, setConfirm] = useState(false)
  const state = viewState(run)
  const expired = state === "expired"
  const awake = !!run.container
  const prof = profiles?.profiles.find((p) => p.id === run.profile)
  const cred = creds?.credentials.find((c) => c.id === run.credential) ?? creds?.credentials.find((c) => c.default)
  const advisors = (profiles?.profiles ?? []).filter((p) => p.role === "advisor")
  const model = modelOf(run, options)
  const at = sleepsAt(run, settings?.idleTimeout)
  const iso = isolationLabel(run.runtime)
  const repo = run.repo
  const links = useRunLinks(run.id)
  const grouped = links ? groupLinks(links.links) : undefined
  const linked = grouped ? grouped.issues.length + grouped.runs.length : 0
  const git = b.git
  const st = git?.status
  const pr = git?.repo?.pullRequest ?? repo?.pullRequest
  const stoppable = busy && !expired
  const act = (p: Promise<unknown>, ok?: string) =>
    p.then(() => { if (ok) toast.success(ok); onChange() }, (e) => toast.error(e.message))
  const total = use && use.requests > 0 ? tokenTotal(use.tokens) : 0
  const context = view.usage && view.usage.size > 0 ? Math.round((view.usage.used / view.usage.size) * 100) : undefined
  // Only the run's owner and admins decide whether it stands; without
  // sign-in there is no one but admins.
  const mayStand = !user || user.role === "admin" || run.owner.toLowerCase() === user.name.toLowerCase()
  const kept = expired ? undefined : run.standing ? "standing" : run.expiresAt ? `kept until ${new Date(run.expiresAt).toLocaleDateString([], { month: "short", day: "numeric" })}` : `kept ${keepWords(run.keep)} after sleep`
  const blocked = busy ? "The agent is working; wait for it, or stop it first." : undefined
  const lastTurn = view.items.findLast((i) => i.kind === "turn")
  const facts = {
    turnStarts: Object.values(view.turnStarts).map((t) => t.time),
    lastTurn: lastTurn?.kind === "turn" ? lastTurn : undefined,
    pending: pending && { kind: pending.kind, time: pending.time },
    changed,
  }

  return (
    <header className="@container flex shrink-0 flex-col gap-3 px-8 pt-5 pb-4 max-md:gap-2.5 max-md:px-4 max-md:pt-0.5 max-md:pb-2">
      <div className="flex min-w-0 flex-wrap items-center gap-3 gap-y-2 max-md:gap-2">
        {/* On a phone the bar at the top names the run; in a narrow column
            the title has a line of its own. */}
        <h1 className="min-w-0 truncate font-semibold text-[22px] leading-7 tracking-[-.01em] max-md:hidden @max-2xl:basis-full">{title}</h1>
        <StateLabel state={state} detail={statusLine(run, facts, now)} />
        <span className="flex-1" />
        <div className="flex shrink-0 items-center gap-1.5">
          {stoppable && (
            <IconButton label="Stop the run" className="bg-secondary text-foreground hover:bg-accent" onClick={() => api.cancel(run.id).catch((e) => toast.error(e.message))}>
              <SquareIcon />
            </IconButton>
          )}
          {!repo && awake && !stoppable && (
            <IconButton label="Sleep now" className="bg-secondary text-foreground hover:bg-accent" onClick={() => act(api.sleep(run.id), "The sandbox is asleep")}>
              <MoonIcon />
            </IconButton>
          )}
          {repo && git?.canPush && st && (st.changeCount > 0 || needsPush(st)) && (
            <Popover>
              <Tooltip>
                <TooltipTrigger asChild>
                  <PopoverTrigger asChild>
                    <Button variant="ghost" size="icon" aria-label="Commit and push" className="bg-secondary text-foreground hover:bg-accent">
                      <GitCommitHorizontalIcon />
                    </Button>
                  </PopoverTrigger>
                </TooltipTrigger>
                <TooltipContent sideOffset={6}>Commit and push</TooltipContent>
              </Tooltip>
              <PopoverContent align="end" className="w-80">
                <CommitAndPush run={run.id} b={b} busy={busy} owner={owner} />
              </PopoverContent>
            </Popover>
          )}
          {repo && git?.canPush && (pr?.state === "open" ? (
            <Button asChild variant="secondary">
              <a href={pr.url} target="_blank" rel="noreferrer"><GitPullRequestIcon />#{pr.number} {pr.draft ? "draft" : "open"}</a>
            </Button>
          ) : (
            <Button
              onClick={onOpenPull}
              disabled={!!b.working || !!blocked || !st || st.commits.length === 0}
              title={blocked ?? (st && st.commits.length === 0 ? "Commit something first" : undefined)}
            >
              <GitPullRequestIcon /><span className="max-md:sr-only">Create pull request</span>
            </Button>
          ))}
          <DropdownMenu>
            <Tooltip>
              <TooltipTrigger asChild>
                <DropdownMenuTrigger asChild>
                  <Button variant="ghost" size="icon" aria-label="More actions"><EllipsisIcon /></Button>
                </DropdownMenuTrigger>
              </TooltipTrigger>
              <TooltipContent sideOffset={6}>More actions</TooltipContent>
            </Tooltip>
            <DropdownMenuContent align="end" className="w-60">
              {awake ? (
                <DropdownMenuItem disabled={expired} onSelect={() => act(api.sleep(run.id), "The sandbox is asleep")}>Sleep now</DropdownMenuItem>
              ) : (
                <DropdownMenuItem disabled={expired} onSelect={() => act(api.wake(run.id), "The sandbox is awake")}>Wake the sandbox</DropdownMenuItem>
              )}
              <DropdownMenuItem
                disabled={expired || !mayStand}
                title={mayStand ? undefined : "Only its owner and admins decide"}
                onSelect={() => act(api.update(run.id, { standing: !run.standing }), run.standing ? "The run no longer stands" : "The run stands")}
              >
                {run.standing ? "End standing" : "Make it standing"}
              </DropdownMenuItem>
              {git?.branchUrl && (
                <DropdownMenuItem asChild>
                  <a href={git.branchUrl} target="_blank" rel="noreferrer">The branch on GitHub<ExternalLinkIcon className="ml-auto" /></a>
                </DropdownMenuItem>
              )}
              <DropdownMenuSeparator />
              <DropdownMenuItem disabled={expired} onSelect={() => setConfirm(true)}>Delete the work…</DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      </div>

      {/* The facts wrap on a wide screen; in a narrow column they are one
          row that scrolls sideways from the edge. The toggle of the result
          ends the row, always on the right. */}
      <div className="flex min-w-0 items-start gap-2">
      <div className="flex min-w-0 flex-1 flex-wrap items-center gap-1.5 @max-2xl:-ml-8 @max-2xl:flex-nowrap @max-2xl:overflow-x-auto @max-2xl:overscroll-x-contain @max-2xl:pl-8 @max-2xl:[scrollbar-width:none] max-md:-ml-4 max-md:pl-4">
        {repo && (
          <MetaChip icon={<GitBranchIcon />} label="Repository and branch" width="w-[26rem] max-h-[min(36rem,70vh)] overflow-y-auto p-0"
            popover={<Branch run={run.id} b={b} busy={busy} owner={owner} />}>
            <span className="truncate">{repo.name} · {repo.branch}</span>
          </MetaChip>
        )}
        {run.source && (
          <MetaChip icon={<TicketIcon />} label="Started from"
            popover={
              <PopoverHead
                title={`Started from ${[run.source.name, run.source.ref].filter(Boolean).join(" ")}`}
                sub={run.source.url && <a href={run.source.url} target="_blank" rel="noreferrer" className="underline underline-offset-2">Open it</a>}
              />
            }>
            {[run.source.name, run.source.ref].filter(Boolean).join(" ")}
          </MetaChip>
        )}
        {linked > 0 && (
          <MetaChip icon={<Link2Icon />} label="Linked issues and runs" width="w-96 max-h-[min(32rem,70vh)] overflow-y-auto p-1.5"
            popover={<LinkList links={links!.links} repo={repo?.name} />}>
            {linked} linked
          </MetaChip>
        )}
        {host && (
          <MetaChip icon={<ServerIcon />} label="Machine"
            popover={
              <>
                <PopoverHead
                  title={awake ? `Awake on ${host.name}` : expired ? "The work state is gone" : `Asleep, last on ${host.name}`}
                  sub={awake ? "Each run has its own sandbox on one machine." : "Its work is kept; it wakes up when you reply."}
                />
                <Facts items={[
                  ["Machine", <Link key="machine" href={`/settings/hosts/${host.id}`} className="underline-offset-2 hover:underline">{host.name}{!host.connected && <span className="text-muted-foreground"> · offline</span>}</Link>],
                  ["Isolation", <span key="isolation">{iso.name} <span className="text-muted-foreground">· {iso.detail}</span></span>],
                  ["Started", <span key="started" className="tnum">{new Date(run.created).toLocaleString([], { dateStyle: "medium", timeStyle: "short" })}</span>],
                ]} />
              </>
            }>
            {host.name}{!host.connected && <Dim>· offline</Dim>}
          </MetaChip>
        )}
        {run.mcp && run.mcp.length > 0 && (
          <MetaChip icon={<PlugIcon />} label="MCP servers" width="w-96"
            popover={
              <>
                <PopoverHead title={run.mcp.length === 1 ? "1 MCP server" : `${run.mcp.length} MCP servers`} sub="The agent uses their tools without asking. Their credentials stay on the server." />
                <dl className="grid grid-cols-[96px_minmax(0,1fr)] gap-y-2 text-sm">
                  {run.mcp.map((m) => (
                    <div key={m.name} className="contents">
                      <dt className="truncate text-muted-foreground">{m.name}</dt>
                      <dd className="mono break-all text-xs leading-5">{m.url}</dd>
                    </div>
                  ))}
                </dl>
              </>
            }>
            <span className="truncate">{run.mcp.length === 1 ? run.mcp[0].name : `${run.mcp.length} MCP servers`}</span>
          </MetaChip>
        )}
        {(prof || model) && (
          <MetaChip icon={<BotIcon />} label="Profile and model"
            popover={
              <>
                <PopoverHead title={prof ? prof.name : "No profile"} sub={model ? `Model ${model}` : undefined} />
                <div className="grid grid-cols-[96px_minmax(0,1fr)] items-center gap-y-2 text-sm">
                  <span className="text-muted-foreground">Profile</span>
                  {prof ? <Link href={`/settings/profiles/${prof.id}`} className="truncate underline-offset-2 hover:underline">{prof.name}</Link> : <span>{run.profile ? "a deleted profile" : "–"}</span>}
                  <span className="text-muted-foreground">Credential</span>
                  <span className="truncate">{cred ? cred.name : "none connected"}</span>
                  {advisors.length > 0 && (
                    <>
                      <span className="text-muted-foreground">Reviewer</span>
                      <Select value={run.roles?.advisor || "off"} onValueChange={(v) => act(api.update(run.id, { roles: { advisor: v === "off" ? "" : v } }))}>
                        <SelectTrigger size="sm" className="w-full"><SelectValue /></SelectTrigger>
                        <SelectContent>
                          <SelectItem value="off">None</SelectItem>
                          {advisors.map((p) => <SelectItem key={p.id} value={p.id}>{p.name}</SelectItem>)}
                        </SelectContent>
                      </Select>
                    </>
                  )}
                </div>
              </>
            }>
            <span className="truncate">{prof?.name ?? model}</span>{prof && model && <Dim>· {model}</Dim>}
          </MetaChip>
        )}
        {use && total > 0 && (
          <MetaChip icon={<ChartNoAxesColumnIcon />} label="Tokens and cost"
            popover={
              <>
                <PopoverHead title={`${tokens(total)} tokens · ${usd(use.cost)}`} sub="What the run's agents used, by model." />
                <ul className="flex flex-col gap-1 text-sm">
                  {spendLines(use, cred?.kind).map((l) => <li key={l} className="text-muted-foreground">{l}</li>)}
                </ul>
              </>
            }>
            {tokens(total)} tokens<Dim>· {usd(use.cost)}</Dim>
          </MetaChip>
        )}
        {context !== undefined && view.usage && (
          <MetaChip label="Context"
            popover={
              <PopoverHead
                title={`Context ${context}% full`}
                sub={`${tokens(view.usage.used)} of ${tokens(view.usage.size)} tokens. Once it is full the agent compacts it and loses detail.`}
              />
            }>
            <Dim>Context</Dim>
            <span aria-hidden className="mx-1 block h-1 w-14 overflow-hidden rounded-full bg-track">
              <i className="block h-full rounded-full bg-foreground" style={{ width: `${Math.min(100, context)}%` }} />
            </span>
            <span className="tnum">{context}%</span>
          </MetaChip>
        )}
        {kept && (
          <MetaChip icon={<ClockIcon />} label="Sleep and retention"
            popover={
              <>
                <PopoverHead
                  title={awake ? (at ? `Sleeps in ${inMinutes(at - now)}` : "Awake") : "Asleep"}
                  sub={run.standing ? "The run stands: its work stays until someone deletes it, and the sandbox is only replaced between turns." : `Its work is ${run.expiresAt ? `kept until ${new Date(run.expiresAt).toLocaleDateString([], { dateStyle: "medium" })}` : `kept ${keepWords(run.keep)} after the last turn`}.`}
                />
                <div className="grid grid-cols-[96px_minmax(0,1fr)] items-center gap-y-2 text-sm">
                  <span className="text-muted-foreground">Stay awake</span>
                  <Select value={run.idleTimeout ?? "default"} onValueChange={(v) => act(api.update(run.id, { idleTimeout: v }))}>
                    <SelectTrigger size="sm" className="w-full"><SelectValue /></SelectTrigger>
                    <SelectContent>{idleChoices.map(([v, l]) => <SelectItem key={v} value={v}>{l}</SelectItem>)}</SelectContent>
                  </Select>
                  <span className="text-muted-foreground">Keep work</span>
                  {run.standing ? <span>Until deleted</span> : <Select value={run.keep} onValueChange={(v) => act(api.update(run.id, { keep: v }))}>
                    <SelectTrigger size="sm" className="w-full"><SelectValue /></SelectTrigger>
                    <SelectContent>
                      {keepChoices.map(([v, l]) => <SelectItem key={v} value={v}>{l} after the last turn</SelectItem>)}
                      {!keepChoices.some(([v]) => v === run.keep) && <SelectItem value={run.keep}>{keepWords(run.keep)} after the last turn</SelectItem>}
                    </SelectContent>
                  </Select>}
                </div>
                <div className="flex flex-wrap gap-1.5">
                  {awake
                    ? <Button variant="secondary" onClick={() => act(api.sleep(run.id), "The sandbox is asleep")}>Sleep now</Button>
                    : <Button variant="secondary" onClick={() => act(api.wake(run.id), "The sandbox is awake")}>Wake</Button>}
                  <span className="flex-1" />
                  <Button variant="ghost" onClick={() => setConfirm(true)}>Delete the work</Button>
                </div>
              </>
            }>
            {at ? <>sleeps in {inMinutes(at - now)}<Dim>·</Dim>{kept}</> : kept}
          </MetaChip>
        )}
      </div>
        <IconButton label={resultOpen ? "Hide the result" : "Show the result"} keys="⌘\" aria-pressed={resultOpen}
          className="size-7 shrink-0 [&_svg]:size-4" onClick={onToggleResult}>
          {resultOpen ? <PanelRightCloseIcon /> : <PanelRightOpenIcon />}
        </IconButton>
      </div>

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
    </header>
  )
}
