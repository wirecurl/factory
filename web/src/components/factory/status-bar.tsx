import { Link } from "wouter"

import { useHosts } from "@/hooks/use-hosts"
import type { Catalog } from "@/lib/api"
import { plural } from "@/lib/hosts"
import { cn } from "@/lib/utils"

import { useUsage } from "./credentials-page"
import { VersionButton } from "./version"

// StatusBar is the foot of the content: whether this page hears from the
// server, the machines and the sandboxes awake on them, how much of the
// subscription is used, and which Factory this is.
export function StatusBar({ catalog }: { catalog?: Catalog }) {
  const { snapshot, connected } = useHosts()
  const { five, week } = useUsage(catalog)
  const hosts = (snapshot?.hosts ?? []).filter((h) => !h.removed)
  const awake = hosts.reduce((n, h) => n + (h.info?.sandboxes ?? 0), 0)
  const window = (label: string, w?: { utilization?: number; full?: boolean }) =>
    w && `${label} ${Math.round((w.utilization ?? 0) * 100)}%${w.full ? " used up" : ""}`
  const use = [window("5 h", five), window("week", week)].filter(Boolean).join(" · ")
  const item = "truncate transition-colors duration-(--duration-quick) hover:text-foreground"
  return (
    <footer className="flex h-7 shrink-0 items-center gap-5 bg-nav2 px-4 font-mono text-[11.5px] text-dim">
      <span className={cn("flex min-w-0 items-center gap-2", !connected && "font-semibold text-foreground")}>
        <span aria-hidden className={cn("size-1.5 shrink-0 rounded-full", connected ? "bg-dim" : "shadow-[inset_0_0_0_1px_currentColor]")} />
        <span className="truncate">{connected ? `Connected to ${location.host}` : `Not connected to ${location.host}`}</span>
      </span>
      {snapshot && <Link href="/settings/hosts" className={item}>{plural(hosts.length, "machine")} · {plural(awake, "sandbox", "sandboxes")} awake</Link>}
      {use && <Link href="/settings/credentials" className={item} title="Use of the subscription">{use}</Link>}
      <span className="flex-1" />
      <VersionButton />
    </footer>
  )
}
