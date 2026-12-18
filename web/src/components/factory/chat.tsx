import { useEffect, useState } from "react"
import { CheckIcon, ChevronRightIcon, LoaderCircleIcon } from "lucide-react"
import { useStickToBottomContext } from "use-stick-to-bottom"

import { Conversation, ConversationContent, ConversationScrollButton } from "@/components/ai-elements/conversation"
import { signedInName } from "@/hooks/use-auth"
import { attachmentURL } from "@/lib/api"
import { fold, summarizeRoutine } from "@/lib/routine"
import type { Item, PlanEntry, RunView } from "@/lib/run-view"
import { cn } from "@/lib/utils"

import { Empty, Meter, Reveal } from "./bits"
import { AgentText, LinkedText, MessageText } from "./code-links"
import { clock, money, timeSpan, tokens, took } from "./format"
import { StateGlyph } from "./glyph"
import { AppRequest } from "./app-request"
import { ReachRequest } from "./reach-request"
import { Steps, type StepItem } from "./steps"

function Plan({ entries }: { entries: PlanEntry[] }) {
  const done = entries.filter((e) => e.status === "completed").length
  return (
    <div className="flex flex-col gap-1.5 rounded-box bg-card px-4 pt-3.5 pb-2.5">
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
                <CheckIcon strokeWidth={3} className="size-2.5 text-card" />
              </span>
            ) : e.status === "in_progress" ? (
              <LoaderCircleIcon className="size-4 shrink-0 animate-spin" />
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
  // A note of the second agent: outlined with a dashed line, so it reads
  // as a voice of its own beside the agent's.
  return (
    <div className="flex flex-col gap-2 rounded-box border border-dashed border-stroke px-4 py-3">
      <div className="flex items-baseline gap-2">
        <span className="flex-1 font-semibold text-[13px]">Reviewer note</span>
        <span className="text-dim text-xs">second agent · {who} · turn {item.turn}</span>
      </div>
      {item.notes.map((n, i) => (
        <div key={i} className="flex flex-col gap-0.5 text-sm">
          {n.severity !== "concern" && <span className={cn("font-medium text-[11px] uppercase tracking-wide", severityStyle[n.severity])}>{n.severity}</span>}
          <p className="min-w-0 whitespace-pre-wrap text-pretty text-muted-foreground">{n.text}</p>
        </div>
      ))}
      <span className="text-dim text-xs">
        {item.notes.some((n) => n.severity !== "nit") ? "Concerns and blockers went to the agent as a turn of their own; nits go with your next message." : "Nits go with your next message."}
      </span>
    </div>
  )
}

// UserMessage is what a person, or the advisor, told the agent: a raised
// bubble on the right, with who and when under the text.
function UserMessage({ item, run }: { item: Extract<Item, { kind: "user" }>; run: string }) {
  const me = !!item.owner && item.owner.toLowerCase() === signedInName.current.toLowerCase()
  const who = item.advisor ? `${item.owner ?? "Reviewer"} to the agent` : me ? "You" : item.owner
  return (
    <div className={cn("flex max-w-[88%] flex-col gap-1.5 self-end rounded-[18px] px-4 py-3", item.advisor ? "border border-dashed border-stroke" : "bg-secondary")}>
      {item.images && item.images.length > 0 && (
        <div className="flex flex-wrap gap-1.5">
          {item.images.map((img) => (
            <a key={img.id} href={attachmentURL(run, img.id)} target="_blank" rel="noreferrer" title={img.name}>
              <img src={attachmentURL(run, img.id)} alt={img.name ?? "picture"} loading="lazy" className="h-16 w-24 rounded-[10px] bg-muted object-cover" />
            </a>
          ))}
        </div>
      )}
      {item.text && <MessageText text={item.text} className={item.advisor ? "text-muted-foreground text-sm" : "text-md"} />}
      <span className="truncate text-dim text-xs tnum">
        {[who, clock(item.time), item.joined && "sent while the agent was working"].filter(Boolean).join(" · ")}
      </span>
    </div>
  )
}

// Line is a small note in the stream: a turn that ended, a sandbox that
// slept. Quiet text at the left edge; no line runs out of it.
const lineClass = "flex items-center gap-2.5 text-xs tnum"

function Line({ children, strong }: { children: React.ReactNode; strong?: boolean }) {
  return (
    <div className={cn(lineClass, strong ? "text-foreground" : "text-muted-foreground")}>
      <span className="flex min-w-0 items-center gap-1.5">{children}</span>
    </div>
  )
}

type Notice = Extract<Item, { kind: "notice" }>

function NoticeLine({ item }: { item: Notice }) {
  return <Line strong={item.tone !== "info"}><LinkedText text={item.text} /> · {clock(item.time)}</Line>
}

// Routine is a row of housekeeping notices as one line that opens: a
// sandbox that slept, woke and restarted its servers while nobody wrote.
function Routine({ items }: { items: Notice[] }) {
  const [open, setOpen] = useState(false)
  const sum = summarizeRoutine(items)
  return (
    <div className="flex flex-col">
      <button type="button" onClick={() => setOpen(!open)} aria-expanded={open} className={cn(lineClass, "cursor-pointer text-left text-muted-foreground transition-colors duration-(--duration-quick) hover:text-foreground")}>
        <span className="flex min-w-0 items-center gap-1.5">
          <ChevronRightIcon className={cn("size-3 shrink-0 transition-transform duration-(--duration-base)", open && "rotate-90")} />
          <span className="min-w-0 truncate">
            {sum.parts.map((p, i) => (
              <span key={i} className={cn(sum.warnings > 0 && i === sum.parts.length - 1 && "text-foreground")}>{i > 0 && " · "}{p}</span>
            ))}
            {" · "}{timeSpan(sum.from, sum.to)}
          </span>
        </span>
      </button>
      <Reveal open={open}>
        <div className="flex flex-col gap-2.5 pt-2.5 pl-4">
          {items.map((it) => <NoticeLine key={it.key} item={it} />)}
        </div>
      </Reveal>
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
      // What the server says when the sandbox stopped under a turn.
      parts.push(item.message === "context canceled" ? "Cut off before it finished" : (item.message ?? "The turn failed"))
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
  | { kind: "group"; key: string; items: StepItem[] }
  | { kind: "item"; key: string; item: Item }
  | { kind: "routine"; key: string; items: Notice[] }

type RoutineBlock = { kind: "item"; key: string; item: Notice } & { routine: Notice["routine"]; tone: Notice["tone"]; time: string }

// blocks groups what the agent does between two things it says: tool calls,
// thoughts and answered requests become one group of steps. The open
// request is not in the stream; it is docked above the composer.
// Housekeeping notices that follow each other become one line.
function blocks(items: Item[], open?: string): Block[] {
  type Raw = Exclude<Block, { kind: "routine" }> | RoutineBlock
  const out: Raw[] = []
  // A question is also a tool call of its own; the question says more.
  const asked = new Set(items.flatMap((it) => (it.kind === "question" && it.request.toolId ? [it.request.toolId] : [])))
  for (const it of items) {
    if ((it.kind === "permission" || it.kind === "question") && it.key === open) continue
    if (it.kind === "tool" && asked.has(it.tool.id)) continue
    if (it.kind === "tool" || it.kind === "thought" || it.kind === "permission" || it.kind === "question") {
      const last = out[out.length - 1]
      if (last?.kind === "group") last.items.push(it)
      else out.push({ kind: "group", key: it.key, items: [it] })
    } else if (it.kind === "notice" && it.routine) {
      out.push({ kind: "item", key: it.key, item: it, routine: it.routine, tone: it.tone, time: it.time })
    } else {
      out.push({ kind: "item", key: it.key, item: it })
    }
  }
  return fold(out, (b): b is RoutineBlock => "routine" in b).map((b) =>
    "row" in b ? { kind: "routine", key: b.row[0].key, items: b.row.map((r) => r.item) } : b,
  )
}

// AgentText is what the agent said, with the files, lines, commits, pull
// requests and ports it names as links.
function ChatItem({ item, run, owner, animating }: { item: Item; run: string; owner?: string; animating: boolean }) {
  switch (item.kind) {
    case "user":
      return <UserMessage item={item} run={run} />
    case "assistant":
      return (
        <div className="prose-agent">
          <AgentText text={item.text} animating={animating} />
        </div>
      )
    case "plan":
      return <Plan entries={item.entries} />
    case "advice":
      return <Advice item={item} />
    case "notice":
      return <NoticeLine item={item} />
    case "reach":
      return <ReachRequest item={item} run={run} owner={owner} />
    case "app":
      return <AppRequest item={item} run={run} />
    case "turn":
      return <TurnLine item={item} />
    default:
      return null
  }
}

// ScrollWatch tells how far the conversation is scrolled from its top, and
// how far it could be.
function ScrollWatch({ onScroll }: { onScroll: (top: number, room: number) => void }) {
  const { scrollRef } = useStickToBottomContext()
  useEffect(() => {
    const el = scrollRef.current
    if (!el) return
    const tell = () => onScroll(el.scrollTop, el.scrollHeight - el.clientHeight)
    tell()
    el.addEventListener("scroll", tell, { passive: true })
    return () => el.removeEventListener("scroll", tell)
  }, [scrollRef, onScroll])
  return null
}

export function Chat({ run, owner, view, openKey, width, onScroll }: {
  run: string
  owner?: string
  view: RunView
  openKey?: string
  width: string
  onScroll?: (top: number, room: number) => void
}) {
  const working = view.openTurns.length > 0 && !openKey
  const list = blocks(view.items, openKey)
  return (
    <Conversation className="min-h-0 w-full flex-1">
      <ConversationContent className={cn("mx-auto flex w-full flex-col gap-4 px-6 pt-5 pb-5 max-md:px-4 max-md:pt-3", width)}>
        {list.length === 0 ? (
          <Empty title="Nothing here yet">The conversation appears here as it happens.</Empty>
        ) : (
          list.map((b, i) => (
            <div key={b.key} data-keys={b.kind === "item" ? b.key : b.items.map((it) => it.key).join(" ")} className="flex animate-enter flex-col">
              {b.kind === "group" ? (
                <Steps items={b.items} live={i === list.length - 1 && view.openTurns.length > 0} />
              ) : b.kind === "routine" ? (
                <Routine items={b.items} />
              ) : (
                <ChatItem item={b.item} run={run} owner={owner} animating={i === list.length - 1 && view.openTurns.length > 0} />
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
      </ConversationContent>
      <ConversationScrollButton />
      {onScroll && <ScrollWatch onScroll={onScroll} />}
    </Conversation>
  )
}
