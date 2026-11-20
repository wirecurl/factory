import { Link, useLocation, useRoute } from "wouter"
import { FactoryIcon, LayoutDashboardIcon, PlusIcon, ServerIcon, SettingsIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { useHosts } from "@/hooks/use-hosts"
import { useOwner, useRuns } from "@/hooks/use-run"
import { cn } from "@/lib/utils"

import { StateBadge, ago, runTitle } from "./format"

export function Sidebar() {
  const { data: runs, error } = useRuns()
  const [, params] = useRoute("/runs/:id")
  const [owner, setOwner] = useOwner()
  const sorted = (runs ?? []).slice().sort((a, b) => b.updated.localeCompare(a.updated))
  const waiting = sorted.filter((r) => r.state === "waiting").length
  const { snapshot } = useHosts()
  const offline = (snapshot?.hosts ?? []).filter((h) => !h.removed && !h.connected).length
  const [location] = useLocation()
  const item = (href: string, icon: React.ReactNode, label: string, extra?: React.ReactNode) => (
    <Link href={href} className={cn("flex items-center gap-2 rounded-md px-2 py-1.5 text-sm hover:bg-sidebar-accent",
      (location === href || (href !== "/" && location.startsWith(href))) && "bg-sidebar-accent font-medium")}>
      {icon} {label} {extra}
    </Link>
  )
  return (
    <aside className="flex w-72 shrink-0 flex-col border-r bg-sidebar text-sidebar-foreground">
      <div className="flex items-center gap-2 px-4 py-3">
        <FactoryIcon className="size-5" />
        <span className="font-semibold">Factory</span>
        <Button asChild size="sm" variant="outline" className="ml-auto">
          <Link href="/new">
            <PlusIcon /> New run
          </Link>
        </Button>
      </div>
      <div className="space-y-0.5 px-2 pb-2">
        {item("/", <LayoutDashboardIcon className="size-4" />, "Overview")}
        {item("/hosts", <ServerIcon className="size-4" />, "Hosts",
          offline > 0 && <span className="ml-auto rounded-full bg-red-500 px-1.5 font-medium text-[10px] text-white">{offline} offline</span>)}
        {item("/settings", <SettingsIcon className="size-4" />, "Settings")}
      </div>
      <div className="px-4 pt-2 pb-1 font-medium text-muted-foreground text-xs">Runs</div>
      {waiting > 0 && (
        <div className="mx-3 mb-2 rounded-md bg-amber-100 px-3 py-1.5 text-amber-900 text-xs dark:bg-amber-950 dark:text-amber-200">
          {waiting} {waiting === 1 ? "run needs" : "runs need"} an answer
        </div>
      )}
      <nav className="min-h-0 flex-1 overflow-y-auto px-2 pb-2">
        {error && <div className="p-2 text-destructive text-xs">{error}</div>}
        {runs && runs.length === 0 && <div className="p-2 text-muted-foreground text-sm">No runs yet.</div>}
        {sorted.map((r) => (
          <Link key={r.id} href={`/runs/${r.id}`}
            className={cn("block rounded-md px-2 py-2 hover:bg-sidebar-accent", params?.id === r.id && "bg-sidebar-accent")}>
            <div className="truncate text-sm">{runTitle(r)}</div>
            <div className="mt-1 flex items-center gap-2 text-muted-foreground text-xs">
              <StateBadge state={r.state} className="h-5 px-1.5 text-[11px]" />
              <span className="truncate">{r.owner} · {ago(r.updated)}</span>
            </div>
          </Link>
        ))}
      </nav>
      <div className="space-y-2 border-t p-3">
        <label className="block text-muted-foreground text-xs" htmlFor="owner">You are</label>
        <Input id="owner" value={owner} placeholder="Your name" onChange={(e) => setOwner(e.target.value)} className="h-8" />
      </div>
    </aside>
  )
}
