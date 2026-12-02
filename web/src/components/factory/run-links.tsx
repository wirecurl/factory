import { CircleDotIcon, GitPullRequestIcon } from "lucide-react"
import type { ReactNode } from "react"
import { Link } from "wouter"

import { usePolled } from "@/hooks/use-run"
import { api, type RunLink, type RunLinks } from "@/lib/api"
import { groupLinks, howWords } from "@/lib/links"
import { stateWord, viewState } from "@/lib/states"

import { areaIcons } from "./area-icon"

// useRunLinks follows what a run is linked with, as the server finds it in
// the conversations.
export function useRunLinks(run: string): RunLinks | undefined {
  return usePolled(() => api.runLinks(run), 30000, [run]).data
}

function Row({ icon, title, detail, href, internal }: { icon: ReactNode; title: ReactNode; detail: string; href: string; internal?: boolean }) {
  const body = (
    <>
      <span aria-hidden className="mt-0.5 flex shrink-0 text-muted-foreground [&_svg]:size-4">{icon}</span>
      <span className="flex min-w-0 flex-col">
        <span className="truncate">{title}</span>
        <span className="truncate text-muted-foreground text-xs">{detail}</span>
      </span>
    </>
  )
  const cls = "flex min-w-0 items-start gap-2.5 rounded-[10px] px-2.5 py-1.5 hover:bg-accent"
  return internal ? <Link href={href} className={cls}>{body}</Link> : <a href={href} target="_blank" rel="noreferrer" className={cls}>{body}</a>
}

// LinkList shows what a run is linked with: issues and pull requests, then
// runs, each with how it is linked; an issue opens on GitHub, a run here.
export function LinkList({ links, repo }: { links: RunLink[]; repo?: string }) {
  const { issues, runs } = groupLinks(links)
  const RunIcon = areaIcons.runs
  return (
    <div className="flex flex-col gap-3 text-sm">
      {issues.length > 0 && (
        <section className="flex flex-col gap-0.5">
          <h3 className="px-2.5 pb-1 text-dim text-xs">Issues and pull requests</h3>
          {issues.map((g) => {
            const issue = g.hows.find((l) => l.issue)?.issue
            const pull = issue?.pull || g.hows.some((l) => l.how === "pull")
            const name = `${g.ref.repo === repo ? "" : g.ref.repo}#${g.ref.number}`
            return (
              <Row
                key={g.key}
                icon={pull ? <GitPullRequestIcon /> : <CircleDotIcon />}
                title={<><span className="tnum">{name}</span>{issue && <span className="text-muted-foreground"> · {issue.title}</span>}</>}
                detail={[howWords(g, repo), issue?.state].filter(Boolean).join(" · ")}
                href={issue?.url ?? `https://github.com/${g.ref.repo}/issues/${g.ref.number}`}
              />
            )
          })}
        </section>
      )}
      {runs.length > 0 && (
        <section className="flex flex-col gap-0.5">
          <h3 className="px-2.5 pb-1 text-dim text-xs">Runs</h3>
          {runs.map((g) => {
            const r = g.hows.find((l) => l.run)?.run
            return (
              <Row
                key={g.key}
                icon={<RunIcon />}
                title={r?.title || "A run"}
                detail={[howWords(g, repo), r && stateWord[viewState(r)], r?.owner].filter(Boolean).join(" · ")}
                href={`/runs/${g.ref.run}`}
                internal
              />
            )
          })}
        </section>
      )}
    </div>
  )
}
