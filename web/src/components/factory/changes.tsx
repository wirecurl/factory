import { useCallback, useState } from "react"
import { ChevronRightIcon, MessageSquareIcon } from "lucide-react"

import type { FileStat } from "@/lib/api"
import { isGenerated } from "@/lib/generated"
import { statusWord, type PathNode } from "@/lib/patch"
import { cn } from "@/lib/utils"

import { DiffCount } from "./bits"

// What a file's row and head say besides its counts.
function label(f: FileStat): string | undefined {
  if (f.status !== "modified") return statusWord[f.status]
  if (f.binary) return "binary"
  if (isGenerated(f.path)) return "generated"
  return undefined
}

// FileCount is what one file gained and lost. A new file has only gained
// and a deleted one only lost, so each shows its one number.
export function FileCount({ file, className }: { file: FileStat; className?: string }) {
  if (file.binary) return null
  if (file.status === "added") return <span className={cn("whitespace-nowrap text-diff-add tnum", className)}>+{file.additions}</span>
  if (file.status === "deleted") return <span className={cn("whitespace-nowrap text-diff-del tnum", className)}>−{file.deletions}</span>
  return <DiffCount add={file.additions} del={file.deletions} className={className} />
}

// useViewed keeps, per run and in this browser, which diffs were looked at.
// A mark holds only for the diff it was set on.
export function useViewed(run: string) {
  const key = `factory.viewed.${run}`
  const [marks, setMarks] = useState<Set<string>>(() => {
    try {
      return new Set(JSON.parse(localStorage.getItem(key) ?? "[]") as string[])
    } catch {
      return new Set()
    }
  })
  const set = useCallback(
    (mark: string, on: boolean) =>
      setMarks((m) => {
        const next = new Set(m)
        if (on) next.add(mark)
        else next.delete(mark)
        localStorage.setItem(key, JSON.stringify([...next]))
        return next
      }),
    [key],
  )
  return { marks, set }
}
export type Viewed = ReturnType<typeof useViewed>

// TreeRows draws a tree: a folder is a chevron and its name and opens and
// closes; a file is its name, what the run did to it, and its counts. A
// click picks a file, a double-click keeps it open in a tab.
function TreeRows({ nodes, depth, t }: { nodes: PathNode[]; depth: number; t: TreeState }) {
  return nodes.map((n) => {
    const pad = { paddingLeft: `${8 + depth * 12}px` }
    if (n.dir) {
      const open = !n.skipped && (t.folds.get(n.path) ?? t.openAt(n, depth))
      return (
        <div key={n.path} className="contents">
          <button type="button" style={pad} onClick={() => t.onFold(n.path, !open)} aria-expanded={open} disabled={n.skipped}
            className="flex h-7 w-full min-w-0 cursor-pointer items-center gap-1.5 rounded-[10px] pr-2.5 text-left text-muted-foreground text-sm transition-colors duration-(--duration-quick) hover:bg-accent/60 disabled:cursor-default">
            <ChevronRightIcon className={cn("size-3.5 shrink-0 transition-transform duration-(--duration-base)", open && "rotate-90", n.skipped && "opacity-0")} />
            <span className="min-w-0 flex-1 truncate" title={n.path}>{n.name}</span>
            {n.skipped && <span className="shrink-0 text-dim text-xs">not listed</span>}
            {t.markHolds && n.holds && !open && <span aria-label="holds changes" className="size-1.5 shrink-0 rounded-full bg-foreground/60" />}
          </button>
          {open && <TreeRows nodes={n.children} depth={depth + 1} t={t} />}
        </div>
      )
    }
    const f = n.file
    const word = f && label(f)
    return (
      <button key={n.path} type="button" style={{ paddingLeft: `${8 + depth * 12 + 20}px` }}
        onClick={() => t.onPick(n.path)} onDoubleClick={() => f?.status !== "deleted" && t.onKeep(n.path)}
        aria-current={n.path === t.current ? "true" : undefined}
        title={f?.status === "renamed" && f.oldPath ? `Renamed from ${f.oldPath}` : n.path}
        className={cn(
          "flex h-7 w-full min-w-0 cursor-pointer items-center gap-2 rounded-[10px] pr-2.5 text-left text-sm transition-colors duration-(--duration-quick) hover:bg-accent/60",
          n.path === t.current && "bg-accent hover:bg-accent",
          (f?.status === "deleted" || isGenerated(n.path)) && "text-muted-foreground",
        )}>
        <span className={cn("min-w-0 flex-1 truncate", f?.status === "deleted" && "line-through decoration-muted-foreground/60")}>{n.name}</span>
        {!!t.noted.get(n.path) && <span title="Comments on it" className="flex shrink-0 items-center gap-0.5 text-muted-foreground text-xs"><MessageSquareIcon className="size-3" />{t.noted.get(n.path)}</span>}
        {word && word !== "deleted" && <span className="shrink-0 text-dim text-xs">{word}</span>}
        {f && <FileCount file={f} className="shrink-0 text-xs" />}
      </button>
    )
  })
}

interface TreeState {
  current?: string
  folds: Map<string, boolean>
  onFold: (path: string, open: boolean) => void
  openAt: (n: PathNode, depth: number) => boolean
  markHolds: boolean
  noted: Map<string, number>
  onPick: (path: string) => void
  onKeep: (path: string) => void
}

// CodeTree is the one tree of the code tab, of every file or of the
// changed ones. Of the changed files every folder starts open; of every
// file the folders that hold changes do, and a closed one shows a dot.
export function CodeTree({ nodes, changedOnly, current, noted, onPick, onKeep }: {
  nodes: PathNode[]
  changedOnly: boolean
  current?: string
  // how many notes each file has
  noted: Map<string, number>
  onPick: (path: string) => void
  onKeep: (path: string) => void
}) {
  const [folds, setFolds] = useState<Map<string, boolean>>(new Map())
  const t: TreeState = {
    current,
    folds,
    onFold: (p, o) => setFolds((m) => new Map(m).set(p, o)),
    openAt: (n, depth) => changedOnly || n.holds || (depth === 0 && n.children.length < 30),
    markHolds: !changedOnly,
    noted,
    onPick,
    onKeep,
  }
  return (
    <nav aria-label={changedOnly ? "Changed files" : "Files"} className="flex flex-col gap-px">
      <TreeRows nodes={nodes} depth={0} t={t} />
    </nav>
  )
}
