import { createContext, useCallback, useContext, useEffect, useMemo, useState, type CSSProperties, type ReactNode } from "react"
import { ChevronLeftIcon, CodeXmlIcon, EyeIcon, FileSearchIcon, Maximize2Icon, Minimize2Icon, SquareTerminalIcon, XIcon } from "lucide-react"

import { api, type Run, type RunDiff } from "@/lib/api"
import { splitPatch } from "@/lib/patch"
import type { RunView } from "@/lib/run-view"
import { cn } from "@/lib/utils"

import { IconButton } from "./bits"
import { Code } from "./code"
import { type CodeTarget } from "./code-links"
import { FileView, type RunTree, useTree } from "./files"
import { relPath, splitPath } from "./format"
import { Preview } from "./preview"
import { TerminalView } from "./terminal-view"

export type View = "code" | "preview" | "terminal"
const views: View[] = ["code", "preview", "terminal"]
// Changes and Files were two views before they became one.
const formerly: Record<string, View> = { changes: "code", files: "code" }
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
      // A shell opens only when asked for, not with the page.
      const active = String(s.active === "terminal" ? "code" : (s.active ?? "code"))
      return { active: formerly[active] ?? active, files: Array.isArray(s.files) ? (s.files as string[]) : [] }
    } catch {
      return { active: "code", files: [] as string[] }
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
      const active = state.active === `file:${path}` ? (files[Math.min(i, files.length - 1)] ? `file:${files[Math.min(i, files.length - 1)]}` : "code") : state.active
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
        "inline-flex h-7 shrink-0 animate-pop items-center gap-0.5 rounded-full pr-1 pl-3 text-sm transition-colors duration-(--duration-quick)",
        active ? "bg-secondary text-foreground" : "text-muted-foreground hover:bg-accent hover:text-foreground",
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
        className="inline-flex size-5 cursor-pointer items-center justify-center rounded-full opacity-60 hover:bg-accent hover:opacity-100"
      >
        <XIcon className="size-3" />
      </button>
    </span>
  )
}

// ViewTab is one of the result's views: a pill with its icon, filled
// where it is shown.
function ViewTab({ icon, label, count, active, onShow }: { icon: ReactNode; label: string; count?: string; active: boolean; onShow: () => void }) {
  return (
    <button
      type="button"
      role="tab"
      aria-selected={active}
      onClick={onShow}
      className={cn(
        "inline-flex h-8 shrink-0 cursor-pointer items-center gap-2 rounded-full pr-3.5 pl-2.5 text-sm transition-colors duration-(--duration-quick) [&_svg]:size-4",
        active ? "bg-secondary font-medium text-foreground" : "text-muted-foreground hover:text-foreground",
      )}
    >
      {icon}
      {label}
      {count && <span className="font-normal text-muted-foreground">· {count}</span>}
    </button>
  )
}

// Workspace is the result box beside the conversation: what changed, the
// files, the preview, and files kept open in tabs. It is a borderless box
// on the content ground; nothing parts its tabs from its content but space.
export function Workspace({ run, record, onRunChange, view, code, target, tabs, width, sheet, onCollapse, focused, onFocus, onContent, onFind, shell }: {
  run: string
  // the run's changes and work tree, loaded by the run's page
  code: RunCode
  target?: CodeTarget
  record?: Run
  onRunChange: () => void
  view: RunView
  tabs: Tabs
  width: number
  // On a phone the result is a page over the conversation: it has the
  // whole screen and leads back to the conversation from its top left.
  sheet?: boolean
  onCollapse: () => void
  // Focused, the result takes the run's whole width and the conversation
  // steps aside; onFocus switches, where there is a conversation beside.
  focused?: boolean
  onFocus?: () => void
  // told whether there is anything to see: changes, a preview or an open
  // file, and how many files changed. Undefined until the changes loaded.
  onContent?: (has: boolean | undefined, changed?: number) => void
  // opens the search for a file of the run
  onFind: () => void
  // whether the person may open a shell in the sandbox
  shell?: boolean
}) {
  const { diff, error } = code
  const changed = diff?.files.length
  const has = diff || error ? (changed ?? 0) > 0 || view.ports.length > 0 || tabs.files.length > 0 : undefined
  useEffect(() => onContent?.(has, changed), [has, changed, onContent])
  const patches = useMemo(() => splitPatch(diff?.patch ?? ""), [diff?.patch])
  const stats = useMemo(() => new Map((diff?.files ?? []).map((f) => [f.path, f])), [diff])
  const file = tabs.active.startsWith("file:") ? tabs.active.slice(5) : undefined
  const shown: View | undefined = views.includes(tabs.active as View) ? (tabs.active as View) : file ? undefined : "code"
  const current = shown === "terminal" && !shell ? "code" : shown
  // The shell lives on behind the other tabs once opened, until the run's
  // page closes.
  const [shellOf, setShellOf] = useState<string>()
  if (current === "terminal" && shellOf !== run) setShellOf(run)
  // Wide, the changes and the live preview sit side by side.
  const besidePreview = width >= 1100 && view.ports.length > 0 && view.awake
  const preview = <Preview ports={view.ports} awake={view.awake} run={record} onChange={onRunChange} />

  return (
    <section
      aria-label="Result"
      style={sheet ? undefined : ({ "--ws-w": `${width - 12}px` } as CSSProperties)}
      className={cn(
        "flex min-h-0 min-w-0 flex-col overflow-hidden",
        // --ws-bg is the box's ground, for what sticks to its top inside.
        sheet ? "flex-1 bg-background pb-safe [--ws-bg:var(--background)]" : "mr-3 mb-3 w-(--ws-w) shrink-0 rounded-box bg-card [--ws-bg:var(--card)]",
      )}
    >
      <div role="tablist" aria-label="Result" className={cn("flex shrink-0 items-center gap-1 overflow-x-auto [scrollbar-width:none]", sheet ? "h-13 pr-3 pl-1" : "h-12 px-2")}>
        {sheet && <IconButton label="Back to the conversation" className="size-10 shrink-0 rounded-full [&_svg]:size-5.5" onClick={onCollapse}><ChevronLeftIcon /></IconButton>}
        <ViewTab icon={<CodeXmlIcon />} label="Code" count={changed ? `${changed} changed` : undefined} active={current === "code"} onShow={() => tabs.show("code")} />
        <ViewTab icon={<EyeIcon />} label="Preview" count={view.ports.length ? String(view.ports.length) : undefined} active={current === "preview"} onShow={() => tabs.show("preview")} />
        {shell && <ViewTab icon={<SquareTerminalIcon />} label="Terminal" active={current === "terminal"} onShow={() => tabs.show("terminal")} />}
        {tabs.files.map((p) => (
          <FileTab key={p} path={p} active={file === p} onShow={() => tabs.show(`file:${p}`)} onClose={() => tabs.close(p)} />
        ))}
        <span className="flex-1" />
        <IconButton label="Open a file" keys="⌘P" className="shrink-0" onClick={onFind}><FileSearchIcon /></IconButton>
        {onFocus && (
          <IconButton label={focused ? "Back beside the conversation" : "Use the whole width"} keys="⇧⌘\" className="shrink-0" onClick={onFocus}>
            {focused ? <Minimize2Icon /> : <Maximize2Icon />}
          </IconButton>
        )}
      </div>
      {shell && shellOf === run && (
        <div className={cn("min-h-0 flex-1 flex-col", current === "terminal" ? "flex" : "hidden")}>
          <TerminalView run={run} expired={record?.state === "expired"} awake={view.awake} active={current === "terminal"} onChange={onRunChange} />
        </div>
      )}
      <div key={tabs.active} className={cn("flex min-h-0 flex-1 animate-fade flex-col", current === "preview" && "overflow-y-auto", current === "terminal" && "hidden")}>
        {current === "code" && (
          <Code run={run} diff={diff} error={error} all={code.tree} target={target} version={view.completedTurns} onKeep={tabs.open}
            width={besidePreview ? width * 0.62 : width} aside={besidePreview ? preview : undefined} />
        )}
        {current === "preview" && <div className="flex min-h-0 flex-1 flex-col">{preview}</div>}
        {file && (
          <div className="flex min-h-0 flex-1 px-1.5">
            <FileView
              key={file}
              run={run}
              path={file}
              version={view.completedTurns}
              stat={stats.get(file)}
              patch={patches.get(file)}
              files={code.files}
              defaultMode={patches.has(file) ? "changes" : "file"}
            />
          </div>
        )}
      </div>
    </section>
  )
}

// RunCode is what a run did to its work directory: the diff since its first
// sandbox started and the tree of its files, both again after every turn.
export interface RunCode {
  diff?: RunDiff
  error?: string
  tree: RunTree
  // every file there is or was: the tree's and the changed ones
  files: Set<string>
}

export function useRunCode(run: string, version: number): RunCode {
  const [loaded, setLoaded] = useState<{ run: string; diff?: RunDiff; error?: string }>({ run })
  useEffect(() => {
    let alive = true
    api.diff(run).then(
      (d) => alive && setLoaded({ run, diff: d }),
      (e) => alive && setLoaded({ run, error: e.message }),
    )
    return () => {
      alive = false
    }
  }, [run, version])
  const tree = useTree(run, version)
  const diff = loaded.run === run ? loaded.diff : undefined
  const error = loaded.run === run ? loaded.error : undefined
  const files = useMemo(
    () => new Set([...(tree.entries ?? []).filter((e) => !e.dir).map((e) => e.path), ...(diff?.files ?? []).map((f) => f.path)]),
    [tree.entries, diff],
  )
  return { diff, error, tree, files }
}
