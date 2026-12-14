import { useMemo, useState } from "react"
import { toast } from "sonner"
import { Link } from "wouter"
import { MagnifyingGlassIcon } from "@phosphor-icons/react"

import {
  AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription,
  AlertDialogFooter, AlertDialogHeader, AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { useHosts } from "@/hooks/use-hosts"
import { columns } from "@/hooks/use-layout"
import { useRuns } from "@/hooks/use-run"
import { api, type Run } from "@/lib/api"
import { repoShort } from "@/lib/run-groups"
import { activity, bucket, buckets, stateLabel, viewState, type Bucket } from "@/lib/states"
import { cn } from "@/lib/utils"

import { Avatar, Chip, Empty, ListCard, Page, Segmented } from "./bits"
import { age, runTitle, until } from "./format"
import { StateGlyph } from "./glyph"

type Filter = "all" | Bucket

const everyone = "*"
const noRepo = "-"
type Standing = typeof everyone | "standing" | "passing"
const rank: Record<Bucket, number> = { "needs-you": 0, working: 1, resting: 2, ended: 3 }

// One grid for the head and every row, so the columns line up. Narrow
// screens keep the state, the run and when it last moved. A column that
// would be empty in every row is left out: a server without repositories
// or with one machine shows no column of blanks.
const grid = "grid items-center gap-x-3 px-3 grid-cols-[1.25rem_6.5rem_minmax(0,1fr)_3.5rem] lg:grid-cols-(--cols)"

type Columns = { repo: boolean; pr: boolean; machine: boolean }

function template(c: Columns): string {
  return ["1.25rem", "6.5rem", "minmax(0,1fr)", c.repo && "minmax(0,8rem)", c.pr && "3.25rem", "1.75rem", c.machine && "minmax(0,7rem)", "3.5rem"].filter(Boolean).join(" ")
}

// kept says what happens to a run's work, for the row's tooltip.
function kept(r: Run): string {
  if (r.state === "expired") return "work state removed"
  if (r.standing) return "standing: work kept until deleted"
  if (r.expiresAt) return `work removed ${until(r.expiresAt)}`
  return "work kept while active"
}

// RunsPage is every run as a table: its state, where it works, who owns it
// and when it last moved. Runs are filtered by state, owner, repository and
// whether they stand, and several can be put to sleep or have their work
// deleted at once.
export function RunsPage() {
  const { data: runs, refresh } = useRuns()
  const { snapshot } = useHosts()
  const names = useMemo(() => new Map((snapshot?.hosts ?? []).map((h) => [h.id, h.name])), [snapshot])
  const [filter, setFilter] = useState<Filter>("all")
  const [query, setQuery] = useState("")
  const [owner, setOwner] = useState(everyone)
  const [repo, setRepo] = useState(everyone)
  const [standing, setStanding] = useState<Standing>(everyone)
  const [picked, setPicked] = useState<Set<string>>(new Set())
  const [confirm, setConfirm] = useState(false)
  const [busy, setBusy] = useState(false)

  // Of all runs, not of the shown ones: a filter must not move the columns.
  const cols = useMemo<Columns>(() => ({
    repo: (runs ?? []).some((r) => r.repo),
    pr: (runs ?? []).some((r) => r.repo?.pullRequest),
    machine: new Set((runs ?? []).flatMap((r) => (r.host ? [r.host] : []))).size > 1,
  }), [runs])
  const owners = useMemo(() => [...new Set((runs ?? []).map((r) => r.owner).filter(Boolean))].sort((a, b) => a.localeCompare(b)), [runs])
  const anyStanding = (runs ?? []).some((r) => r.standing)
  const repos = useMemo(() => [...new Set((runs ?? []).flatMap((r) => (r.repo ? [r.repo.name] : [])))].sort((a, b) => a.localeCompare(b)), [runs])

  const q = query.trim().toLowerCase()
  const matching = (runs ?? [])
    .filter((r) => owner === everyone || r.owner === owner)
    .filter((r) => repo === everyone || (repo === noRepo ? !r.repo : r.repo?.name === repo))
    .filter((r) => standing === everyone || !!r.standing === (standing === "standing"))
    .filter((r) => !q || `${runTitle(r)} ${r.owner} ${r.id} ${names.get(r.host ?? "") ?? ""} ${r.repo?.name ?? ""} ${r.repo?.branch ?? ""} ${r.source?.ref ?? ""}`.toLowerCase().includes(q))
  const counts = Object.fromEntries(buckets.map((b) => [b.id, matching.filter((r) => bucket(r) === b.id).length])) as Record<Bucket, number>
  const shown = matching
    .filter((r) => filter === "all" || bucket(r) === filter)
    .sort((a, b) => rank[bucket(a)] - rank[bucket(b)] || b.updated.localeCompare(a.updated))

  // Only what is shown can be chosen: a filter never hides a chosen run.
  const chosen = shown.filter((r) => picked.has(r.id))
  const choosable = shown.filter((r) => r.state !== "expired")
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

  return (
    // Few columns need no wide table: the title and when it moved stay close.
    <Page width={cols.repo || cols.machine ? columns.table : columns.list} className="gap-4">
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="min-w-50 flex-1 font-semibold text-xl tracking-[-.01em]">Runs</h1>
        <label htmlFor="run-search" className="sr-only">Search runs</label>
        <div className="relative w-65 max-w-full">
          <MagnifyingGlassIcon weight="bold" className="pointer-events-none absolute top-1/2 left-3.5 size-4 -translate-y-1/2 text-muted-foreground" />
          <input
            id="run-search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search"
            className="h-10 w-full rounded-full bg-muted pr-4 pl-9.5 outline-none placeholder:text-muted-foreground"
          />
        </div>
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <Segmented<Filter>
          label="Filter runs by state"
          value={filter}
          onChange={setFilter}
          options={[{ value: "all", label: "All", count: matching.length }, ...buckets.map((b) => ({ value: b.id, label: b.label, count: counts[b.id] }))]}
        />
        {owners.length > 1 && (
          <Select value={owner} onValueChange={setOwner}>
            <SelectTrigger size="sm" aria-label="Owner"><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value={everyone}>Everyone</SelectItem>
              {owners.map((o) => <SelectItem key={o} value={o}>{o}</SelectItem>)}
            </SelectContent>
          </Select>
        )}
        {repos.length > 0 && (
          <Select value={repo} onValueChange={setRepo}>
            <SelectTrigger size="sm" aria-label="Repository"><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value={everyone}>All repositories</SelectItem>
              {repos.map((r) => <SelectItem key={r} value={r}>{r}</SelectItem>)}
              <SelectItem value={noRepo}>No repository</SelectItem>
            </SelectContent>
          </Select>
        )}
        {anyStanding && (
          <Select value={standing} onValueChange={(v) => setStanding(v as Standing)}>
            <SelectTrigger size="sm" aria-label="Standing"><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value={everyone}>Standing or not</SelectItem>
              <SelectItem value="standing">Standing</SelectItem>
              <SelectItem value="passing">Not standing</SelectItem>
            </SelectContent>
          </Select>
        )}
      </div>

      {runs && shown.length === 0 ? (
        <Empty title={q || owner !== everyone || repo !== everyone || standing !== everyone ? "No run matches" : runs.length === 0 ? "No runs yet" : "Nothing here"}>
          {runs.length === 0 ? "Start one from Home." : undefined}
        </Empty>
      ) : (
        <ListCard role="table" aria-label="Runs" className="[&>*+*]:border-t" style={{ "--cols": template(cols) } as React.CSSProperties}>
          <div role="row" className={cn(grid, "h-9 font-medium text-muted-foreground text-xs")}>
            <span role="columnheader" className="flex">
              <Checkbox
                checked={choosable.length > 0 && choosable.every((r) => picked.has(r.id)) ? true : chosen.length > 0 ? "indeterminate" : false}
                onCheckedChange={(on) => setPicked(on ? new Set(choosable.map((r) => r.id)) : new Set())}
                aria-label="Choose all"
              />
            </span>
            {chosen.length > 0 ? (
              // What is done with the chosen runs takes the place of the
              // column names, so nothing moves when a run is chosen.
              <span role="columnheader" className="col-[2/-1] flex animate-fade items-center gap-2">
                <span className="mr-1 text-foreground tnum">{chosen.length} chosen</span>
                <Button variant="secondary" size="xs" disabled={busy || !chosen.some((r) => r.container)} onClick={() => bulk("sleep")}>Put to sleep</Button>
                <Button variant="outline" size="xs" disabled={busy || !chosen.some((r) => r.state !== "expired")} onClick={() => setConfirm(true)}>Delete work</Button>
              </span>
            ) : (
              <>
                <span role="columnheader">State</span>
                <span role="columnheader">Run</span>
                {cols.repo && <span role="columnheader" className="max-lg:hidden">Repository</span>}
                {cols.pr && <span role="columnheader" className="max-lg:hidden">PR</span>}
                <span role="columnheader" className="max-lg:hidden"><span className="sr-only">Owner</span></span>
                {cols.machine && <span role="columnheader" className="max-lg:hidden">Machine</span>}
                <span role="columnheader" className="text-right">Updated</span>
              </>
            )}
          </div>
          {shown.map((r) => {
            const s = viewState(r)
            const b = bucket(r)
            const pr = r.repo?.pullRequest
            return (
              <div key={r.id} role="row" title={`${runTitle(r)} · ${kept(r)}`} className={cn(grid, "relative min-h-(--row-h-table) py-1.5 transition-colors duration-(--duration-quick) hover:bg-muted", picked.has(r.id) && "bg-muted")}>
                <span role="cell" className="relative z-1 flex">
                  <Checkbox checked={picked.has(r.id)} disabled={r.state === "expired"} onCheckedChange={(on) => toggle(r.id, !!on)} aria-label={`Choose ${runTitle(r)}`} />
                </span>
                <span role="cell" className={cn("flex items-center gap-2 text-sm", b === "needs-you" ? "font-medium text-signal-text" : s === "running" || s === "starting" || s === "failed" ? "" : "text-muted-foreground")}>
                  <StateGlyph state={s} size={14} label={false} />
                  {stateLabel[s]}
                </span>
                <span role="cell" className="flex min-w-0 items-baseline gap-2.5">
                  {/* The link covers the row; the checkbox sits above it. */}
                  <Link href={`/runs/${r.id}`} className={cn("min-w-0 shrink truncate after:absolute after:inset-0", b === "needs-you" && "font-medium")}>{runTitle(r)}</Link>
                  {r.standing && <Chip>standing</Chip>}
                  {/* A resting run does nothing; its state already says so. */}
                  {b !== "resting" && <span className="min-w-0 flex-1 truncate text-muted-foreground text-sm max-xl:hidden">{activity(r)}</span>}
                </span>
                {cols.repo && (
                  <span role="cell" className="truncate text-muted-foreground text-sm max-lg:hidden" title={r.repo ? `${r.repo.name} · ${r.repo.branch}` : undefined}>
                    {r.repo ? repoShort(r.repo.name) : ""}
                  </span>
                )}
                {cols.pr && <span role="cell" className="flex max-lg:hidden">{pr && <Chip className={cn(pr.state === "open" && "text-foreground")}>#{pr.number}</Chip>}</span>}
                <span role="cell" className="flex max-lg:hidden"><Avatar name={r.owner} className="size-5 text-[9px]" /></span>
                {cols.machine && <span role="cell" className="truncate text-muted-foreground text-sm max-lg:hidden">{r.host ? (names.get(r.host) ?? r.host) : ""}</span>}
                <span role="cell" className="text-right text-muted-foreground text-sm tnum">{age(r.updated)}</span>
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
