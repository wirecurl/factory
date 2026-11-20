import { useEffect, useMemo, useState } from "react"
import { ChevronRightIcon, FileDiffIcon, RefreshCwIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible"
import { api, type RunDiff } from "@/lib/api"
import { cn } from "@/lib/utils"

import { PatchDiff, splitPatch } from "./diff"
import { ago } from "./format"

const statusStyle: Record<string, string> = {
  added: "text-green-700 dark:text-green-400",
  deleted: "text-red-700 dark:text-red-400",
  renamed: "text-blue-700 dark:text-blue-400",
  modified: "text-amber-700 dark:text-amber-400",
}

// Changes shows everything the run changed since its first sandbox started.
// It reloads when a turn ends.
export function Changes({ run, version }: { run: string; version: number }) {
  const [diff, setDiff] = useState<RunDiff>()
  const [error, setError] = useState<string>()
  const [loading, setLoading] = useState(false)
  const [tick, setTick] = useState(0)
  useEffect(() => {
    let alive = true
    setLoading(true)
    api.diff(run).then(
      (d) => alive && (setDiff(d), setError(undefined)),
      (e) => alive && setError(e.message),
    ).finally(() => alive && setLoading(false))
    return () => {
      alive = false
    }
  }, [run, version, tick])
  const parts = useMemo(() => splitPatch(diff?.patch ?? ""), [diff?.patch])
  const added = diff?.files.reduce((n, f) => n + f.additions, 0) ?? 0
  const removed = diff?.files.reduce((n, f) => n + f.deletions, 0) ?? 0

  return (
    <div className="mx-auto w-full max-w-5xl space-y-3 p-4">
      <div className="flex items-center gap-3">
        <div className="text-sm">
          {diff ? (
            <>
              <span className="font-medium">{diff.files.length} {diff.files.length === 1 ? "file" : "files"} changed</span>
              <span className="ml-2 text-green-700 dark:text-green-400">+{added}</span>
              <span className="ml-1 text-red-700 dark:text-red-400">−{removed}</span>
              <span className="ml-2 text-muted-foreground">since the run started, {ago(diff.since)}</span>
            </>
          ) : (
            !error && <span className="text-muted-foreground">Loading…</span>
          )}
        </div>
        <Button variant="ghost" size="icon-sm" className="ml-auto" onClick={() => setTick((n) => n + 1)} disabled={loading} title="Reload">
          <RefreshCwIcon className={cn(loading && "animate-spin")} />
        </Button>
      </div>
      {error && <div className="rounded-md border border-destructive/40 p-3 text-destructive text-sm">{error}</div>}
      {diff?.truncated && <div className="text-amber-700 text-sm">The diff is too large to show completely.</div>}
      {diff && diff.files.length === 0 && (
        <div className="flex flex-col items-center gap-2 py-16 text-muted-foreground text-sm">
          <FileDiffIcon className="size-6" />
          No changes yet.
        </div>
      )}
      {diff?.files.map((f) => (
        <Collapsible key={f.path} defaultOpen={diff.files.length <= 12} className="group overflow-hidden rounded-lg border">
          <CollapsibleTrigger className="flex w-full items-center gap-2 bg-muted/40 px-3 py-2 text-left text-sm">
            <ChevronRightIcon className="size-4 shrink-0 transition-transform group-data-[state=open]:rotate-90" />
            <span className="truncate font-mono">
              {f.oldPath ? `${f.oldPath} → ${f.path}` : f.path}
            </span>
            <span className={cn("text-xs", statusStyle[f.status])}>{f.status}</span>
            <span className="ml-auto shrink-0 font-mono text-xs">
              {f.binary ? "binary" : (
                <>
                  <span className="text-green-700 dark:text-green-400">+{f.additions}</span>{" "}
                  <span className="text-red-700 dark:text-red-400">−{f.deletions}</span>
                </>
              )}
            </span>
          </CollapsibleTrigger>
          <CollapsibleContent>
            {f.binary || !parts.get(f.path) ? (
              <div className="p-3 text-muted-foreground text-sm">{f.binary ? "Binary file" : "No text changes"}</div>
            ) : (
              <PatchDiff path={f.path} oldPath={f.oldPath} patch={parts.get(f.path)!} />
            )}
          </CollapsibleContent>
        </Collapsible>
      ))}
    </div>
  )
}
