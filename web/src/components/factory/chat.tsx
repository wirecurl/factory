import { CheckCircle2Icon, CircleIcon, ListTodoIcon, LoaderCircleIcon } from "lucide-react"

import { Conversation, ConversationContent, ConversationEmptyState, ConversationScrollButton } from "@/components/ai-elements/conversation"
import { Message, MessageContent, MessageResponse } from "@/components/ai-elements/message"
import { Reasoning, ReasoningContent, ReasoningTrigger } from "@/components/ai-elements/reasoning"
import { Shimmer } from "@/components/ai-elements/shimmer"
import { attachmentURL } from "@/lib/api"
import type { Item, PlanEntry, RunView } from "@/lib/run-view"
import { cn } from "@/lib/utils"

import { clock } from "./format"
import { PermissionRequest, QuestionRequest } from "./requests"
import { ToolCard } from "./tool-card"

function PlanCard({ entries }: { entries: PlanEntry[] }) {
  const done = entries.filter((e) => e.status === "completed").length
  return (
    <div className="rounded-lg border p-3">
      <div className="mb-2 flex items-center gap-2 font-medium text-sm">
        <ListTodoIcon className="size-4 text-muted-foreground" />
        Plan
        <span className="font-normal text-muted-foreground text-xs">
          {done} of {entries.length} done
        </span>
      </div>
      <ul className="space-y-1.5 text-sm">
        {entries.map((e, i) => (
          <li key={i} className="flex items-start gap-2">
            {e.status === "completed" ? (
              <CheckCircle2Icon className="mt-0.5 size-4 shrink-0 text-green-600" />
            ) : e.status === "in_progress" ? (
              <LoaderCircleIcon className="mt-0.5 size-4 shrink-0 animate-spin text-blue-600" />
            ) : (
              <CircleIcon className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
            )}
            <span className={cn(e.status === "completed" && "text-muted-foreground line-through")}>{e.content}</span>
          </li>
        ))}
      </ul>
    </div>
  )
}

function ChatItem({ item, run, owner, view, last }: { item: Item; run: string; owner: string; view: RunView; last: boolean }) {
  switch (item.kind) {
    case "user":
      return (
        <Message from="user">
          <MessageContent>
            {item.images && item.images.length > 0 && (
              <div className="flex flex-wrap justify-end gap-2">
                {item.images.map((img) => (
                  <a key={img.id} href={attachmentURL(run, img.id)} target="_blank" rel="noreferrer" title={img.name}>
                    <img
                      src={attachmentURL(run, img.id)}
                      alt={img.name ?? "picture"}
                      loading="lazy"
                      className="max-h-48 max-w-64 rounded-md border object-contain"
                    />
                  </a>
                ))}
              </div>
            )}
            {item.text && <div className="whitespace-pre-wrap">{item.text}</div>}
          </MessageContent>
          <div className="ml-auto text-muted-foreground text-xs">
            {item.owner && `${item.owner} · `}
            {clock(item.time)}
            {item.joined && " · sent while the agent was working"}
          </div>
        </Message>
      )
    case "assistant":
      return (
        <Message from="assistant">
          <MessageContent>
            <MessageResponse isAnimating={last && view.openTurns.length > 0}>{item.text}</MessageResponse>
          </MessageContent>
        </Message>
      )
    case "thought":
      return (
        <Reasoning isStreaming={!item.done} defaultOpen={false} className="mb-0">
          <ReasoningTrigger />
          <ReasoningContent>{item.text}</ReasoningContent>
        </Reasoning>
      )
    case "tool":
      return <ToolCard tool={item.tool} />
    case "plan":
      return <PlanCard entries={item.entries} />
    case "permission":
      return <PermissionRequest run={run} owner={owner} request={item.request} resolved={item.resolved} live={view.awake} />
    case "question":
      return <QuestionRequest run={run} owner={owner} request={item.request} resolved={item.resolved} live={view.awake} />
    case "notice":
      return (
        <div
          className={cn(
            "text-center text-xs",
            item.tone === "error" ? "text-destructive" : item.tone === "warn" ? "text-amber-700 dark:text-amber-400" : "text-muted-foreground",
          )}
        >
          {item.text} · {clock(item.time)}
        </div>
      )
  }
}

export function Chat({ run, owner, view }: { run: string; owner: string; view: RunView }) {
  const working = view.openTurns.length > 0 && view.openRequests.length === 0
  return (
    <Conversation className="min-h-0">
      <ConversationContent className="mx-auto w-full max-w-3xl gap-5 px-4 py-6">
        {view.items.length === 0 ? (
          <ConversationEmptyState title="Nothing here yet" description="The run's conversation appears here as it happens." />
        ) : (
          view.items.map((item, i) => (
            <ChatItem key={item.key} item={item} run={run} owner={owner} view={view} last={i === view.items.length - 1} />
          ))
        )}
        {working && <Shimmer className="text-sm">Working…</Shimmer>}
      </ConversationContent>
      <ConversationScrollButton />
    </Conversation>
  )
}
