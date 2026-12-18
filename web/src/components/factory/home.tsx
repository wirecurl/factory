import { Link } from "wouter"

import { useLayout } from "@/hooks/use-layout"
import { usePolled, useProjects, useRuns } from "@/hooks/use-run"
import { api, type Catalog, type Run } from "@/lib/api"
import { statusSentence } from "@/lib/overview"
import { listedIn } from "@/lib/run-groups"
import { bucket } from "@/lib/states"

import { Page, PageHeader } from "./bits"
import { GettingStarted } from "./getting-started"
import { NewRun } from "./new-run"
import { NeedsYou } from "./overview-needs"
import { RunRows } from "./project-page"

// How many of the latest runs Home lists below what needs one.
const recentRuns = 8

// Home is where work starts: a new run in any project, what waits for an
// answer, and the runs touched last. How the server is doing is in
// Settings, under Operation.
export function Home({ catalog }: { catalog?: Catalog }) {
  const { data: runs } = useRuns()
  const { data: projects } = useProjects()
  const { data: profileData } = usePolled(api.profiles, 30000)
  const { layout, set } = useLayout()
  const all = (runs ?? []).slice().sort((a, b) => b.updated.localeCompare(a.updated))
  const waiting = all.filter((r) => bucket(r) === "needs-you")
  const recent = all.filter((r) => bucket(r) !== "needs-you").slice(0, recentRuns)
  // A project deleted or left since starts runs in none.
  const project = projects?.find((p) => p.id === layout.homeProject)
  const names = new Map((projects ?? []).map((p) => [p.id, p.name]))
  const place = (r: Run) => names.get(listedIn(r, (id) => names.has(id))) ?? "No project"
  return (
    <Page className="gap-7">
      <PageHeader title="Home" sub={runs ? statusSentence(all) : undefined} />
      <NewRun catalog={catalog} profileData={profileData} project={project} projects={projects} onProject={(id) => set({ homeProject: id })} />
      {/* Getting started draws its own box with lines between the steps; on
          this page it sits flush like the other boxes. */}
      <div className="empty:hidden [&_li]:border-t-0 [&>section]:mt-0">
        <GettingStarted hasRuns={all.length > 0} />
      </div>
      <NeedsYou runs={waiting} />
      {recent.length > 0 && (
        <section aria-labelledby="recent-runs" className="flex flex-col gap-3">
          <div className="flex min-w-0 items-center gap-2.5">
            <h2 id="recent-runs" className="min-w-0 flex-1 font-semibold text-[15px]">Recent runs</h2>
            <Link href="/runs" className="note shrink-0 hover:text-foreground">All runs</Link>
          </div>
          <RunRows runs={recent} empty="" place={place} />
        </section>
      )}
    </Page>
  )
}
