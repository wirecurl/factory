import { useEffect, useMemo, useState, type ReactNode } from "react"
import { CaretRightIcon, FileIcon, FolderIcon, LinkIcon } from "@phosphor-icons/react"

import { CodeBlock } from "@/components/ai-elements/code-block"
import { api, type FileContent, type FileStat, type TreeEntry } from "@/lib/api"
import { cn } from "@/lib/utils"

import { Button } from "@/components/ui/button"

import { DiffCount, Empty, Segmented } from "./bits"
import { DiffBlock, parsePatch } from "./diff"
import { statusWord } from "./changes"
import { bytes, languageOf, splitPath } from "./format"

interface Node {
  name: string
  entry: TreeEntry
  children: Node[]
}

function buildTree(entries: TreeEntry[]): Node[] {
  const root: Node = { name: "", entry: { path: "", dir: true }, children: [] }
  const dirs = new Map<string, Node>([["", root]])
  for (const e of entries) {
    const slash = e.path.lastIndexOf("/")
    const parent = dirs.get(slash < 0 ? "" : e.path.slice(0, slash)) ?? root
    const node: Node = { name: e.path.slice(slash + 1), entry: e, children: [] }
    parent.children.push(node)
    if (e.dir) dirs.set(e.path, node)
  }
  const sort = (ns: Node[]) => {
    ns.sort((a, b) => Number(!!b.entry.dir) - Number(!!a.entry.dir) || a.name.localeCompare(b.name))
    ns.forEach((n) => sort(n.children))
  }
  sort(root.children)
  return root.children
}

const row = "flex h-(--row-h-compact) w-full cursor-pointer items-center gap-2 rounded-full pr-3 text-left transition-colors duration-(--duration-quick) hover:bg-sidebar-accent disabled:cursor-default disabled:opacity-60"

function TreeNode({ node, depth, selected, changed, onSelect, onOpen }: {
  node: Node
  depth: number
  selected?: string
  changed: Map<string, FileStat>
  onSelect: (p: string) => void
  onOpen: (p: string) => void
}) {
  const [open, setOpen] = useState(depth === 0 && node.children.length < 30)
  const pad = { paddingLeft: `${10 + depth * 14}px` }
  if (node.entry.dir) {
    return (
      <>
        <button type="button" style={pad} onClick={() => setOpen(!open)} disabled={node.entry.skipped} className={row} aria-expanded={open}>
          <FolderIcon weight="fill" className="size-4 shrink-0 text-muted-foreground" />
          <span className="flex-1 truncate">{node.name}</span>
          {node.entry.skipped ? (
            <span className="text-muted-foreground text-xs">not listed</span>
          ) : (
            <CaretRightIcon weight="bold" className={cn("size-3 shrink-0 text-muted-foreground transition-transform duration-(--duration-base)", open && "rotate-90")} />
          )}
        </button>
        {open && node.children.map((c) => (
          <TreeNode key={c.entry.path} node={c} depth={depth + 1} selected={selected} changed={changed} onSelect={onSelect} onOpen={onOpen} />
        ))}
      </>
    )
  }
  const stat = changed.get(node.entry.path)
  return (
    <button type="button" style={pad} onClick={() => onSelect(node.entry.path)} onDoubleClick={() => onOpen(node.entry.path)} className={cn(row, selected === node.entry.path && "bg-sidebar-accent")}>
      {node.entry.link ? <LinkIcon weight="bold" className="size-4 shrink-0 text-muted-foreground" /> : <FileIcon weight="bold" className="size-4 shrink-0 text-muted-foreground" />}
      <span className="flex-1 truncate">{node.name}</span>
      {stat && <span className="text-muted-foreground text-xs">{statusWord[stat.status]}</span>}
    </button>
  )
}

// FileView shows one file of the work tree, read-only, or its changes when
// the run changed it.
export function FileView({ run, path, version, stat, patch, actions, defaultMode = "file" }: {
  run: string
  path: string
  version: number
  stat?: FileStat
  patch?: string
  actions?: ReactNode
  defaultMode?: "file" | "changes"
}) {
  const [file, setFile] = useState<FileContent>()
  const [error, setError] = useState<string>()
  const [mode, setMode] = useState<"file" | "changes">(defaultMode)
  const showDiff = mode === "changes" && !!patch

  useEffect(() => {
    if (stat?.status === "deleted") return
    let alive = true
    setFile(undefined)
    api.file(run, path).then(
      (f) => alive && (setFile(f), setError(undefined)),
      (e) => alive && setError(e.message),
    )
    return () => {
      alive = false
    }
  }, [run, path, version, stat?.status])

  const lines = useMemo(() => (patch ? parsePatch(patch) : []), [patch])
  const { name, dir } = splitPath(path)

  return (
    <div className="flex min-w-0 flex-1 flex-col gap-2">
      <div className="flex min-h-8 flex-wrap items-center gap-2 px-1">
        <span className="font-medium">{name}</span>
        <span className="min-w-0 flex-1 truncate text-muted-foreground text-sm">{dir}</span>
        {patch && (
          <Segmented
            label="Show"
            value={mode}
            onChange={setMode}
            options={[
              { value: "file", label: "File" },
              { value: "changes", label: stat ? <DiffCount add={stat.additions} del={stat.deletions} /> : "Changes" },
            ]}
          />
        )}
        {file && !showDiff && <span className="shrink-0 text-muted-foreground text-xs">{bytes(file.size)}</span>}
        {actions}
      </div>
      {showDiff ? (
        <DiffBlock lines={lines} />
      ) : stat?.status === "deleted" ? (
        <Empty title="The run deleted this file" />
      ) : error ? (
        <Empty title="This file cannot be shown">{error}</Empty>
      ) : !file ? (
        <Empty title="Loading" />
      ) : file.binary ? (
        <p className="px-1 text-muted-foreground text-sm">Binary file, not shown.</p>
      ) : (
        <>
          <CodeBlock code={file.text} language={languageOf(file.path) as any} showLineNumbers />
          {file.truncated && <p className="px-1 text-muted-foreground text-xs">Only the beginning of the file is shown.</p>}
        </>
      )}
    </div>
  )
}

// Files shows the run's work tree and one file. It works while the run's
// sandbox sleeps. A file can be kept open in a tab of its own.
export function Files({ run, version, changes, patches, onOpen }: {
  run: string
  version: number
  changes?: FileStat[]
  patches: Map<string, string>
  onOpen: (path: string) => void
}) {
  const [entries, setEntries] = useState<TreeEntry[]>()
  const [truncated, setTruncated] = useState(false)
  const [error, setError] = useState<string>()
  const [selected, setSelected] = useState<string>()

  useEffect(() => {
    let alive = true
    api.files(run).then(
      (t) => alive && (setEntries(t.entries), setTruncated(!!t.truncated), setError(undefined)),
      (e) => alive && setError(e.message),
    )
    return () => {
      alive = false
    }
  }, [run, version])

  const tree = useMemo(() => buildTree(entries ?? []), [entries])
  const changed = useMemo(() => new Map((changes ?? []).map((f) => [f.path, f])), [changes])

  if (error) return <Empty title="Files are not available">{error}</Empty>

  return (
    <div className="flex min-h-0 flex-1 flex-wrap items-stretch border-t">
      <div className="flex w-52 shrink-0 grow-0 flex-col gap-0.5 overflow-y-auto p-2">
        {entries && entries.length === 0 && <p className="p-2 text-muted-foreground text-sm">The work directory is empty.</p>}
        {tree.map((n) => (
          <TreeNode key={n.entry.path} node={n} depth={0} selected={selected} changed={changed} onSelect={setSelected} onOpen={onOpen} />
        ))}
        {truncated && <p className="p-2 text-muted-foreground text-xs">Only the first entries are shown.</p>}
      </div>
      <div className="flex min-w-0 flex-[999_1_260px] overflow-auto py-2 pr-3 pb-3">
        {selected ? (
          <FileView
            run={run}
            path={selected}
            version={version}
            stat={changed.get(selected)}
            patch={patches.get(selected)}
            actions={<Button variant="ghost" size="sm" onClick={() => onOpen(selected)}>Open in tab</Button>}
          />
        ) : (
          <Empty title="Choose a file" className="flex-1">Double-click a file to keep it open in a tab.</Empty>
        )}
      </div>
    </div>
  )
}
