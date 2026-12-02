// What a profile has done: its runs, as a tab of the profile page, and on
// wide screens a column beside the settings with this week's runs, the
// people behind them and when the profile last changed. Everything here is
// read from the runs and the profile itself; what the server does not
// count per profile, such as tokens or cost, is not shown.

import type { ReactNode } from "react"

import type { Profile, Run } from "@/lib/api"
import { ago, ownersOf, plural, startedThisWeek } from "@/lib/profile-view"
import { since } from "@/lib/since"
import { stateWord, viewState } from "@/lib/states"
import { cn } from "@/lib/utils"

import { Avatar, Empty, ListCard, Row } from "./bits"
import { runTitle } from "./format"
import { StateGlyph } from "./glyph"

// ProfileRuns lists the runs of a profile, the latest first: state, title,
// where it works, who started it and when it last moved.
export function ProfileRuns({ runs, role }: { runs: Run[]; role: Profile["role"] }) {
  if (runs.length === 0) {
    return (
      <ListCard>
        <Empty title="No runs yet">
          {role === "advisor" ? "Runs this advisor reads along show up here." : "Runs that start from this profile show up here."}
        </Empty>
      </ListCard>
    )
  }
  return (
    <ListCard className="@container/runs py-1.5">
      {runs.map((r) => {
        const s = viewState(r)
        return (
          <Row key={r.id} href={`/runs/${r.id}`} className="gap-3">
            <StateGlyph state={s} />
            <span className="min-w-0 flex-1 truncate font-medium">{runTitle(r)}</span>
            {r.repo && <span className="hidden max-w-60 truncate text-dim @min-[40rem]/runs:inline">{r.repo.name}</span>}
            <span className="hidden w-24 truncate text-muted-foreground text-sm @min-[32rem]/runs:inline">{r.owner}</span>
            <span className="w-22 shrink-0 text-sm">{stateWord[s]}</span>
            <span className="w-18 shrink-0 text-right text-[12.5px] text-dim tnum">{since(r.updated)}</span>
          </Row>
        )
      })}
    </ListCard>
  )
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex items-baseline justify-between gap-4 py-1.5 text-[13px]">
      <span className="text-dim">{label}</span>
      <span className="truncate tnum">{children}</span>
    </div>
  )
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-1">
      <h2 className="pb-1 font-semibold">{title}</h2>
      {children}
    </section>
  )
}

function created(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ""
  const thisYear = d.getFullYear() === new Date().getFullYear()
  return d.toLocaleDateString("en", { month: "short", day: "numeric", year: thisYear ? undefined : "numeric" })
}

// ProfileAside is the column beside a profile's settings on wide screens.
export function ProfileAside({ profile, runs, className }: { profile: Profile; runs: Run[]; className?: string }) {
  const week = startedThisWeek(runs)
  const people = new Set(week.map((r) => r.owner)).size
  const repos = new Set(week.flatMap((r) => (r.repo ? [r.repo.name] : []))).size
  const failed = week.filter((r) => r.state === "failed").length
  const owners = ownersOf(runs).slice(0, 5)
  const shipped = profile.builtin
    ? profile.changed ? "Shipped with Factory, changed here" : "Shipped with Factory, follows its updates"
    : undefined
  return (
    <aside aria-label="About this profile" className={cn("w-85 shrink-0 flex-col gap-6 self-start rounded-box bg-card p-5", className)}>
      <Section title="This week">
        <Fact label={profile.role === "advisor" ? "Runs read along" : "Runs started"}>{week.length}</Fact>
        <Fact label="People">{people}</Fact>
        {runs.some((r) => r.repo) && <Fact label="Repositories">{repos}</Fact>}
        <Fact label="Failed">{failed}</Fact>
      </Section>
      {owners.length > 0 && (
        <Section title="Used by">
          <div className="flex flex-col gap-2">
            {owners.map((o) => (
              <div key={o.name} className="flex items-center gap-2.5 rounded-[14px] bg-background px-3 py-2.5">
                <Avatar name={o.name} />
                <span className="flex min-w-0 flex-1 flex-col">
                  <span className="truncate font-medium">{o.name}</span>
                  <span className="truncate text-[12.5px] text-dim">{plural(o.runs, "run")} · active {ago(o.last)}</span>
                </span>
              </div>
            ))}
          </div>
        </Section>
      )}
      <Section title="Recent changes">
        <div className="flex flex-col py-1.5 text-[13px]">
          <span>Changed</span>
          <span className="text-[12.5px] text-dim">{ago(profile.updated)}</span>
        </div>
        <div className="flex flex-col py-1.5 text-[13px]">
          <span>{shipped ?? "Created"}</span>
          <span className="text-[12.5px] text-dim">{created(profile.created)}</span>
        </div>
      </Section>
    </aside>
  )
}
