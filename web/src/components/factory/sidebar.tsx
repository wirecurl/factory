import { Link, useRoute } from "wouter"
import { FactoryIcon, PlusIcon, SettingsIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { useOwner, useRuns } from "@/hooks/use-run"
import { cn } from "@/lib/utils"

import { StateBadge, ago, runTitle } from "./format"

export function Sidebar() {
  const { data: runs, error } = useRuns()
  const [, params] = useRoute("/runs/:id")
  const [owner, setOwner] = useOwner()
  const sorted = (runs ?? []).slice().sort((a, b) => b.updated.localeCompare(a.updated))
  const waiting = sorted.filter((r) => r.state === "waiting").length
  return (
    <aside className="flex w-72 shrink-0 flex-col border-r bg-sidebar text-sidebar-foreground">
      <div className="flex items-center gap-2 px-4 py-3">
        <FactoryIcon className="size-5" />
        <span className="font-semibold">Factory</span>
        <Button asChild size="sm" variant="outline" className="ml-auto">
          <Link href="/">
            <PlusIcon /> New run
          </Link>
        </Button>
      </div>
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
        <Link href="/settings" className="flex items-center gap-2 pt-1 text-muted-foreground text-sm hover:text-foreground">
          <SettingsIcon className="size-4" /> Host settings
        </Link>
      </div>
    </aside>
  )
}
