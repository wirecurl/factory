import { useState } from "react"
import { toast } from "sonner"

import { Button } from "@/components/ui/button"
import { api, type Run } from "@/lib/api"
import { gb } from "@/lib/machines"

import { StateGlyph } from "./glyph"

// QueueDock says that the run's start or message waits for room on a host,
// where it stands and why, or that it could not start once it was its
// turn. Waiting needs nothing from the user; they may take it back.
export function QueueDock({ run, onDone }: { run: Run; onDone: () => void }) {
  const [busy, setBusy] = useState(false)
  const q = run.queue
  if (!q) return null
  const fresh = run.state === "queued"
  if (q.error) {
    return (
      <div role="alert" className="animate-rise rounded-box bg-card">
        <div className="flex items-center gap-2 px-4.5 pt-4 text-sm">
          <StateGlyph state="failed" size={14} label={false} />
          <span className="flex-1 font-medium">{fresh ? "The run could not start" : "Your message could not start"}</span>
        </div>
        <p className="px-4.5 pt-2.5 pb-4.5 text-muted-foreground text-sm">
          It waited for room on a host, and then this went wrong: {q.error}
          {fresh ? "" : " Send it again to try once more."}
        </p>
      </div>
    )
  }
  const cancel = () => {
    setBusy(true)
    api.cancel(run.id).then(onDone, (e) => toast.error(e.message)).finally(() => setBusy(false))
  }
  return (
    <div role="status" className="animate-rise rounded-box bg-card">
      <div className="flex items-center gap-2 px-4.5 pt-4 text-sm">
        <StateGlyph state="queued" size={14} label={false} />
        <span className="flex-1 font-medium">
          Waiting for room{q.of > 1 ? `, ${ordinal(q.position)} of ${q.of} in line` : ""}
        </span>
      </div>
      <div className="flex flex-col gap-3 px-4.5 pt-2.5 pb-4.5">
        <p className="text-muted-foreground text-sm">
          {q.reason ? `${q.reason} ` : ""}
          {fresh ? "The run" : "Your message"} starts by itself as soon as there is room
          {q.need ? `; its sandbox needs about ${gb(q.need)}` : ""}. Sandboxes nobody uses go to sleep to make it.
        </p>
        <div className="flex flex-wrap gap-1.5">
          <Button variant="secondary" size="sm" onClick={cancel} disabled={busy}>
            {fresh ? "Don't start the run" : "Take the message back"}
          </Button>
        </div>
      </div>
    </div>
  )
}

function ordinal(n: number): string {
  if (n % 100 >= 11 && n % 100 <= 13) return `${n}th`
  return `${n}${{ 1: "st", 2: "nd", 3: "rd" }[n % 10] ?? "th"}`
}
