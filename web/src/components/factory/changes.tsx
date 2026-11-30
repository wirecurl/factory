import { useMemo, useState } from "react"
import { ArrowSquareOutIcon, CaretRightIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import type { FileStat, RunDiff } from "@/lib/api"
import { isGenerated } from "@/lib/generated"
import { cn } from "@/lib/utils"

import { Chip, DiffCount, Empty } from "./bits"
import { DiffBlock, parsePatch, splitPatch } from "./diff"
import { ago, splitPath } from "./format"

export const statusWord: Record<FileStat["status"], string> = {
  added: "new",
  modified: "changed",
  deleted: "deleted",
  renamed: "renamed",
}

// signature tells one state of a file's changes from the next, so a file
// marked as viewed shows again once the agent changes it further.
function signature(f: FileStat, patch?: string): string {
  return `${f.status}:${f.additions}:${f.deletions}:${patch?.length ?? 0}`
}

// useViewed keeps which files of a run's changes a person has looked at, in
// this browser. The run view is made anew for every run, so reading once is
// enough.
function useViewed(run: string) {
  const key = `factory.viewed.${run}`
  const [viewed, setViewed] = useState((): Record<string, string> => {
    try {
      const v = JSON.parse(localStorage.getItem(key) ?? "{}")
      return v && typeof v === "object" ? v : {}
    } catch {
      return {}
    }
  })
  const mark = (path: string, sig: string | undefined) => {
    const next = { ...viewed }
    if (sig) next[path] = sig
    else delete next[path]
    setViewed(next)
    localStorage.setItem(key, JSON.stringify(next))
  }
  return { viewed, mark }
}

function FileChanges({ file, patch, open, viewed, onToggle, onViewed, onOpen }: {
  file: FileStat
  patch?: string
  open: boolean
  viewed: boolean
  onToggle: () => void
  onViewed: (on: boolean) => void
  onOpen: () => void
}) {
  const { name, dir } = splitPath(file.path)
  const lines = useMemo(() => (open && patch ? parsePatch(patch) : []), [open, patch])
  const generated = isGenerated(file.path)
  return (
    <section className="border-b">
      <header className="sticky top-0 z-1 flex h-8.5 items-center gap-1 bg-card pr-1.5 pl-1 text-sm">
        <button
          type="button"
          onClick={onToggle}
          aria-expanded={open}
          title={file.status === "renamed" && file.oldPath ? `Renamed from ${file.oldPath}` : file.path}
          className="flex h-7 min-w-0 flex-1 cursor-pointer items-center gap-2 rounded-md px-2 text-left transition-colors duration-(--duration-quick) hover:bg-muted"
        >
          <CaretRightIcon weight="bold" className={cn("size-3 shrink-0 text-muted-foreground transition-transform duration-(--duration-base)", open && "rotate-90")} />
          {/* The folder gives way before the name does. */}
          <span className={cn("mono flex min-w-0", (viewed || generated) && "text-muted-foreground")}>
            {dir && <span className="min-w-0 truncate text-muted-foreground">{dir}</span>}
            <span className="shrink-0">{dir && <span className="text-muted-foreground">/</span>}{name}</span>
          </span>
          {file.status !== "modified" && <Chip>{statusWord[file.status]}</Chip>}
          {generated && <span className="shrink-0 text-muted-foreground text-xs">generated</span>}
        </button>
        {file.binary ? <span className="shrink-0 text-muted-foreground text-xs">binary</span> : <DiffCount add={file.additions} del={file.deletions} className="shrink-0" />}
        <label className="flex h-7 shrink-0 cursor-pointer items-center gap-1.5 rounded-md pr-1 pl-2 text-muted-foreground text-xs hover:text-foreground">
          <Checkbox checked={viewed} onCheckedChange={(on) => onViewed(!!on)} className="size-3.5" />
          Viewed
        </label>
        <Button variant="ghost" size="icon-sm" aria-label={`Open ${name} in a tab`} title="Open in a tab" onClick={onOpen}>
          <ArrowSquareOutIcon weight="bold" />
        </Button>
      </header>
      {open && (
        file.binary || !patch ? (
          <p className="px-4 py-3 text-muted-foreground text-sm">{file.binary ? "Binary file, not shown" : "No text changes"}</p>
        ) : (
          // A new file is all additions: tinting every line says nothing.
          <DiffBlock lines={lines} plain={file.status === "added"} className="rounded-none border-t" />
        )
      )}
    </section>
  )
}

// Changes shows everything the run changed since its first sandbox started,
// one section per file. A section folds; lock files and generated code start
// folded, and so does what was marked as viewed.
export function Changes({ run, diff, error, onOpen }: { run: string; diff?: RunDiff; error?: string; onOpen: (path: string) => void }) {
  const parts = useMemo(() => splitPatch(diff?.patch ?? ""), [diff?.patch])
  const { viewed, mark } = useViewed(run)
  // what a person folded or unfolded by hand, which beats the default
  const [chosen, setChosen] = useState<Record<string, boolean>>({})

  if (error) return <Empty title="Changes are not available">{error}</Empty>
  if (!diff) return <Empty title="Loading changes" />
  if (diff.files.length === 0) return <Empty title="No changes yet">Files the agent changes show up here.</Empty>

  const seen = diff.files.filter((f) => viewed[f.path] === signature(f, parts.get(f.path))).length
  return (
    <div className="flex flex-col">
      {diff.truncated && <p className="border-b px-4 py-2 text-muted-foreground text-sm">The diff is too large to show completely.</p>}
      {diff.files.map((f) => {
        const patch = parts.get(f.path)
        const sig = signature(f, patch)
        const isViewed = viewed[f.path] === sig
        const open = chosen[f.path] ?? (!isViewed && !isGenerated(f.path) && !f.binary)
        return (
          <FileChanges
            key={f.path}
            file={f}
            patch={patch}
            open={open}
            viewed={isViewed}
            onToggle={() => setChosen((c) => ({ ...c, [f.path]: !open }))}
            onViewed={(on) => {
              mark(f.path, on ? sig : undefined)
              setChosen((c) => ({ ...c, [f.path]: !on }))
            }}
            onOpen={() => onOpen(f.path)}
          />
        )
      })}
      <p className="px-4 py-3 text-muted-foreground text-xs">
        Since the run started, {ago(diff.since)}
        {seen > 0 && ` · ${seen} of ${diff.files.length} viewed`}
      </p>
    </div>
  )
}
