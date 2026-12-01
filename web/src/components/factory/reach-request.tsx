import { useState } from "react"
import { toast } from "sonner"

import { Button } from "@/components/ui/button"
import { useAuth } from "@/hooks/use-auth"
import { api } from "@/lib/api"
import type { Item } from "@/lib/run-view"

import { clock } from "./format"

export type ReachItem = Extract<Item, { kind: "reach" }>

type Decision = "run" | "always" | "no"

const outcome: Record<string, string> = {
  run: "Allowed for this run",
  always: "Allowed always, on the server's allowlist",
  no: "Declined",
}

// ReachRequest asks whether the run's sandbox may reach a destination the
// server's allowlist refused: for this run, always (admins only, as it
// changes the allowlist), or not. Once decided it is one line.
export function ReachRequest({ item, run }: { item: ReachItem; run: string }) {
  const { user } = useAuth()
  const [busy, setBusy] = useState<Decision | "">("")
  // Without sign-in there is no one but admins.
  const admin = !user || user.role === "admin"

  if (item.decision) {
    return (
      <p className="text-muted-foreground text-xs tnum">
        {outcome[item.decision] ?? item.decision}: <span className="mono">{item.target}</span>
        {item.by ? ` · ${item.by}` : ""} · {clock(item.time)}
      </p>
    )
  }

  const decide = (d: Decision) => {
    setBusy(d)
    api.decideReach(run, item.target, d).then(
      () => setBusy(""),
      (e: Error) => {
        setBusy("")
        toast.error(e.message)
      },
    )
  }
  return (
    <div className="flex flex-col gap-2 rounded-box bg-card px-3.5 py-2.5 text-sm">
      <span>
        <span className="font-semibold">The sandbox may not reach </span>
        <span className="mono font-semibold">{item.target}</span>
        <span className="text-muted-foreground"> · {clock(item.time)}</span>
      </span>
      <span className="text-muted-foreground">
        It is not on the server's allowlist. Allow it when the run needs it, say to download packages or images, and
        only when you know it: a run that read something untrusted could try to send data out.
      </span>
      <div className="flex flex-wrap gap-2">
        <Button size="sm" disabled={!!busy} onClick={() => decide("run")}>Allow for this run</Button>
        {admin && (
          <Button size="sm" variant="secondary" disabled={!!busy} onClick={() => decide("always")}>Always allow</Button>
        )}
        <Button size="sm" variant="ghost" disabled={!!busy} onClick={() => decide("no")}>Decline</Button>
      </div>
    </div>
  )
}
