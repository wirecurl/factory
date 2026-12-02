import { useMemo, useState, type ReactNode } from "react"
import { ListTreeIcon } from "lucide-react"

import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { codeTreeBounds, useLayout } from "@/hooks/use-layout"
import type { RunDiff } from "@/lib/api"
import { changeTree, inOrder, patchKey, pathTree, splitPatch, totals, type TreeItem } from "@/lib/patch"

import { DiffCount, Empty, IconButton, Segmented } from "./bits"
import { CodeTree, useViewed } from "./changes"
import { type CodeTarget, useLinks } from "./code-links"
import { FileView, type RunTree } from "./files"
import { ago } from "./format"
import { ResizeHandle } from "./resize-handle"

// Code is the run's work in one setup: a tree, and beside it one file with
// the switch between the file and what the run changed in it. The tree
// holds the changed files or every file, one switch above it; a changed file
// opens on its changes, can be marked as viewed, and leads to the changed
// files before and after it. The tree stands beside the file where the box
// is wide, dragged to any width; narrower, it opens from a button.
export function Code({ run, diff, error, all, target, version, width, onKeep, aside }: {
  run: string
  diff?: RunDiff
  error?: string
  // the work tree, and a place asked for from elsewhere: a link in the
  // conversation, a note
  all: RunTree
  target?: CodeTarget
  version: number
  width: number
  onKeep: (path: string) => void
  aside?: ReactNode
}) {
  const { layout, set } = useLayout()
  const parts = useMemo(() => splitPatch(diff?.patch ?? ""), [diff?.patch])
  const changes = useMemo(() => diff?.files ?? [], [diff?.files])
  const tree = useMemo(() => changeTree(changes), [changes])
  const files = useMemo(() => inOrder(tree), [tree])
  const sum = useMemo(() => totals(files), [files])
  const viewed = useViewed(run)
  const mark = (path: string) => patchKey(path, parts.get(path))
  const seen = files.filter((f) => viewed.marks.has(mark(f.path))).length
  const { notes } = useLinks()
  const noted = useMemo(() => {
    const m = new Map<string, number>()
    for (const n of notes) m.set(n.path, (m.get(n.path) ?? 0) + 1)
    return m
  }, [notes])
  const known = useMemo(() => new Set([...(all.entries ?? []).filter((e) => !e.dir).map((e) => e.path), ...changes.map((f) => f.path)]), [all.entries, changes])

  // The tree holds the changed files while there are any, until the
  // reader says otherwise.
  const [only, setOnly] = useState<boolean>()
  const onlyChanged = only ?? files.length > 0
  // A file picked here, or the place asked for from elsewhere: the later.
  const [picked, setPicked] = useState<{ path: string; at: number }>()
  const asked = target && (!picked || target.at > picked.at) ? target : undefined
  const chosen = asked?.path ?? picked?.path
  const setChosen = (path: string) => setPicked({ path, at: Date.now() })
  const [treeOpen, setTreeOpen] = useState(false)
  const [bar, setBar] = useState<HTMLDivElement | null>(null)
  const [live, setLive] = useState<number>()

  // Until a file is chosen, the first changed one is shown, or the readme.
  const selected = useMemo(() => {
    if (chosen) return chosen
    if (files.length) return files[0].path
    return (all.entries ?? []).find((e) => !e.dir && /^readme(\.|$)/i.test(e.path))?.path
  }, [chosen, files, all.entries])

  const treeBeside = width >= 720
  const maxTree = Math.min(codeTreeBounds.max, Math.round(width * 0.5))
  const treeWidth = Math.min(maxTree, live ?? layout.codeTree ?? codeTreeBounds.initial)
  const pick = (path: string) => {
    setTreeOpen(false)
    setChosen(path)
  }

  // One tree, of every file or of the changed ones; deleted files stand in
  // both, struck through, where they were.
  const stats = useMemo(() => new Map(changes.map((f) => [f.path, f])), [changes])
  const nodes = useMemo(() => {
    if (onlyChanged) return tree
    const items: TreeItem[] = (all.entries ?? []).map((e) => ({ path: e.path, dir: e.dir, link: e.link, skipped: e.skipped, file: stats.get(e.path) }))
    for (const f of changes) if (f.status === "deleted") items.push({ path: f.path, file: f })
    return pathTree(items)
  }, [onlyChanged, tree, all.entries, changes, stats])

  const filter = (
    <div className="flex h-12 shrink-0 items-center px-1.5">
      <Segmented
        label="Files"
        size="sm"
        value={onlyChanged ? "changed" : "all"}
        onChange={(v) => setOnly(v === "changed")}
        options={[
          { value: "changed", label: <>Changed <span className="text-muted-foreground tnum">{sum.files}</span></> },
          { value: "all", label: "All" },
        ]}
      />
    </div>
  )
  const list = (
    <>
      {onlyChanged && files.length === 0 && <p className="px-2.5 py-1 text-muted-foreground text-sm">{diff ? "The run has not changed any file yet." : "Loading"}</p>}
      {!onlyChanged && !all.entries && <p className="px-2.5 py-1 text-muted-foreground text-sm">{all.error ?? "Loading"}</p>}
      <CodeTree key={onlyChanged ? "changed" : "all"} nodes={nodes} changedOnly={onlyChanged} current={selected} noted={noted} onPick={pick} onKeep={onKeep} />
      {!onlyChanged && all.truncated && <p className="px-2.5 py-1 text-dim text-xs">Only the first entries are listed.</p>}
      {/* What the changes add up to, quietly after them. */}
      {sum.files > 0 && (
        <p className="flex flex-wrap items-center gap-x-1.5 px-2.5 pt-3 text-dim text-xs" title={diff && `Since the run started, ${ago(diff.since)}`}>
          <DiffCount add={sum.add} del={sum.del} />
          <span>in {sum.files} {sum.files === 1 ? "file" : "files"}</span>
          {seen > 0 && <span>· {seen} viewed</span>}
        </p>
      )}
      {diff?.truncated && <p className="px-2.5 pt-1 text-dim text-xs">Too large to show completely.</p>}
      {error && <p className="px-2.5 pt-1 text-dim text-xs">Changes are not available: {error}</p>}
    </>
  )

  let main: ReactNode
  const at = files.findIndex((f) => f.path === selected)
  if (selected && (all.entries || files.some((f) => f.path === selected))) {
    const stat = changes.find((f) => f.path === selected)
    main = (
      <FileView key={`${selected}@${asked?.at ?? ""}`} run={run} path={selected} version={version} stat={stat} patch={parts.get(selected)} bar={bar}
        files={known} focus={asked?.from ? { from: asked.from, to: asked.to ?? asked.from } : undefined}
        defaultMode={asked?.mode ?? (asked?.from && !stat ? "file" : undefined)}
        viewed={stat && { on: viewed.marks.has(mark(selected)), set: (on) => viewed.set(mark(selected), on) }}
        steps={files.length > 0 ? {
          at: at + 1,
          count: files.length,
          prev: at > 0 ? () => setChosen(files[at - 1].path) : at < 0 ? () => setChosen(files[files.length - 1].path) : undefined,
          next: at < files.length - 1 ? () => setChosen(files[at + 1].path) : undefined,
        } : undefined}
        onKeep={() => onKeep(selected)} />
    )
  } else if (all.error) {
    main = <Empty title="Files are not available">{all.error}</Empty>
  } else {
    main = all.entries ? <Empty title="Choose a file">Double-click a file to keep it open in a tab.</Empty> : <Empty title="Loading" />
  }

  return (
    <div className="flex min-h-0 flex-1 gap-2">
      {treeBeside && (
        <>
          <div style={{ width: treeWidth }} className="flex shrink-0 flex-col overflow-hidden">
            {filter}
            <div className="min-h-0 flex-1 overflow-y-auto px-1.5 pb-3">{list}</div>
          </div>
          <ResizeHandle
            className="-mx-2"
            label="Width of the tree"
            value={treeWidth}
            min={codeTreeBounds.min}
            max={maxTree}
            direction={1}
            onChange={(w, done) => {
              if (done) {
                setLive(undefined)
                set({ codeTree: w })
              } else setLive(w)
            }}
            onReset={() => set({ codeTree: undefined })}
          />
        </>
      )}
      <div className="flex min-h-0 min-w-0 flex-1 flex-col">
        {/* The file's controls go into this row; on a narrow box the button
            for the tree leads it. */}
        <div ref={setBar} className="flex min-h-12 shrink-0 flex-wrap items-center gap-x-2 gap-y-1 px-2.5 py-1">
          {!treeBeside && (
            <Popover open={treeOpen} onOpenChange={setTreeOpen}>
              <PopoverTrigger asChild>
                <IconButton label="Files" className="size-8 shrink-0 [&_svg]:size-4"><ListTreeIcon /></IconButton>
              </PopoverTrigger>
              <PopoverContent align="start" onOpenAutoFocus={(e) => e.preventDefault()} className="flex max-h-[min(34rem,72vh)] w-80 flex-col p-0 px-1.5">
                {filter}
                <div className="min-h-0 overflow-y-auto pb-1.5">{list}</div>
              </PopoverContent>
            </Popover>
          )}
        </div>
        {main}
      </div>
      {aside && <div className="flex min-h-0 w-[38%] shrink-0 flex-col pr-1.5 pb-1.5">{aside}</div>}
    </div>
  )
}
