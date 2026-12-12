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

// ReachRequest asks whether the run's sandbox may reach destinations the
// server's allowlist refused: for this run, always (admins only, as it
// changes the allowlist), or not, each on its own or all at once. Only the
// run's owner and admins decide. Decided destinations are one line each.
export function ReachRequest({ item, run, owner }: { item: ReachItem; run: string; owner?: string }) {
  const { user } = useAuth()
  const [busy, setBusy] = useState(false)
  // Without sign-in there is no one but admins.
  const admin = !user || user.role === "admin"
  const mayDecide = admin || (!!owner && owner.toLowerCase() === user?.name.toLowerCase())
  const open = item.targets.filter((t) => !t.decision)
  const decided = item.targets.filter((t) => t.decision)

  const decide = (targets: string[], d: Decision) => {
    setBusy(true)
    // One after the other: "always" changes the server's allowlist each time.
    targets
      .reduce((p, t) => p.then(() => api.decideReach(run, t, d)).then(() => undefined), Promise.resolve())
      .catch((e: Error) => toast.error(e.message))
      .finally(() => setBusy(false))
  }
  const lines = decided.map((t) => (
    <p key={t.target} className="text-muted-foreground text-xs tnum">
      {outcome[t.decision ?? ""] ?? t.decision}: <span className="mono">{t.target}</span>
      {t.by ? ` · ${t.by}` : ""} · {clock(t.time)}
    </p>
  ))
  if (open.length === 0) return <div className="flex flex-col gap-1">{lines}</div>

  const all = open.map((t) => t.target)
  const many = open.length > 1
  return (
    <div className="flex flex-col gap-2">
      {lines}
      <div className="flex flex-col gap-2 rounded-box bg-card px-3.5 py-2.5 text-sm">
        <span>
          <span className="font-semibold">
            {many ? `The sandbox may not reach ${open.length} destinations` : "The sandbox may not reach "}
          </span>
          {!many && <span className="mono font-semibold">{open[0].target}</span>}
          <span className="text-muted-foreground"> · {clock(open[0].time)}</span>
        </span>
        {many && (
          <ul className="flex flex-col">
            {open.map((t) => (
              <li key={t.target} className="flex min-h-8 items-center gap-1">
                <span className="mono min-w-0 flex-1 truncate">{t.target}</span>
                {mayDecide && (
                  <>
                    <Button size="sm" variant="ghost" disabled={busy} onClick={() => decide([t.target], "run")}>Allow</Button>
                    {admin && <Button size="sm" variant="ghost" disabled={busy} onClick={() => decide([t.target], "always")}>Always</Button>}
                    <Button size="sm" variant="ghost" disabled={busy} onClick={() => decide([t.target], "no")}>Decline</Button>
                  </>
                )}
              </li>
            ))}
          </ul>
        )}
        <span className="text-muted-foreground">
          {many ? "They are" : "It is"} not on the server's allowlist. Allow {many ? "them" : "it"} when the run needs
          {many ? " them" : " it"}, say to download packages or images, and only when you know {many ? "them" : "it"}: a
          run that read something untrusted could try to send data out.
          {!mayDecide && ` Only ${owner ?? "the run's owner"} and admins decide.`}
        </span>
        {mayDecide && <div className="flex flex-wrap gap-2">
          <Button size="sm" disabled={busy} onClick={() => decide(all, "run")}>{many ? "Allow all for this run" : "Allow for this run"}</Button>
          {admin && (
            <Button size="sm" variant="secondary" disabled={busy} onClick={() => decide(all, "always")}>{many ? "Always allow all" : "Always allow"}</Button>
          )}
          <Button size="sm" variant="ghost" disabled={busy} onClick={() => decide(all, "no")}>{many ? "Decline all" : "Decline"}</Button>
        </div>}
      </div>
    </div>
  )
}
