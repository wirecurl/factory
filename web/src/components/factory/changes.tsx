import { useMemo, useRef, useState } from "react"

import { Button } from "@/components/ui/button"
import type { FileStat, RunDiff } from "@/lib/api"
import { cn } from "@/lib/utils"

import { DiffCount, Empty } from "./bits"
import { DiffBlock, parsePatch, splitPatch } from "./diff"
import { ago, splitPath } from "./format"

export const statusWord: Record<FileStat["status"], string> = {
  added: "new",
  modified: "changed",
  deleted: "deleted",
  renamed: "renamed",
}

// summary is the one line above a file's diff. The agent does not describe
// its changes per file yet, so it says what happened to the file.
function summary(f: FileStat): string {
  switch (f.status) {
    case "added":
      return "New file"
    case "deleted":
      return "Deleted"
    case "renamed":
      return `Renamed from ${f.oldPath}`
    default:
      return "Changed"
  }
}

// Changes shows everything the run changed since its first sandbox started:
// the files as pill rows, then one diff per file.
export function Changes({ diff, error, onOpen }: { diff?: RunDiff; error?: string; onOpen: (path: string) => void }) {
  const parts = useMemo(() => splitPatch(diff?.patch ?? ""), [diff?.patch])
  const [selected, setSelected] = useState<string>()
  const refs = useRef(new Map<string, HTMLDivElement>())

  if (error) return <Empty title="Changes are not available">{error}</Empty>
  if (!diff) return <Empty title="Loading changes" />
  if (diff.files.length === 0) return <Empty title="No changes yet">Files the agent changes show up here.</Empty>

  return (
    <div className="flex flex-col">
      <div className="flex flex-col gap-0.5 px-2 pb-2">
        {diff.files.map((f) => {
          const { name, dir } = splitPath(f.path)
          return (
            <button
              key={f.path}
              type="button"
              onDoubleClick={() => onOpen(f.path)}
              onClick={() => {
                setSelected(f.path)
                refs.current.get(f.path)?.scrollIntoView({ behavior: "smooth", block: "start" })
              }}
              className={cn(
                "flex h-(--row-h-compact) w-full cursor-pointer items-center gap-2.5 rounded-full px-3 text-left transition-colors duration-(--duration-quick) hover:bg-sidebar-accent",
                selected === f.path && "bg-sidebar-accent",
              )}
            >
              <span className="font-medium">{name}</span>
              <span className="min-w-0 flex-1 truncate text-muted-foreground text-sm">{dir}</span>
              <span className="text-muted-foreground text-xs">{statusWord[f.status]}</span>
              <span className="w-16 text-right">
                {f.binary ? <span className="text-muted-foreground text-xs">binary</span> : <DiffCount add={f.additions} del={f.deletions} />}
              </span>
            </button>
          )
        })}
      </div>
      {diff.truncated && <p className="px-4 pb-2 text-muted-foreground text-sm">The diff is too large to show completely.</p>}
      {diff.files.map((f) => {
        const patch = parts.get(f.path)
        return (
          <div
            key={f.path}
            ref={(el) => {
              if (el) refs.current.set(f.path, el)
              else refs.current.delete(f.path)
            }}
            className="scroll-mt-2 border-t"
          >
            <div className="flex items-center gap-2 pt-1.5 pr-2 pb-1 pl-4">
              <span className="font-medium">{splitPath(f.path).name}</span>
              <span className="min-w-0 flex-1 truncate text-muted-foreground text-sm">{summary(f)}</span>
              <Button variant="ghost" size="sm" onClick={() => onOpen(f.path)}>Open in tab</Button>
            </div>
            {f.binary || !patch ? (
              <p className="px-4 pb-3 text-muted-foreground text-sm">{f.binary ? "Binary file, not shown" : "No text changes"}</p>
            ) : (
              <DiffBlock lines={parsePatch(patch)} className="mx-3 mb-3" />
            )}
          </div>
        )
      })}
      <p className="border-t px-4 py-3 text-center text-muted-foreground text-xs">Since the run started, {ago(diff.since)}</p>
    </div>
  )
}
