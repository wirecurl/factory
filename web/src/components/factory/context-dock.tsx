import { useState } from "react"
import { toast } from "sonner"

import { Button } from "@/components/ui/button"
import { api, type AgentCommand } from "@/lib/api"

import { Meter } from "./bits"
import { tokens } from "./format"

// FULL is the share of the context window from which the dock suggests
// compacting. Every request of a turn reads the whole context, so a full
// one makes each step of the agent dearer, also from the cache.
const FULL = 0.6

// ContextDock appears above the composer when the agent's context is well
// filled. It offers to compact it, when the agent can, and to go on in a
// fresh session that starts from a handover, which every agent can.
// Compacting is a message like any other, so the person sees what happens;
// dismissing the dock hides it until the context has grown by another
// tenth of the window.
export function ContextDock({ run, owner, usage, commands, onDone }: {
  run: string
  owner: string
  usage?: { used: number; size: number }
  commands: AgentCommand[]
  onDone: () => void
}) {
  const [dismissed, setDismissed] = useState(0)
  const [busy, setBusy] = useState(false)
  if (!usage || usage.size <= 0) return null
  const share = usage.used / usage.size
  if (share < FULL || usage.used < dismissed + usage.size / 10) return null
  const canCompact = commands.some((c) => c.name === "compact")

  const compact = () => {
    setBusy(true)
    api.send(run, "/compact", owner).then(onDone, (e) => toast.error(e.message)).finally(() => setBusy(false))
  }
  const handOver = () => {
    setBusy(true)
    api.handOver(run).then(onDone, (e) => toast.error(e.message)).finally(() => setBusy(false))
  }
  return (
    <div role="status" className="animate-rise rounded-box bg-card">
      <div className="flex items-center gap-3 px-4 pt-3.5 text-sm">
        <span className="flex-1 font-medium">The agent's context is {Math.round(share * 100)}% full</span>
        <span className="text-muted-foreground tnum">{tokens(usage.used)} of {tokens(usage.size)}</span>
      </div>
      <div className="flex flex-col gap-3 px-4 pt-2 pb-4">
        <Meter value={share * 100} />
        <p className="text-muted-foreground text-sm">
          Each step of the agent reads all of it.{" "}
          {canCompact && "Compacting replaces the conversation so far with a summary: later turns cost less and have room again, but details of earlier work are gone. "}
          A fresh session starts from a handover the agent writes, in a fixed form, and from what Factory knows of the run: the task, the plan, the branch.
        </p>
        <div className="flex flex-wrap gap-1.5">
          {canCompact && <Button onClick={compact} disabled={busy}>Compact now</Button>}
          <Button variant={canCompact ? "outline" : "default"} onClick={handOver} disabled={busy}>Fresh session</Button>
          <Button variant="ghost" onClick={() => setDismissed(usage.used)} disabled={busy}>Not now</Button>
        </div>
      </div>
    </div>
  )
}
