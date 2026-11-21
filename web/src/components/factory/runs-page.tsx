import { useState } from "react"
import { GitBranchIcon, MagnifyingGlassIcon } from "@phosphor-icons/react"

import { useHosts } from "@/hooks/use-hosts"
import { useRuns } from "@/hooks/use-run"
import { activity, bucket, buckets, stateLabel, viewState, type Bucket } from "@/lib/states"
import { cn } from "@/lib/utils"

import { Avatar, Empty, ListCard, Page, Row, RowText, Segmented } from "./bits"
import { age, runTitle } from "./format"
import { StateGlyph } from "./glyph"

type Filter = "all" | Bucket

export function RunsPage() {
  const { data: runs } = useRuns()
  const { snapshot } = useHosts()
  const names = new Map((snapshot?.hosts ?? []).map((h) => [h.id, h.name]))
  const [filter, setFilter] = useState<Filter>("all")
  const [query, setQuery] = useState("")
  const q = query.trim().toLowerCase()
  const all = (runs ?? [])
    .slice()
    .sort((a, b) => b.updated.localeCompare(a.updated))
    .filter((r) => !q || `${runTitle(r)} ${r.owner} ${r.id} ${names.get(r.host ?? "") ?? ""} ${r.repo?.name ?? ""} ${r.source?.ref ?? ""}`.toLowerCase().includes(q))
  const groups = buckets.map((b) => ({ ...b, runs: all.filter((r) => bucket(r) === b.id) }))
  const shown = groups.filter((g) => (filter === "all" || g.id === filter) && g.runs.length > 0)

  return (
    <Page>
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="min-w-50 flex-1 font-semibold text-xl tracking-[-.01em]">Runs</h1>
        <label htmlFor="run-search" className="sr-only">Search runs</label>
        <div className="relative w-65 max-w-full">
          <MagnifyingGlassIcon weight="bold" className="absolute top-2.5 left-3 size-4 text-muted-foreground" />
          <input
            id="run-search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search"
            className="h-9 w-full rounded-full bg-muted pr-3.5 pl-9 outline-none placeholder:text-muted-foreground"
          />
        </div>
      </div>

      <Segmented<Filter>
        className="self-start"
        label="Filter runs"
        value={filter}
        onChange={setFilter}
        options={[{ value: "all", label: "All", count: all.length }, ...groups.map((g) => ({ value: g.id, label: g.label, count: g.runs.length }))]}
      />

      {runs && shown.length === 0 && (
        <Empty title={q ? "No run matches" : runs.length === 0 ? "No runs yet" : "Nothing here"}>
          {runs.length === 0 ? "Start one from Home." : undefined}
        </Empty>
      )}

      {shown.map((g) => (
        <section key={g.id} className="flex animate-enter flex-col gap-2.5">
          <div className="flex items-baseline gap-2 px-1">
            <h2 className="font-medium text-sm">{g.label}</h2>
            {g.note && <span className="text-muted-foreground text-sm">{g.note}</span>}
          </div>
          <ListCard>
            {g.runs.map((r) => {
              const s = viewState(r)
              return (
                <Row key={r.id} href={`/runs/${r.id}`}>
                  <StateGlyph state={s} size={18} />
                  <RowText title={runTitle(r)} sub={activity(r)} />
                  {r.repo && (
                    <span className="hidden max-w-45 shrink items-center gap-1 truncate text-muted-foreground text-sm lg:inline-flex" title={`${r.repo.name} · ${r.repo.branch}`}>
                      <GitBranchIcon weight="bold" className="size-3.5 shrink-0" />
                      <span className="truncate">{r.repo.name.split("/")[1]}</span>
                      {r.repo.pullRequest && <span className="shrink-0">· #{r.repo.pullRequest.number}</span>}
                    </span>
                  )}
                  <span className="hidden max-w-37.5 shrink truncate text-right text-muted-foreground text-sm md:block">
                    {r.host ? (names.get(r.host) ?? r.host) : ""}
                  </span>
                  <span
                    className={cn(
                      "w-21 text-right font-medium text-sm",
                      s === "waiting" ? "text-signal-text" : s === "running" || s === "starting" || s === "failed" ? "" : "text-muted-foreground",
                    )}
                  >
                    {stateLabel[s]}
                  </span>
                  <span className="w-14 text-right text-muted-foreground text-sm tnum">{age(r.updated)}</span>
                  <Avatar name={r.owner} />
                </Row>
              )
            })}
          </ListCard>
        </section>
      ))}
    </Page>
  )
}
