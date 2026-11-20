import { useEffect, useMemo, useState } from "react"
import { ChevronRightIcon, FileIcon, FolderIcon, LinkIcon, RefreshCwIcon } from "lucide-react"

import { CodeBlock } from "@/components/ai-elements/code-block"
import { Button } from "@/components/ui/button"
import { api, type FileContent, type TreeEntry } from "@/lib/api"
import { cn } from "@/lib/utils"

import { bytes, languageOf } from "./format"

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

function TreeNode({ node, depth, selected, onSelect }: { node: Node; depth: number; selected?: string; onSelect: (p: string) => void }) {
  const [open, setOpen] = useState(depth === 0 && node.children.length < 30)
  const pad = { paddingLeft: `${depth * 14 + 8}px` }
  if (node.entry.dir) {
    return (
      <div>
        <button type="button" style={pad} onClick={() => setOpen(!open)} disabled={node.entry.skipped}
          className="flex w-full items-center gap-1.5 py-1 pr-2 text-left text-sm hover:bg-accent disabled:opacity-60">
          <ChevronRightIcon className={cn("size-3.5 shrink-0 transition-transform", open && "rotate-90", node.entry.skipped && "invisible")} />
          <FolderIcon className="size-4 shrink-0 text-muted-foreground" />
          <span className="truncate">{node.name}</span>
          {node.entry.skipped && <span className="text-muted-foreground text-xs">not listed</span>}
        </button>
        {open && node.children.map((c) => <TreeNode key={c.entry.path} node={c} depth={depth + 1} selected={selected} onSelect={onSelect} />)}
      </div>
    )
  }
  return (
    <button type="button" style={pad} onClick={() => onSelect(node.entry.path)}
      className={cn("flex w-full items-center gap-1.5 py-1 pr-2 text-left text-sm hover:bg-accent", selected === node.entry.path && "bg-accent")}>
      <span className="size-3.5 shrink-0" />
      {node.entry.link ? <LinkIcon className="size-4 shrink-0 text-muted-foreground" /> : <FileIcon className="size-4 shrink-0 text-muted-foreground" />}
      <span className="truncate">{node.name}</span>
      <span className="ml-auto shrink-0 text-muted-foreground text-xs">{bytes(node.entry.size)}</span>
    </button>
  )
}

// Files shows the run's work tree and one file. It works while the run's
// sandbox sleeps.
export function Files({ run, version }: { run: string; version: number }) {
  const [entries, setEntries] = useState<TreeEntry[]>()
  const [truncated, setTruncated] = useState(false)
  const [error, setError] = useState<string>()
  const [selected, setSelected] = useState<string>()
  const [file, setFile] = useState<FileContent>()
  const [fileError, setFileError] = useState<string>()
  const [tick, setTick] = useState(0)

  useEffect(() => {
    let alive = true
    api.files(run).then(
      (t) => alive && (setEntries(t.entries), setTruncated(!!t.truncated), setError(undefined)),
      (e) => alive && setError(e.message),
    )
    return () => {
      alive = false
    }
  }, [run, version, tick])

  useEffect(() => {
    if (!selected) return
    let alive = true
    setFile(undefined)
    api.file(run, selected).then(
      (f) => alive && (setFile(f), setFileError(undefined)),
      (e) => alive && setFileError(e.message),
    )
    return () => {
      alive = false
    }
  }, [run, selected, version, tick])

  const tree = useMemo(() => buildTree(entries ?? []), [entries])

  return (
    <div className="flex h-full min-h-0">
      <div className="flex w-72 shrink-0 flex-col border-r">
        <div className="flex items-center border-b px-3 py-2 text-muted-foreground text-xs">
          /work
          <Button variant="ghost" size="icon-xs" className="ml-auto" onClick={() => setTick((n) => n + 1)} title="Reload">
            <RefreshCwIcon />
          </Button>
        </div>
        <div className="min-h-0 flex-1 overflow-auto py-1">
          {error && <div className="p-3 text-destructive text-sm">{error}</div>}
          {entries && entries.length === 0 && <div className="p-3 text-muted-foreground text-sm">The work directory is empty.</div>}
          {tree.map((n) => <TreeNode key={n.entry.path} node={n} depth={0} selected={selected} onSelect={setSelected} />)}
          {truncated && <div className="p-3 text-muted-foreground text-xs">Only the first entries are shown.</div>}
        </div>
      </div>
      <div className="min-w-0 flex-1 overflow-auto">
        {!selected ? (
          <div className="p-6 text-muted-foreground text-sm">Choose a file.</div>
        ) : fileError ? (
          <div className="p-6 text-destructive text-sm">{fileError}</div>
        ) : !file ? (
          <div className="p-6 text-muted-foreground text-sm">Loading…</div>
        ) : (
          <div className="space-y-2 p-4">
            <div className="flex items-baseline gap-2 font-mono text-sm">
              {file.path}
              <span className="text-muted-foreground text-xs">{bytes(file.size)}</span>
            </div>
            {file.binary ? (
              <div className="text-muted-foreground text-sm">Binary file, not shown.</div>
            ) : (
              <CodeBlock code={file.text} language={languageOf(file.path) as any} showLineNumbers />
            )}
            {file.truncated && <div className="text-amber-700 text-xs">Only the beginning of the file is shown.</div>}
          </div>
        )}
      </div>
    </div>
  )
}
