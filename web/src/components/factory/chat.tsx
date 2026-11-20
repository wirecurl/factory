import { useState } from "react"
import { CaretRightIcon, CheckIcon, CircleNotchIcon } from "@phosphor-icons/react"

import { Conversation, ConversationContent, ConversationScrollButton } from "@/components/ai-elements/conversation"
import { MessageResponse } from "@/components/ai-elements/message"
import { attachmentURL } from "@/lib/api"
import type { Item, PlanEntry, RunView } from "@/lib/run-view"
import { cn } from "@/lib/utils"

import { Empty, Meter, Reveal } from "./bits"
import { clock, money, tokens, took } from "./format"
import { StateGlyph } from "./glyph"
import { ToolGroup, type GroupItem } from "./tool-card"

function Plan({ entries }: { entries: PlanEntry[] }) {
  const done = entries.filter((e) => e.status === "completed").length
  return (
    <div className="flex flex-col gap-1.5 rounded-lg border bg-card px-4 pt-3.5 pb-2.5 shadow-card">
      <div className="flex items-center gap-2.5 pb-1">
        <span className="flex-1 font-semibold">Plan</span>
        <span className="text-muted-foreground text-sm tnum">{done} of {entries.length}</span>
        <Meter value={entries.length ? (done / entries.length) * 100 : 0} className="w-14" />
      </div>
      <ul className="flex flex-col">
        {entries.map((e, i) => (
          <li key={i} className={cn("flex min-h-8 items-center gap-2.5", e.status === "completed" && "text-muted-foreground", e.status === "in_progress" && "font-medium")}>
            {e.status === "completed" ? (
              <span key="done" className="flex size-4 shrink-0 animate-pop items-center justify-center rounded-full bg-current">
                <CheckIcon weight="bold" className="size-2.5 text-card" />
              </span>
            ) : e.status === "in_progress" ? (
              <CircleNotchIcon weight="bold" className="size-4 shrink-0 animate-spin" />
            ) : (
              <span className="size-3.5 shrink-0 rounded-full border-[1.6px] border-muted-foreground m-px" />
            )}
            {e.content}
          </li>
        ))}
      </ul>
    </div>
  )
}

function Thought({ item }: { item: Extract<Item, { kind: "thought" }> }) {
  const [open, setOpen] = useState(false)
  const ms = Date.parse(item.last) - Date.parse(item.started)
  const label = item.done ? (ms >= 1000 ? `Thought for ${took(ms, true)}` : "Thought briefly") : "Thinking"
  return (
    <div className="-my-1.5 flex flex-col gap-1.5">
      <button
        type="button"
        onClick={() => setOpen(!open)}
        aria-expanded={open}
        className={cn("-ml-2 inline-flex h-6 cursor-pointer items-center gap-1.5 self-start rounded-full px-2 text-muted-foreground text-sm transition-colors duration-(--duration-quick) hover:bg-secondary hover:text-foreground", !item.done && "animate-state-pulse")}
      >
        {label}
        <CaretRightIcon weight="bold" className={cn("size-3.5 transition-transform duration-(--duration-base)", open && "rotate-90")} />
      </button>
      <Reveal open={open}>
        <p className="whitespace-pre-wrap border-l-2 pl-3 text-muted-foreground text-sm">{item.text}</p>
      </Reveal>
    </div>
  )
}

const severityStyle: Record<string, string> = {
  blocker: "text-state-failed",
  concern: "text-state-waiting",
  nit: "text-muted-foreground",
}

// Advice is the advisor's review of a turn: nothing when the work is on
// track, otherwise its notes by severity.
function Advice({ item }: { item: Extract<Item, { kind: "advice" }> }) {
  const who = item.advisor ?? "Advisor"
  if (item.state === "reviewing") {
    return (
      <Line>
        <StateGlyph state="running" size={12} label={false} /> {who} is reviewing turn {item.turn}
      </Line>
    )
  }
  if (item.state === "failed") return <Line>{who} could not review turn {item.turn}: {item.message} · {clock(item.time)}</Line>
  if (item.notes.length === 0) return <Line>{who}: nothing to add to turn {item.turn} · {clock(item.time)}</Line>
  return (
    <div className="flex flex-col gap-2 rounded-lg border bg-card px-4 py-3 shadow-card">
      <span className="text-muted-foreground text-xs">{who} on turn {item.turn} · {clock(item.time)}</span>
      {item.notes.map((n, i) => (
        <div key={i} className="flex gap-2.5 text-sm">
          <span className={cn("w-16 shrink-0 font-medium text-xs uppercase leading-5 tracking-wide", severityStyle[n.severity])}>{n.severity}</span>
          <p className="min-w-0 flex-1 whitespace-pre-wrap text-pretty">{n.text}</p>
        </div>
      ))}
      <span className="text-muted-foreground text-xs">
        {item.notes.some((n) => n.severity !== "nit") ? "Concerns and blockers went to the agent as a turn of their own; nits go with your next message." : "Nits go with your next message."}
      </span>
    </div>
  )
}

function UserMessage({ item, run }: { item: Extract<Item, { kind: "user" }>; run: string }) {
  if (item.advisor) {
    return (
      <div className="flex flex-col gap-1 border-l-2 pl-3 text-sm">
        <span className="text-muted-foreground text-xs">{item.owner ?? "Advisor"} to the agent · {clock(item.time)}</span>
        <p className="whitespace-pre-wrap text-pretty text-muted-foreground">{item.text}</p>
      </div>
    )
  }
  return (
    <div className="flex max-w-[84%] flex-col items-end gap-1.5 self-end">
      {item.images && item.images.length > 0 && (
        <div className="flex flex-wrap justify-end gap-1.5">
          {item.images.map((img) => (
            <a key={img.id} href={attachmentURL(run, img.id)} target="_blank" rel="noreferrer" title={img.name}>
              <img src={attachmentURL(run, img.id)} alt={img.name ?? "picture"} loading="lazy" className="h-16 w-24 rounded-sm border bg-muted object-cover" />
            </a>
          ))}
        </div>
      )}
      {item.text && (
        <div className="rounded-[20px_20px_6px_20px] bg-secondary px-4 py-2.5">
          <p className="whitespace-pre-wrap text-pretty text-md">{item.text}</p>
        </div>
      )}
      <span className="text-muted-foreground text-xs tnum">
        {[item.owner, clock(item.time), item.joined && "sent while the agent worked"].filter(Boolean).join(" · ")}
      </span>
    </div>
  )
}

function Line({ children, strong }: { children: React.ReactNode; strong?: boolean }) {
  return (
    <div className={cn("flex items-center justify-center gap-1.5 text-center text-xs tnum", strong ? "text-foreground" : "text-muted-foreground")}>
      {children}
    </div>
  )
}

function TurnLine({ item }: { item: Extract<Item, { kind: "turn" }> }) {
  const parts: string[] = []
  const t = item.ms !== undefined ? took(item.ms) : undefined
  switch (item.outcome) {
    case "done":
      parts.push(t ? `Done in ${t}` : "Done")
      break
    case "stopped":
      parts.push(t ? `Stopped after ${t}` : "Stopped")
      break
    case "ended":
      parts.push(`Ended: ${item.message}`)
      break
    case "failed":
      parts.push(item.message ?? "The turn failed")
  }
  if (item.outcome !== "failed") {
    if (item.tokens) parts.push(`${tokens(item.tokens)} tokens`)
    if (item.context !== undefined) parts.push(`${Math.round(item.context * 100)}% context`)
    if (item.cost && item.cost.amount > 0) parts.push(money(item.cost.amount, item.cost.currency))
  }
  return (
    <Line strong={item.outcome === "failed"}>
      {item.outcome === "failed" && <StateGlyph state="failed" size={12} />}
      {parts.join(" · ")}
    </Line>
  )
}

type Block =
  | { kind: "group"; key: string; items: GroupItem[] }
  | { kind: "item"; key: string; item: Item }

// blocks groups consecutive tool calls and answered requests into one card.
// The open request is not in the stream; it is docked above the composer.
function blocks(items: Item[], open?: string): Block[] {
  const out: Block[] = []
  // A question is also a tool call of its own; the question says more.
  const asked = new Set(items.flatMap((it) => (it.kind === "question" && it.request.toolId ? [it.request.toolId] : [])))
  for (const it of items) {
    if ((it.kind === "permission" || it.kind === "question") && it.key === open) continue
    if (it.kind === "tool" && asked.has(it.tool.id)) continue
    if (it.kind === "tool" || it.kind === "permission" || it.kind === "question") {
      const last = out[out.length - 1]
      if (last?.kind === "group") last.items.push(it)
      else out.push({ kind: "group", key: it.key, items: [it] })
    } else {
      out.push({ kind: "item", key: it.key, item: it })
    }
  }
  return out
}

function ChatItem({ item, run, animating }: { item: Item; run: string; animating: boolean }) {
  switch (item.kind) {
    case "user":
      return <UserMessage item={item} run={run} />
    case "assistant":
      return (
        <div className="prose-agent">
          <MessageResponse isAnimating={animating}>{item.text}</MessageResponse>
        </div>
      )
    case "thought":
      return <Thought item={item} />
    case "plan":
      return <Plan entries={item.entries} />
    case "advice":
      return <Advice item={item} />
    case "notice":
      return <Line strong={item.tone !== "info"}>{item.text} · {clock(item.time)}</Line>
    case "turn":
      return <TurnLine item={item} />
    default:
      return null
  }
}

export function Chat({ run, view, openKey, footer, width = "max-w-165" }: { run: string; view: RunView; openKey?: string; footer?: React.ReactNode; width?: string }) {
  const working = view.openTurns.length > 0 && !openKey
  const list = blocks(view.items, openKey)
  return (
    <Conversation className="min-h-0 w-full flex-1">
      <ConversationContent className={cn("mx-auto flex w-full flex-col gap-5 px-6 pt-1 pb-5", width)}>
        {list.length === 0 ? (
          <Empty title="Nothing here yet">The conversation appears here as it happens.</Empty>
        ) : (
          list.map((b, i) => (
            <div key={b.key} className="flex animate-enter flex-col">
              {b.kind === "group" ? (
                <ToolGroup items={b.items} />
              ) : (
                <ChatItem item={b.item} run={run} animating={i === list.length - 1 && view.openTurns.length > 0} />
              )}
            </div>
          ))
        )}
        {working && (
          <div className="flex animate-enter items-center gap-2 text-muted-foreground text-sm">
            <StateGlyph state="running" size={14} label={false} />
            Working
          </div>
        )}
        {footer}
      </ConversationContent>
      <ConversationScrollButton />
    </Conversation>
  )
}
