import { useEffect, useState } from "react"
import { toast } from "sonner"
import { useLocation } from "wouter"
import { EllipsisVerticalIcon, MoonIcon, PowerIcon, Trash2Icon } from "lucide-react"

import {
  AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription,
  AlertDialogFooter, AlertDialogHeader, AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuRadioGroup,
  DropdownMenuRadioItem, DropdownMenuSeparator, DropdownMenuSub, DropdownMenuSubContent, DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { api, type Catalog, type ConfigOption, type Run } from "@/lib/api"
import type { RunView } from "@/lib/run-view"
import { useHosts } from "@/hooks/use-hosts"
import { useOwner, useRun, useRunView } from "@/hooks/use-run"

import { Changes } from "./changes"
import { Chat } from "./chat"
import { Composer } from "./composer"
import { Files } from "./files"
import { Preview } from "./preview"
import { StateBadge, ago, runTitle, until } from "./format"

const idleChoices = [
  ["default", "Host setting"],
  ["0s", "Sleep right away"],
  ["5m", "5 minutes"],
  ["15m", "15 minutes"],
  ["1h", "1 hour"],
  ["never", "Until put to sleep"],
]
const keepChoices = ["1d", "7d", "30d"]

function pct(n?: number) {
  return n === undefined ? "–" : `${Math.round(n * 100)}%`
}

function Meters({ view }: { view: RunView }) {
  const u = view.usage
  const w = view.limits?.unifiedWindows
  return (
    <div className="hidden items-center gap-3 text-muted-foreground text-xs md:flex">
      {u && u.size > 0 && <span title={`${u.used.toLocaleString()} of ${u.size.toLocaleString()} tokens`}>Context {pct(u.used / u.size)}</span>}
      {w?.five_hour && <span title="Subscription limit, 5-hour window">5h {pct(w.five_hour.utilization)}</span>}
      {w?.seven_day && <span title="Subscription limit, 7-day window">7d {pct(w.seven_day.utilization)}</span>}
    </div>
  )
}

function RunMenu({ run, onChange }: { run: Run; onChange: () => void }) {
  const [, navigate] = useLocation()
  const [confirm, setConfirm] = useState(false)
  const act = (p: Promise<unknown>, ok?: string) =>
    p.then(() => { if (ok) toast.success(ok); onChange() }, (e) => toast.error(e.message))
  const expired = run.state === "expired"
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="icon-sm" aria-label="Run actions">
            <EllipsisVerticalIcon />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-60">
          {run.container ? (
            <DropdownMenuItem onSelect={() => act(api.sleep(run.id), "The sandbox is asleep")}>
              <MoonIcon /> Put the sandbox to sleep
            </DropdownMenuItem>
          ) : (
            <DropdownMenuItem disabled={expired} onSelect={() => act(api.wake(run.id), "The sandbox is awake")}>
              <PowerIcon /> Wake the sandbox
            </DropdownMenuItem>
          )}
          <DropdownMenuSub>
            <DropdownMenuSubTrigger disabled={expired}>Stay awake after a turn</DropdownMenuSubTrigger>
            <DropdownMenuSubContent>
              <DropdownMenuRadioGroup value={run.idleTimeout ?? "default"} onValueChange={(v) => act(api.update(run.id, { idleTimeout: v }))}>
                {idleChoices.map(([v, label]) => <DropdownMenuRadioItem key={v} value={v}>{label}</DropdownMenuRadioItem>)}
              </DropdownMenuRadioGroup>
            </DropdownMenuSubContent>
          </DropdownMenuSub>
          <DropdownMenuSub>
            <DropdownMenuSubTrigger disabled={expired}>Keep the work state</DropdownMenuSubTrigger>
            <DropdownMenuSubContent>
              <DropdownMenuRadioGroup value={run.keep} onValueChange={(v) => act(api.update(run.id, { keep: v }))}>
                {keepChoices.map((v) => <DropdownMenuRadioItem key={v} value={v}>{v} after the last turn</DropdownMenuRadioItem>)}
              </DropdownMenuRadioGroup>
            </DropdownMenuSubContent>
          </DropdownMenuSub>
          <DropdownMenuSeparator />
          <DropdownMenuLabel className="font-normal text-muted-foreground text-xs">
            {expired ? `Expired: ${run.expiredWhy ?? ""}` : run.expiresAt ? `Work state is removed ${until(run.expiresAt)}` : "Work state is kept while the run is active"}
          </DropdownMenuLabel>
          <DropdownMenuItem disabled={expired} variant="destructive" onSelect={() => setConfirm(true)}>
            <Trash2Icon /> Delete the work state
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <AlertDialog open={confirm} onOpenChange={setConfirm}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete the work state of this run?</AlertDialogTitle>
            <AlertDialogDescription>
              The sandbox stops and its volumes are removed. The conversation stays readable, but the run cannot continue.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Keep it</AlertDialogCancel>
            <AlertDialogAction variant="destructive" onClick={() => act(api.remove(run.id), "Work state deleted").then(() => navigate(`/runs/${run.id}`))}>
              Delete
            </AlertDialogAction>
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
  return { options, set: (id: string, value: string) => setLocal((l) => ({ ...l, [id]: value })) }
}

export function RunPage({ id, catalog }: { id: string; catalog?: Catalog }) {
  const { data: run, refresh } = useRun(id)
  const { view } = useRunView(id)
  const [owner] = useOwner()
  const [tab, setTab] = useState("chat")
  const { snapshot } = useHosts()
  const runHost = snapshot?.hosts.find((h) => h.id === run?.host)
  // A sleeping run shows the options its last sandbox reported, or the
  // host's, with the run's own choices on top.
  const config = useConfigChoices(view.options.length ? view.options : (catalog?.options ?? []), run?.config)

  const busy = view.openTurns.length > 0 || run?.state === "running" || run?.state === "waiting"
  const expired = run?.state === "expired"
  const title = view.title || run?.title || (run ? runTitle(run) : "")
  const commands = view.commands.length ? view.commands : (catalog?.commands ?? [])

  return (
    <Tabs value={tab} onValueChange={setTab} className="flex h-full min-h-0 flex-col gap-0">
      <header className="flex items-center gap-3 border-b px-4 py-2">
        <div className="min-w-0">
          <h1 className="truncate font-medium text-sm">{title}</h1>
          {run && (
            <div className="truncate text-muted-foreground text-xs">
              {run.owner} · started {ago(run.created)} · {run.container ? "sandbox awake" : "sandbox asleep"}
              {runHost && <> · on {runHost.name}{!runHost.connected && <span className="text-red-600"> (host offline)</span>}</>}
            </div>
          )}
        </div>
        {run && <StateBadge state={run.state} />}
        <TabsList className="ml-auto">
          <TabsTrigger value="chat">Chat</TabsTrigger>
          <TabsTrigger value="changes">Changes</TabsTrigger>
          <TabsTrigger value="files">Files</TabsTrigger>
          <TabsTrigger value="preview">
            Preview
            {view.ports.length > 0 && (
              <span className="rounded-full bg-primary px-1.5 font-medium text-[10px] text-primary-foreground">{view.ports.length}</span>
            )}
          </TabsTrigger>
        </TabsList>
        <Meters view={view} />
        {run && <RunMenu run={run} onChange={refresh} />}
      </header>
      <TabsContent value="chat" className="flex min-h-0 flex-1 flex-col">
        <Chat run={id} owner={owner} view={view} />
        <div className="mx-auto w-full max-w-3xl px-4 pb-4">
          <Composer
            options={config.options}
            commands={commands}
            busy={busy}
            disabled={expired}
            placeholder={expired ? "This run has expired; its work state is gone." : undefined}
            onSubmit={(text, images) => api.send(id, text, owner, images).then(refresh, (e) => { toast.error(e.message); throw e })}
            onStop={() => api.cancel(id).catch((e) => toast.error(e.message))}
            onConfig={(k, v) => {
              config.set(k, v)
              api.setConfig(id, { [k]: v }).then(refresh, (e) => toast.error(e.message))
            }}
          />
        </div>
      </TabsContent>
      <TabsContent value="changes" className="min-h-0 flex-1 overflow-auto">
        {tab === "changes" && <Changes run={id} version={view.completedTurns} />}
      </TabsContent>
      <TabsContent value="files" className="min-h-0 flex-1">
        {tab === "files" && <Files run={id} version={view.completedTurns} />}
      </TabsContent>
      <TabsContent value="preview" className="min-h-0 flex-1">
        {tab === "preview" && <Preview ports={view.ports} awake={view.awake} />}
      </TabsContent>
    </Tabs>
  )
}
