import { useState } from "react"
import { CaretRightIcon, CheckIcon, CircleNotchIcon, XIcon } from "@phosphor-icons/react"

import { MessageResponse } from "@/components/ai-elements/message"
import { useNow } from "@/hooks/use-run"
import type { Tool } from "@/lib/api"
import type { Item } from "@/lib/run-view"
import { cn } from "@/lib/utils"

import { DiffCount, Reveal } from "./bits"
import { TextDiff, useDiffCounts } from "./diff"
import { relPath, splitPath, took } from "./format"
import { describe, resolvedText, type RequestItem } from "./requests"
import { useWorkspace } from "./workspace"

type ToolItem = Extract<Item, { kind: "tool" }>
export type GroupItem = ToolItem | RequestItem

function input(tool: Tool): Record<string, unknown> {
  return (tool.input ?? {}) as Record<string, unknown>
}

// label says what a tool call does in plain words; the command or path
// goes underneath.
export function toolLabel(tool: Tool): { label: string; command?: string; file?: string } {
  const i = input(tool)
  const command = typeof i.command === "string" ? i.command : undefined
  const description = typeof i.description === "string" ? i.description : undefined
  if (tool.kind === "execute" || command) {
    return { label: description ?? (tool.status === "completed" ? "Ran a command" : "Running a command"), command }
  }
  const d = tool.diffs?.[0]
  if (tool.kind === "edit" && d) {
    const { name } = splitPath(d.path)
    return { label: d.oldText === null ? "Created" : "Edited", file: name }
  }
  return { label: tool.title || tool.kind || "Tool" }
}

function StatusIcon({ status }: { status?: string }) {
  if (status === "completed") return <CheckIcon key="done" weight="bold" role="img" aria-label="Done" className="size-4 shrink-0 animate-pop text-muted-foreground" />
  if (status === "failed") return <XIcon key="failed" weight="bold" role="img" aria-label="Failed" className="size-4 shrink-0 animate-pop" />
  return <CircleNotchIcon weight="bold" role="img" aria-label="Running" className="size-4 shrink-0 animate-spin" />
}

function Elapsed({ since }: { since: string }) {
  const now = useNow()
  return <>{took(now - Date.parse(since))}</>
}

function ToolRow({ item }: { item: ToolItem }) {
  const { tool } = item
  const [open, setOpen] = useState(tool.status === "failed")
  const { label, command, file } = toolLabel(tool)
  const workspace = useWorkspace()
  const path = tool.diffs?.[0]?.path
  const diff = useDiffCounts(tool.diffs)
  const running = tool.status === "pending" || tool.status === "in_progress"
  const second = command && (running || tool.status === "failed")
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
        className={cn("flex w-full items-center gap-3 px-3.5 py-2 text-left", second ? "min-h-14" : "min-h-11.5", expandable && "cursor-pointer transition-colors duration-(--duration-quick) hover:bg-muted")}
      >
        <StatusIcon status={tool.status} />
        <span className="flex min-w-0 flex-1 flex-col">
          <span className={cn("truncate", (running || second) && "font-medium")}>
            {label}
            {file && (
              <>
                {" "}
                {workspace && path ? (
                  <span
                    role="link"
                    tabIndex={0}
                    title="Open in the workspace"
                    onClick={(e) => { e.stopPropagation(); workspace.openFile(relPath(path)) }}
                    onKeyDown={(e) => { if (e.key === "Enter") { e.stopPropagation(); e.preventDefault(); workspace.openFile(relPath(path)) } }}
                    className="mono cursor-pointer underline decoration-input underline-offset-3 hover:decoration-foreground"
                  >
                    {file}
                  </span>
                ) : (
                  <span className="mono">{file}</span>
                )}
              </>
            )}
          </span>
          {second && <span className="mono truncate text-muted-foreground">{command}</span>}
        </span>
        {tool.diffs?.length ? (
          <DiffCount add={diff.add} del={diff.del} />
        ) : running ? (
          <span className="text-sm tnum"><Elapsed since={item.started} /></span>
        ) : (
          ms >= 2000 && <span className="text-muted-foreground text-sm tnum">{took(ms)}</span>
        )}
        {expandable && <CaretRightIcon weight="bold" className={cn("size-3.5 shrink-0 text-muted-foreground transition-transform duration-(--duration-base)", open && "rotate-90")} />}
      </button>
      <Reveal open={open}>
        <div className="flex flex-col gap-2 px-3.5 pb-3">
          {command && <pre className="mono overflow-x-auto whitespace-pre-wrap rounded-sm bg-code px-3 py-2">{command}</pre>}
          {tool.diffs?.map((d, k) => (
            <div key={k} className="flex flex-col gap-1">
              <span className="mono text-muted-foreground">{splitPath(d.path).dir ? `${splitPath(d.path).dir}/` : ""}{splitPath(d.path).name}</span>
              <TextDiff oldText={d.oldText} newText={d.newText} />
            </div>
          ))}
          {hasInput && <pre className="mono max-h-64 overflow-auto rounded-sm bg-code px-3 py-2">{JSON.stringify(tool.input, null, 2)}</pre>}
          {tool.output?.map((o, k) => (
            <div key={k} className="prose-agent text-sm [&>div>*:first-child]:mt-0 [&>div>*:last-child]:mb-0">
              <MessageResponse>{o}</MessageResponse>
            </div>
          ))}
        </div>
      </Reveal>
    </div>
  )
}

// RequestRow is an answered request, collapsed to one line in the stream.
function RequestRow({ item }: { item: RequestItem }) {
  const what = describe(item).headline
  const allowed = item.resolved?.answer?.optionId && item.kind === "permission"
    ? item.request.options.find((o) => o.id === item.resolved!.answer!.optionId)?.kind.startsWith("allow")
    : item.resolved?.answer?.action === "accept"
  return (
    <div className="flex min-h-11.5 items-center gap-3 px-3.5 py-2">
      {allowed ? <CheckIcon weight="bold" className="size-4 shrink-0 text-muted-foreground" /> : <XIcon weight="bold" className="size-4 shrink-0 text-muted-foreground" />}
      <span className="min-w-0 flex-1 truncate">{what}</span>
      <span className="shrink-0 text-muted-foreground text-sm tnum">{resolvedText(item)}</span>
    </div>
  )
}

// ToolGroup is consecutive tool calls in one card, as list rows.
export function ToolGroup({ items }: { items: GroupItem[] }) {
  return (
    <div className="overflow-hidden rounded-lg border bg-card shadow-card [&>*+*]:border-t">
      {items.map((it, i) => (
        <div key={it.key} className={cn(i > 0 && "animate-enter")}>{it.kind === "tool" ? <ToolRow item={it} /> : <RequestRow item={it} />}</div>
      ))}
    </div>
  )
}
