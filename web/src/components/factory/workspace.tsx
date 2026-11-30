import { createContext, useCallback, useContext, useEffect, useMemo, useState, type CSSProperties } from "react"
import { SidebarSimpleIcon, XIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { api, type Run, type RunDiff, type RunRepo } from "@/lib/api"
import type { RunView } from "@/lib/run-view"
import { cn } from "@/lib/utils"

import { DiffCount } from "./bits"
import { Branch, GitLine, OpenPullDialog, useBranch } from "./branch"
import { Changes } from "./changes"
import { splitPatch } from "./diff"
import { FileView, Files } from "./files"
import { relPath, splitPath } from "./format"
import { Preview } from "./preview"

export type View = "changes" | "branch" | "files" | "preview"
const views: View[] = ["changes", "branch", "files", "preview"]
const maxTabs = 12

export interface Tabs {
  active: string // a view, or "file:" and a path
  files: string[]
  open: (path: string) => void
  close: (path: string) => void
  show: (id: string) => void
}

// useTabs keeps the workspace's open files and the active tab of a run, in
// this browser.
export function useTabs(run: string): Tabs {
  const key = `factory.tabs.${run}`
  const read = () => {
    try {
      const s = JSON.parse(localStorage.getItem(key) ?? "")
      return { active: String(s.active ?? "changes"), files: Array.isArray(s.files) ? (s.files as string[]) : [] }
    } catch {
      return { active: "changes", files: [] as string[] }
    }
  }
  const [state, setState] = useState(read)
  useEffect(() => setState(read()), [run])
  const save = useCallback(
    (next: { active: string; files: string[] }) => {
      setState(next)
      localStorage.setItem(key, JSON.stringify(next))
    },
    [key],
  )
  return {
    ...state,
    open: (path) => {
      const p = relPath(path)
      const files = state.files.includes(p) ? state.files : [...state.files, p].slice(-maxTabs)
      save({ active: `file:${p}`, files })
    },
    close: (path) => {
      const i = state.files.indexOf(path)
      const files = state.files.filter((f) => f !== path)
      const active = state.active === `file:${path}` ? (files[Math.min(i, files.length - 1)] ? `file:${files[Math.min(i, files.length - 1)]}` : "changes") : state.active
      save({ active, files })
    },
    show: (id) => save({ ...state, active: id }),
  }
}

// The conversation opens files in the workspace through this.
const WorkspaceContext = createContext<{ openFile: (path: string) => void } | null>(null)
export const WorkspaceProvider = WorkspaceContext.Provider
export function useWorkspace() {
  return useContext(WorkspaceContext)
}

function FileTab({ path, active, onShow, onClose }: { path: string; active: boolean; onShow: () => void; onClose: () => void }) {
  const { name, dir } = splitPath(path)
  return (
    <span
      className={cn(
        "inline-flex h-6.5 shrink-0 animate-pop items-center gap-0.5 rounded-md pr-0.5 pl-2.5 text-sm transition-colors duration-(--duration-quick)",
        active ? "bg-secondary text-foreground" : "text-muted-foreground hover:bg-muted hover:text-foreground",
      )}
    >
      <button
        type="button"
        role="tab"
        aria-selected={active}
        title={dir ? `${dir}/${name}` : name}
        onClick={onShow}
        onAuxClick={(e) => e.button === 1 && onClose()}
        className="mono max-w-40 cursor-pointer truncate text-[12px]"
      >
        {name}
      </button>
      <button
        type="button"
        aria-label={`Close ${name}`}
        onClick={onClose}
        className="inline-flex size-5 cursor-pointer items-center justify-center rounded-sm opacity-60 hover:bg-input hover:opacity-100"
      >
        <XIcon weight="bold" className="size-3" />
      </button>
    </span>
  )
}

// ViewTab is one of the workspace's views, as a word with a line under the
// one that is shown.
function ViewTab({ label, count, active, onShow }: { label: string; count?: number; active: boolean; onShow: () => void }) {
  return (
    <button
      type="button"
      role="tab"
      aria-selected={active}
      onClick={onShow}
      className={cn(
        "-mb-px inline-flex h-10 shrink-0 cursor-pointer items-center gap-1.5 border-b-2 font-medium transition-colors duration-(--duration-quick)",
        active ? "border-foreground text-foreground" : "border-transparent text-muted-foreground hover:text-foreground",
      )}
    >
      {label}
      {count !== undefined && <span className="font-normal text-muted-foreground text-xs tnum">{count}</span>}
    </button>
  )
}

// Workspace is the run's work, as a column of its own beside the
// conversation: what changed, the files, the preview, and files kept open
// in tabs. With a repository, a line under the tabs always says where the
// branch stands and hands the work over.
export function Workspace({ run, record, onRunChange, view, tabs, width, onCollapse, onContent, repo, title, busy, owner }: {
  run: string
  record?: Run
  onRunChange: () => void
  view: RunView
  tabs: Tabs
  width: number
  onCollapse: () => void
  // told whether there is anything to see: changes, a preview, an open file
  // or a branch. Undefined until the changes have loaded.
  onContent?: (has: boolean | undefined) => void
  repo?: RunRepo
  title: string
  busy: boolean
  owner: string
}) {
  const [diff, setDiff] = useState<RunDiff>()
  const [error, setError] = useState<string>()
  const [pull, setPull] = useState(false)
  // The diff reloads when a turn ends.
  useEffect(() => {
    let alive = true
    api.diff(run).then(
      (d) => alive && (setDiff(d), setError(undefined)),
      (e) => alive && setError(e.message),
    )
    return () => {
      alive = false
    }
  }, [run, view.completedTurns])
  const has = diff || error ? (diff?.files.length ?? 0) > 0 || view.ports.length > 0 || tabs.files.length > 0 || !!repo : undefined
  useEffect(() => onContent?.(has), [has, onContent])
  const branch = useBranch(run, view.completedTurns * 1000 + view.gitChanges, !!repo)
  const patches = useMemo(() => splitPatch(diff?.patch ?? ""), [diff?.patch])
  const stats = useMemo(() => new Map((diff?.files ?? []).map((f) => [f.path, f])), [diff])
  const add = diff?.files.reduce((n, f) => n + f.additions, 0) ?? 0
  const del = diff?.files.reduce((n, f) => n + f.deletions, 0) ?? 0
  const file = tabs.active.startsWith("file:") ? tabs.active.slice(5) : undefined
  let current: View | undefined = views.includes(tabs.active as View) ? (tabs.active as View) : file ? undefined : "changes"
  if (current === "branch" && !repo) current = "changes"

  return (
    <section
      aria-label="Workspace"
      style={{ "--ws-w": `${width}px` } as CSSProperties}
      className="flex min-h-0 min-w-0 shrink-0 flex-col overflow-hidden bg-background max-lg:flex-1 max-lg:border-t lg:w-(--ws-w) lg:border-l"
    >
      <div role="tablist" aria-label="Workspace" className="flex h-10 shrink-0 items-center gap-4.5 border-b pr-1.5 pl-4">
        <ViewTab label="Changes" count={diff?.files.length || undefined} active={current === "changes"} onShow={() => tabs.show("changes")} />
        <ViewTab label="Files" active={current === "files"} onShow={() => tabs.show("files")} />
        <ViewTab label="Preview" count={view.ports.length || undefined} active={current === "preview"} onShow={() => tabs.show("preview")} />
        <span className="flex-1" />
        {diff && diff.files.length > 0 && <DiffCount add={add} del={del} className="shrink-0" />}
        <Button variant="ghost" size="icon" className="shrink-0" aria-label="Hide the workspace" title="Hide the workspace (⌘\)" onClick={onCollapse}>
          <SidebarSimpleIcon weight="bold" className="-scale-x-100" />
        </Button>
      </div>
      {tabs.files.length > 0 && (
        <div role="tablist" aria-label="Open files" className="flex h-9 shrink-0 items-center gap-1 overflow-x-auto border-b px-2 [scrollbar-width:none]">
          {tabs.files.map((p) => (
            <FileTab key={p} path={p} active={file === p} onShow={() => tabs.show(`file:${p}`)} onClose={() => tabs.close(p)} />
          ))}
        </div>
      )}
      {repo && (
        <GitLine repo={repo} b={branch} busy={busy} active={current === "branch"} onDetails={() => tabs.show(current === "branch" ? "changes" : "branch")} onOpenPull={() => setPull(true)} />
      )}
      <div key={tabs.active} className={cn("flex min-h-0 flex-1 animate-fade flex-col", current !== "files" && "overflow-y-auto")}>
        {current === "changes" && <Changes run={run} diff={diff} error={error} onOpen={tabs.open} />}
        {current === "branch" && <Branch run={run} b={branch} busy={busy} owner={owner} />}
        {current === "files" && <Files run={run} version={view.completedTurns} changes={diff?.files} patches={patches} onOpen={tabs.open} />}
        {current === "preview" && (
          <div className="flex min-h-0 flex-1 flex-col pt-2.5">
            <Preview ports={view.ports} awake={view.awake} run={record} onChange={onRunChange} />
          </div>
        )}
        {file && (
          <div className="flex min-h-0 flex-1 p-3">
            <FileView
              key={file}
              run={run}
              path={file}
              version={view.completedTurns}
              stat={stats.get(file)}
              patch={patches.get(file)}
              defaultMode={patches.has(file) ? "changes" : "file"}
            />
          </div>
        )}
      </div>
      {repo && <OpenPullDialog run={run} title={title} open={pull} onOpenChange={setPull} onDone={branch.reload} />}
    </section>
  )
}
