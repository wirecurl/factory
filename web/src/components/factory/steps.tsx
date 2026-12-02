import { useLayoutEffect, useRef, useState, type ReactNode } from "react"
import { CheckIcon, ChevronRightIcon, LoaderCircleIcon, MinusIcon, XIcon } from "lucide-react"

import { MessageResponse } from "@/components/ai-elements/message"
import { useNow } from "@/hooks/use-run"
import { summarize, type Step } from "@/lib/activity"
import type { Tool } from "@/lib/api"
import type { Item } from "@/lib/run-view"
import { cn } from "@/lib/utils"

import { DiffCount, Reveal } from "./bits"
import { TextDiff, useDiffCounts } from "./diff"
import { relPath, splitPath, took } from "./format"
import { describe, resolvedText, type RequestItem } from "./requests"
import { useWorkspace } from "./workspace"

type ToolItem = Extract<Item, { kind: "tool" }>
type ThoughtItem = Extract<Item, { kind: "thought" }>
// What the agent does between two things it says: tool calls, thoughts and
// the requests it had answered.
export type StepItem = ToolItem | ThoughtItem | RequestItem

function input(tool: Tool): Record<string, unknown> {
  return (tool.input ?? {}) as Record<string, unknown>
}

// label says what a tool call does in plain words; the command or path
// goes beside it.
export function toolLabel(tool: Tool): { label: string; command?: string; file?: string } {
  const i = input(tool)
  const command = typeof i.command === "string" ? i.command : undefined
  const description = typeof i.description === "string" ? i.description : undefined
  if (tool.kind === "execute" || command) {
    return { label: description ?? (isRunning(tool) ? "Running a command" : "Ran a command"), command }
  }
  const d = tool.diffs?.[0]
  if (tool.kind === "edit" && d) {
    const { name } = splitPath(d.path)
    return { label: d.oldText === null ? "Created" : "Edited", file: name }
  }
  return { label: tool.title || tool.kind || "Tool" }
}

function isRunning(tool: Tool): boolean {
  return tool.status === "pending" || tool.status === "in_progress"
}

function toStep(it: StepItem): Step {
  switch (it.kind) {
    case "tool":
      return {
        kind: "tool",
        tool: { kind: it.tool.kind, status: it.tool.status, diffs: it.tool.diffs, command: typeof input(it.tool).command === "string" },
        started: it.started,
        last: it.last,
      }
    case "thought":
      return { kind: "thought", done: it.done, started: it.started, last: it.last }
    default:
      return { kind: it.kind, time: it.time }
  }
}

const mark = "size-3.5 shrink-0"

function StatusIcon({ status }: { status?: string }) {
  if (status === "completed") return <CheckIcon key="done" strokeWidth={2.5} role="img" aria-label="Done" className={cn(mark, "animate-pop text-muted-foreground")} />
  if (status === "failed") return <XIcon key="failed" strokeWidth={2.5} role="img" aria-label="Failed" className={cn(mark, "animate-pop")} />
  // cut off by the end of its turn or of the sandbox, see lib/run-view.ts
  if (status === "interrupted") return <MinusIcon strokeWidth={2.5} role="img" aria-label="Did not finish" className={cn(mark, "text-muted-foreground")} />
  return <LoaderCircleIcon role="img" aria-label="Running" className={cn(mark, "animate-spin")} />
}

function Elapsed({ since }: { since: string }) {
  const now = useNow()
  return <>{took(Math.max(0, now - Date.parse(since)))}</>
}

// Clamp shows long output up to a height and offers the rest, instead of
// a box that scrolls inside the conversation that scrolls.
function Clamp({ children }: { children: ReactNode }) {
  const box = useRef<HTMLDivElement>(null)
  const [all, setAll] = useState(false)
  const [long, setLong] = useState(false)
  useLayoutEffect(() => {
    const el = box.current
    if (!el || all) return
    const measure = () => setLong(el.scrollHeight > el.clientHeight + 1)
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(el)
    return () => ro.disconnect()
  }, [all])
  return (
    <div className="flex flex-col items-start gap-1">
      <div ref={box} className={cn("w-full overflow-hidden", !all && "max-h-72", long && !all && "[mask-image:linear-gradient(#000_calc(100%-2.5rem),transparent)]")}>
        {children}
      </div>
      {(long || all) && (
        <button type="button" onClick={() => setAll(!all)} className="cursor-pointer rounded-sm text-muted-foreground text-xs underline decoration-input underline-offset-3 hover:text-foreground">
          {all ? "Show less" : "Show all"}
        </button>
      )}
    </div>
  )
}

// A step is a row of 34px; the rows of a turn sit in one borderless box.
const rowClass = "flex min-h-8.5 w-full items-center gap-2.5 rounded-md px-2.5 text-left text-[13px]"
const rowOpens = "cursor-pointer transition-colors duration-(--duration-quick) hover:bg-accent"
const caret = "size-3 shrink-0 text-muted-foreground transition-transform duration-(--duration-base)"

function ToolRow({ item }: { item: ToolItem }) {
  const { tool } = item
  const [open, setOpen] = useState(false)
  const { label, command, file } = toolLabel(tool)
  const workspace = useWorkspace()
  const path = tool.diffs?.[0]?.path
  const diff = useDiffCounts(tool.diffs)
  const running = isRunning(tool)
  const failed = tool.status === "failed"
  const cut = tool.status === "interrupted"
  const ms = Date.parse(item.last) - Date.parse(item.started)
  const i = input(tool)
  const hasInput = !command && !tool.diffs?.length && tool.input !== undefined && Object.keys(i).length > 0
  const expandable = !!(command || tool.diffs?.length || tool.output?.length || hasInput)
  return (
    <div>
      <button
        type="button"
        onClick={() => expandable && setOpen(!open)}
        aria-expanded={expandable ? open : undefined}
        className={cn(rowClass, expandable && rowOpens)}
      >
        <StatusIcon status={tool.status} />
        <span className={cn("shrink-0", (running || failed) && "font-medium", !running && !failed && "text-muted-foreground")}>{label}</span>
        {file && (workspace && path ? (
          <span
            role="link"
            tabIndex={0}
            title="Open in the workspace"
            onClick={(e) => { e.stopPropagation(); workspace.openFile(relPath(path)) }}
            onKeyDown={(e) => { if (e.key === "Enter") { e.stopPropagation(); e.preventDefault(); workspace.openFile(relPath(path)) } }}
            className="mono min-w-0 cursor-pointer truncate underline decoration-input underline-offset-3 hover:decoration-foreground"
          >
            {file}
          </span>
        ) : (
          <span className="mono min-w-0 truncate">{file}</span>
        ))}
        {command && <span className="mono min-w-0 truncate text-muted-foreground" title={command}>$ {command}</span>}
        <span className="min-w-2 flex-1" />
        {tool.diffs?.length ? (
          <DiffCount add={diff.add} del={diff.del} />
        ) : running ? (
          <span className="shrink-0 text-xs tnum"><Elapsed since={item.started} /></span>
        ) : cut ? (
          <span className="shrink-0 text-muted-foreground text-xs">did not finish</span>
        ) : (
          ms >= 2000 && <span className="shrink-0 text-muted-foreground text-xs tnum">{took(ms)}</span>
        )}
        {expandable && <ChevronRightIcon className={cn(caret, open && "rotate-90")} />}
      </button>
      <Reveal open={open}>
        <div className="flex flex-col gap-2 pt-1 pr-1 pb-2 pl-7">
          {command && <pre className="mono overflow-x-auto whitespace-pre-wrap rounded-sm bg-code px-3 py-2">{command}</pre>}
          {tool.diffs?.map((d, k) => (
            <div key={k} className="flex flex-col gap-1">
              <span className="mono text-muted-foreground">{splitPath(d.path).dir ? `${splitPath(d.path).dir}/` : ""}{splitPath(d.path).name}</span>
              <TextDiff oldText={d.oldText} newText={d.newText} className="rounded-sm" />
            </div>
          ))}
          {hasInput && <Clamp><pre className="mono overflow-x-auto rounded-sm bg-code px-3 py-2">{JSON.stringify(tool.input, null, 2)}</pre></Clamp>}
          {tool.output?.map((o, k) => (
            <Clamp key={k}>
              <div className="prose-agent tool-output text-sm [&>div>*:first-child]:mt-0 [&>div>*:last-child]:mb-0">
                <MessageResponse>{o}</MessageResponse>
              </div>
            </Clamp>
          ))}
        </div>
      </Reveal>
    </div>
  )
}

function ThoughtRow({ item }: { item: ThoughtItem }) {
  const [open, setOpen] = useState(false)
  const ms = Date.parse(item.last) - Date.parse(item.started)
  const label = item.done ? (ms >= 1000 ? `Thought for ${took(ms, true)}` : "Thought briefly") : "Thinking"
  return (
    <div>
      <button type="button" onClick={() => setOpen(!open)} aria-expanded={open} className={cn(rowClass, rowOpens, "text-muted-foreground", !item.done && "animate-state-pulse")}>
        <span aria-hidden className={cn(mark, "flex items-center justify-center")}><i className="size-1 rounded-full bg-current" /></span>
        <span className="min-w-0 flex-1 truncate">{label}</span>
        <ChevronRightIcon className={cn(caret, open && "rotate-90")} />
      </button>
      <Reveal open={open}>
        <p className="whitespace-pre-wrap pt-1 pr-1 pb-2 pl-7 text-muted-foreground text-sm">{item.text}</p>
      </Reveal>
    </div>
  )
}

// RequestRow is an answered request, collapsed to one line.
function RequestRow({ item }: { item: RequestItem }) {
  const what = describe(item).headline
  const allowed = item.resolved?.answer?.optionId && item.kind === "permission"
    ? item.request.options.find((o) => o.id === item.resolved!.answer!.optionId)?.kind.startsWith("allow")
    : item.resolved?.answer?.action === "accept"
  return (
    <div className={rowClass}>
      {allowed ? <CheckIcon strokeWidth={2.5} className={cn(mark, "text-muted-foreground")} /> : <XIcon strokeWidth={2.5} className={cn(mark, "text-muted-foreground")} />}
      <span className="min-w-0 flex-1 truncate">{what}</span>
      <span className="shrink-0 text-muted-foreground text-xs tnum">{resolvedText(item)}</span>
    </div>
  )
}

function StepRow({ item }: { item: StepItem }) {
  if (item.kind === "tool") return <ToolRow item={item} />
  if (item.kind === "thought") return <ThoughtRow item={item} />
  return <RequestRow item={item} />
}

function firstTime(items: StepItem[]): string | undefined {
  const it = items[0]
  return it ? (it.kind === "permission" || it.kind === "question" ? it.time : it.started) : undefined
}

// Steps is the work between two things the agent says, as one line that
// opens: "Worked for 3m 40s · read 6 files · edited 2 files · ran 2
// commands". While the agent is at it, the steps show as they happen; when
// it is done they fold into the line. A single step needs no summary.
export function Steps({ items, live }: { items: StepItem[]; live: boolean }) {
  const [chosen, setChosen] = useState<boolean>()
  if (items.length === 1) return <div className="rounded-md bg-card"><StepRow item={items[0]} /></div>

  const sum = summarize(items.map(toStep))
  const going = live || sum.running
  const open = chosen ?? going
  const since = firstTime(items)
  const parts = going
    ? ["Working", ...(since ? [<Elapsed key="t" since={since} />] : [])]
    : [sum.ms >= 1000 ? `Worked for ${took(sum.ms)}` : "Worked", ...sum.parts]
  return (
    <div className="flex flex-col rounded-md bg-card">
      <button type="button" onClick={() => setChosen(!open)} aria-expanded={open} className={cn(rowClass, rowOpens, "text-muted-foreground")}>
        <ChevronRightIcon className={cn(caret, "mx-px", open && "rotate-90")} />
        <span className="min-w-0 truncate tnum">
          {parts.map((p, i) => <span key={i}>{i > 0 && " · "}{p}</span>)}
          {!going && sum.failed > 0 && <span className="font-medium text-foreground"> · {sum.failed} failed</span>}
        </span>
      </button>
      <Reveal open={open}>
        <div className="flex flex-col pb-1 pl-4">
          {items.map((it, i) => (
            <div key={it.key} className={cn(i > 0 && "animate-enter")}><StepRow item={it} /></div>
          ))}
        </div>
      </Reveal>
    </div>
  )
}
