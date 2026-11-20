import { Link } from "wouter"
import { ArrowRightIcon, PlusIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import { useHosts } from "@/hooks/use-hosts"
import { useRuns } from "@/hooks/use-run"
import type { HostView, Run } from "@/lib/api"
import { cn } from "@/lib/utils"

import { StateBadge, ago, runTitle } from "./format"
import { HealthDot } from "./hosts-page"

function Card({ title, value, tone, children, href }: {
  title: string; value: React.ReactNode; tone?: "warn" | "bad"; children?: React.ReactNode; href?: string
}) {
  const body = (
    <div className={cn("h-full rounded-xl border bg-card p-4 shadow-xs transition-colors", href && "hover:bg-accent/40",
      tone === "warn" && "border-amber-500/50", tone === "bad" && "border-red-500/50")}>
      <div className="text-muted-foreground text-xs">{title}</div>
      <div className="mt-1 font-semibold text-2xl tabular-nums">{value}</div>
      {children && <div className="mt-2 space-y-1 text-sm">{children}</div>}
    </div>
  )
  return href ? <Link href={href} className="block">{body}</Link> : body
}

function RunLine({ run, hosts }: { run: Run; hosts: Map<string, string> }) {
  return (
    <Link href={`/runs/${run.id}`} className="flex items-center gap-2 truncate hover:underline">
      <StateBadge state={run.state} className="h-5 px-1.5 text-[11px]" />
      <span className="truncate">{runTitle(run)}</span>
      {run.host && <span className="shrink-0 text-muted-foreground text-xs">{hosts.get(run.host) ?? run.host}</span>}
    </Link>
  )
}

function hostState(h: HostView) {
  if (h.removed) return "removed" as const
  if (!h.connected) return "offline" as const
  return h.conns.length < 2 || h.sync.state !== "live" ? ("partial" as const) : ("connected" as const)
}

export function Overview() {
  const { data: runs } = useRuns()
  const { snapshot } = useHosts()
  const hosts = (snapshot?.hosts ?? []).filter((h) => !h.removed)
  const names = new Map(hosts.map((h) => [h.id, h.name]))
  const all = (runs ?? []).slice().sort((a, b) => b.updated.localeCompare(a.updated))
  const waiting = all.filter((r) => r.state === "waiting")
  const working = all.filter((r) => r.state === "running")
  const offline = hosts.filter((h) => !h.connected)
  const awake = hosts.reduce((n, h) => n + (h.info?.sandboxes ?? 0), 0)
  const missingImage = hosts.filter((h) => h.connected && h.info && !h.info.imageReady)

  return (
    <div className="h-full overflow-y-auto">
      <div className="mx-auto max-w-6xl space-y-6 p-6">
        <header className="flex items-center gap-3">
          <h1 className="font-semibold text-lg">Overview</h1>
          <Button asChild className="ml-auto">
            <Link href="/new"><PlusIcon /> New run</Link>
          </Button>
        </header>

        <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
          <Card title="Needs an answer" value={waiting.length} tone={waiting.length ? "warn" : undefined}>
            {waiting.slice(0, 4).map((r) => <RunLine key={r.id} run={r} hosts={names} />)}
            {waiting.length === 0 && <span className="text-muted-foreground">Nobody is waited on.</span>}
          </Card>
          <Card title="Working" value={working.length}>
            {working.slice(0, 4).map((r) => <RunLine key={r.id} run={r} hosts={names} />)}
            {working.length === 0 && <span className="text-muted-foreground">No agent is working right now.</span>}
          </Card>
          <Card title="Hosts connected" value={`${hosts.length - offline.length} / ${hosts.length}`} tone={offline.length ? "bad" : undefined} href="/hosts">
            {hosts.map((h) => (
              <div key={h.id} className="flex items-center gap-2">
                <HealthDot h={hostState(h)} />
                <span className="truncate">{h.name}</span>
                <span className="ml-auto text-muted-foreground text-xs tabular-nums">
                  {h.connected ? `${(h.conns.find((c) => c.kind === "control")?.rttMillis ?? 0).toFixed(1)} ms` : "offline"}
                </span>
              </div>
            ))}
          </Card>
          <Card title="Sandboxes awake" value={awake} tone={missingImage.length ? "warn" : undefined}>
            <span className="text-muted-foreground">{all.length} runs in total</span>
            {missingImage.map((h) => <div key={h.id} className="text-amber-600 text-xs">{h.name}: sandbox image missing</div>)}
          </Card>
        </div>

        <section className="rounded-xl border bg-card shadow-xs">
          <div className="flex items-center border-b px-4 py-2">
            <h2 className="font-medium text-sm">Recent runs</h2>
          </div>
          {all.length === 0 ? (
            <p className="p-4 text-muted-foreground text-sm">No runs yet. Start one with “New run”.</p>
          ) : (
            <table className="w-full text-sm">
              <tbody>
                {all.slice(0, 12).map((r) => (
                  <tr key={r.id} className="border-t first:border-t-0 hover:bg-accent/40">
                    <td className="w-full max-w-0 py-2 pl-4"><Link href={`/runs/${r.id}`} className="block truncate">{runTitle(r)}</Link></td>
                    <td className="px-3"><StateBadge state={r.state} className="h-5 px-1.5 text-[11px]" /></td>
                    <td className="px-3 text-muted-foreground text-xs">{r.host ? (names.get(r.host) ?? r.host) : "–"}</td>
                    <td className="px-3 text-muted-foreground text-xs">{r.owner}</td>
                    <td className="whitespace-nowrap px-3 text-muted-foreground text-xs">{ago(r.updated)}</td>
                    <td className="pr-4"><Link href={`/runs/${r.id}`}><ArrowRightIcon className="size-4 text-muted-foreground" /></Link></td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </section>
      </div>
    </div>
  )
}
