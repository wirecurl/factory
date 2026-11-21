import { createContext, useCallback, useContext, useEffect, useMemo, useState, type CSSProperties } from "react"
import { SidebarSimpleIcon, XIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { api, type Run, type RunDiff, type RunRepo } from "@/lib/api"
import type { RunView } from "@/lib/run-view"
import { cn } from "@/lib/utils"

import { Segmented } from "./bits"
import { Branch } from "./branch"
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
        "inline-flex h-7 shrink-0 animate-pop items-center gap-0.5 rounded-full pr-1 pl-3 font-medium text-sm transition-colors duration-(--duration-quick)",
        active ? "bg-accent text-foreground" : "text-muted-foreground hover:bg-secondary hover:text-foreground",
      )}
    >
      <button
        type="button"
        role="tab"
        aria-selected={active}
        title={dir ? `${dir}/${name}` : name}
        onClick={onShow}
        onAuxClick={(e) => e.button === 1 && onClose()}
        className="max-w-40 cursor-pointer truncate"
      >
        {name}
      </button>
      <button
        type="button"
        aria-label={`Close ${name}`}
        onClick={onClose}
        className="inline-flex size-5 cursor-pointer items-center justify-center rounded-full opacity-60 hover:bg-input hover:opacity-100"
      >
        <XIcon weight="bold" className="size-3" />
      </button>
    </span>
  )
}

// Workspace is the run's work: what changed, the files, the preview, and
// files kept open in tabs of their own.
export function Workspace({ run, record, onRunChange, view, tabs, width, onCollapse, repo, title, busy, owner }: {
  run: string
  record?: Run
  onRunChange: () => void
  view: RunView
  tabs: Tabs
  width: number
  onCollapse: () => void
  repo?: RunRepo
  title: string
  busy: boolean
  owner: string
}) {
  const [diff, setDiff] = useState<RunDiff>()
  const [error, setError] = useState<string>()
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
      className="flex min-h-0 min-w-0 shrink-0 flex-col overflow-hidden rounded-lg border bg-card shadow-card max-lg:mx-3 max-lg:mb-3 max-lg:flex-1 lg:mr-3 lg:mb-3 lg:w-(--ws-w)"
    >
      <div className="flex items-center gap-2 px-3 py-2.5">
        <Segmented<View>
          className="shrink-0 flex-nowrap"
          label="Workspace"
          value={current ?? ("" as View)}
          onChange={tabs.show}
          options={[
            { value: "changes", label: "Changes", count: diff?.files.length || undefined },
            ...(repo ? [{ value: "branch" as View, label: "Branch" }] : []),
            { value: "files", label: "Files" },
            { value: "preview", label: "Preview", count: view.ports.length || undefined },
          ]}
        />
        <div role="tablist" aria-label="Open files" className="flex min-w-0 flex-1 gap-1 overflow-x-auto [scrollbar-width:none]">
          {tabs.files.map((p) => (
            <FileTab key={p} path={p} active={file === p} onShow={() => tabs.show(`file:${p}`)} onClose={() => tabs.close(p)} />
          ))}
        </div>
        {diff && diff.files.length > 0 && (
          <span className="mono shrink-0 tnum">
            <span className="text-diff-add">+{add}</span> <span className="text-diff-del">−{del}</span>
          </span>
        )}
        <Button variant="ghost" size="icon" className="shrink-0" aria-label="Hide the workspace" title="Hide the workspace (⌘\)" onClick={onCollapse}>
          <SidebarSimpleIcon weight="bold" className="-scale-x-100" />
        </Button>
      </div>
      <div key={tabs.active} className={cn("flex min-h-0 flex-1 animate-fade flex-col", current !== "files" && "overflow-y-auto")}>
        {current === "changes" && <Changes diff={diff} error={error} onOpen={tabs.open} />}
        {current === "branch" && <Branch run={run} title={title} version={view.completedTurns * 1000 + view.gitChanges} busy={busy} owner={owner} />}
        {current === "files" && <Files run={run} version={view.completedTurns} changes={diff?.files} patches={patches} onOpen={tabs.open} />}
        {current === "preview" && <Preview ports={view.ports} awake={view.awake} run={record} onChange={onRunChange} />}
        {file && (
          <div className="flex min-h-0 flex-1 px-3 pb-3">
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
    </section>
  )
}
