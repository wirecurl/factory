// "Needs you" on the overview: every run that waits for an answer, as a card
// that can be answered where it is. The card says what kind of request it
// is, which run asks and since when, the question in plain words, and the
// answers. Text stays on the answers: the word is the decision.

import { useState, type ReactNode } from "react"
import { toast } from "sonner"
import { Link } from "wouter"
import { ArrowRightIcon, ArrowUpIcon, CircleAlertIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { useOwner, useRunView } from "@/hooks/use-run"
import { api, type Answer, type Run } from "@/lib/api"
import { waitingHint } from "@/lib/overview"
import { since } from "@/lib/since"
import { cn } from "@/lib/utils"

import { IconButton } from "./bits"
import { runTitle } from "./format"
import { describe, openRequest, type RequestItem } from "./requests"

// Each card follows its run's events over a connection of its own, and a
// browser keeps only a few open to one server; the rest are a click away.
const shown = 6

// NeedsYou shows the runs that wait for the user as cards; titled, under a
// heading of its own, else on a page that is named so already.
export function NeedsYou({ runs, titled = true }: { runs: Run[]; titled?: boolean }) {
  if (runs.length === 0) return null
  return (
    <section aria-labelledby={titled ? "needs-you" : undefined} aria-label={titled ? undefined : "Needs you"} className="flex animate-enter flex-col gap-3">
      {titled && <div className="flex min-w-0 items-center gap-2.5">
        <h2 id="needs-you" className="flex shrink-0 items-center gap-2 font-semibold text-[15px]">
          <CircleAlertIcon aria-hidden className="size-4" />
          Needs you
        </h2>
        <span className="note truncate">{waitingHint(runs.length)}</span>
      </div>}
      <div className="grid grid-cols-[repeat(auto-fit,minmax(min(380px,100%),1fr))] gap-4">
        {runs.slice(0, shown).map((r) => <WaitingCard key={r.id} run={r} />)}
      </div>
      {runs.length > shown && (
        <Link href="/runs" className="note self-start hover:text-foreground">
          {runs.length - shown} more {runs.length - shown === 1 ? "waits" : "wait"} in the list of runs
        </Link>
      )}
    </section>
  )
}

const order = ["allow_once", "allow_always", "reject_always", "reject_once"]

const answerLabels: Record<string, string> = {
  allow_once: "Allow once",
  allow_always: "Always allow",
  reject_once: "Deny",
  reject_always: "Always deny",
}

// choices is what a question offers to pick from when it asks for one
// thing only; a question with more fields is answered on the run page.
function choices(item: Extract<RequestItem, { kind: "question" }>) {
  const props = Object.entries(item.request.schema?.properties ?? {})
  const picks = props.filter(([, s]) => s.oneOf || s.enum)
  const rest = props.filter(([k, s]) => !(s.oneOf || s.enum) && !k.endsWith("_custom"))
  if (picks.length !== 1 || rest.length > 0) return undefined
  const [name, schema] = picks[0]
  return { name, options: schema.oneOf ?? schema.enum!.map((e) => ({ const: e, title: e, description: undefined })) }
}

// A primary answer is the ink pill; the other answers are quiet but keep
// full ink, since they are decisions too.
const quiet = "text-foreground hover:bg-accent hover:text-foreground"

// WaitingCard follows a blocked run's events to show what it asks.
function WaitingCard({ run }: { run: Run }) {
  const { view } = useRunView(run.id)
  const [owner] = useOwner()
  const item = openRequest(view)
  const [busy, setBusy] = useState(false)
  // The request just answered: the run goes on before the list of runs says so.
  const [answered, setAnswered] = useState<string>()
  const [replying, setReplying] = useState(false)
  const [reply, setReply] = useState("")
  const href = `/runs/${run.id}`

  const answer = async (a: Answer) => {
    if (!item) return
    setBusy(true)
    try {
      await api.answer(run.id, item.request.id, { ...a, by: owner || undefined })
      setAnswered(item.request.id)
    } catch (e: any) {
      toast.error(e.message)
    } finally {
      setBusy(false)
    }
  }

  const send = async () => {
    const text = reply.trim()
    if (!text) return
    setBusy(true)
    try {
      await api.send(run.id, text, owner)
      setReply("")
      setReplying(false)
      toast.success("Sent to the run.")
    } catch (e: any) {
      toast.error(e.message)
    } finally {
      setBusy(false)
    }
  }

  // An answer sent stays sent until the run says the request is closed.
  const blocked = busy || (!!item && answered === item.request.id)
  const d = item && describe(item)
  const kind = item ? (item.kind === "permission" ? "Permission" : "Question") : "Needs you"
  const loading = view.lastSeq < 0

  let answers: ReactNode = null
  if (item?.kind === "permission") {
    const options = item.request.options.slice().sort((a, b) => order.indexOf(a.kind) - order.indexOf(b.kind))
    const primary = options.find((o) => o.kind === "allow_once") ?? options.find((o) => o.kind.startsWith("allow"))
    answers = options.map((o) => (
      <Button key={o.id} disabled={blocked} title={o.name} variant={o === primary ? "default" : "ghost"} className={cn(o !== primary && quiet)} onClick={() => answer({ optionId: o.id })}>
        {answerLabels[o.kind] ?? o.name}
      </Button>
    ))
  } else if (item?.kind === "question") {
    const q = choices(item)
    answers = q ? q.options.map((o, i) => (
      <Button key={o.const} disabled={blocked} title={o.description} variant={i === 0 ? "default" : "ghost"} className={cn(i > 0 && quiet)} onClick={() => answer({ action: "accept", content: { [q.name]: o.const } })}>
        {o.title ?? o.const}
      </Button>
    )) : (
      // A question with several fields needs the form of the run page.
      <Button asChild><Link href={href}>Answer in the run</Link></Button>
    )
  }

  return (
    <article className="flex min-w-0 flex-col gap-2.5 rounded-box bg-secondary p-4">
      <div className="flex min-w-0 items-center gap-2">
        <span className="inline-flex h-6 shrink-0 items-center rounded-full bg-foreground px-2.5 font-medium text-[12px] text-background">{kind}</span>
        <Link href={href} className="min-w-0 flex-1 truncate font-semibold underline-offset-3 hover:underline">{runTitle(run)}</Link>
        <span className="shrink-0 text-dim text-xs tnum">{since(item?.time ?? run.updated)}</span>
      </div>

      {d ? (
        <>
          <p className="text-pretty text-[15px] leading-normal">{d.headline}</p>
          {d.command ? (
            <p className="mono truncate text-muted-foreground" title={d.command}>{d.command}</p>
          ) : d.detail && (
            <p className="text-pretty text-[13px] text-muted-foreground leading-normal">{d.detail}</p>
          )}
        </>
      ) : (
        <p className="text-[15px] text-muted-foreground leading-normal">
          {loading ? "Loading what it asks…" : answered ? "Answered. The run goes on." : "Waits for your answer on the run page."}
        </p>
      )}

      {replying && (
        <form className="flex items-center gap-1.5" onSubmit={(e) => { e.preventDefault(); send() }}>
          <Input
            autoFocus
            aria-label={`Reply to ${runTitle(run)}`}
            placeholder="Tell the agent what to do instead"
            value={reply}
            disabled={busy}
            onChange={(e) => setReply(e.target.value)}
            onKeyDown={(e) => { if (e.key === "Escape") setReplying(false) }}
            className="h-8 bg-card"
          />
          <IconButton type="submit" label="Send" keys="↵" disabled={busy || !reply.trim()} className="rounded-full bg-primary text-primary-foreground hover:bg-primary hover:text-primary-foreground hover:opacity-88">
            <ArrowUpIcon />
          </IconButton>
        </form>
      )}

      <div className="mt-auto flex flex-wrap items-center gap-2 pt-0.5">
        {answers}
        {item && !replying && (
          <Button variant="ghost" className="hover:bg-accent" disabled={busy} onClick={() => setReplying(true)}>Reply…</Button>
        )}
        <Button asChild variant="ghost" className="ml-auto hover:bg-accent">
          <Link href={href}>Open run <ArrowRightIcon /></Link>
        </Button>
      </div>
    </article>
  )
}
