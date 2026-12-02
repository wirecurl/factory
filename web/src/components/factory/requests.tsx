import { useEffect, useRef, useState } from "react"
import { toast } from "sonner"
import { Link } from "wouter"

import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Input } from "@/components/ui/input"
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group"
import { Switch } from "@/components/ui/switch"
import { api, type Answer, type JSONSchema, type PermissionOption } from "@/lib/api"
import type { Item, RunView } from "@/lib/run-view"
import { cn } from "@/lib/utils"

import { Kbd } from "./bits"
import { age, clock, relPath } from "./format"
import { StateGlyph } from "./glyph"

export type RequestItem = Extract<Item, { kind: "permission" | "question" }>

// openRequest is the request the run waits on, if any.
export function openRequest(view: RunView): RequestItem | undefined {
  if (!view.awake) return undefined
  for (let i = view.items.length - 1; i >= 0; i--) {
    const it = view.items[i]
    if ((it.kind === "permission" || it.kind === "question") && !it.resolved && view.openRequests.includes(it.request.id)) return it
  }
  return undefined
}

// Answers have human labels by kind; the agent's own wording is the tooltip.
const answerLabels: Record<string, string> = {
  allow_once: "Allow once",
  allow_always: "Always allow",
  reject_once: "Deny",
  reject_always: "Always deny",
}

function answerLabel(o: PermissionOption) {
  return answerLabels[o.kind] ?? o.name
}

// describe turns a request into a question the user can answer: a
// headline in plain words, one muted line, and the command if there is one.
export function describe(item: RequestItem): { headline: string; detail?: string; command?: string } {
  if (item.kind === "question") {
    const q = single(item)
    if (q?.schema.description) return { headline: q.schema.description, detail: q.schema.title }
    return { headline: item.request.message || "The agent has a question" }
  }
  const tool = item.request.tool
  const input = (tool.input ?? {}) as Record<string, unknown>
  const command = typeof input.command === "string" ? input.command : undefined
  const description = typeof input.description === "string" ? input.description : undefined
  if (command) {
    return { headline: description ? `${description}?` : "Run this command?", command }
  }
  const path = tool.diffs?.[0]?.path ?? (typeof input.file_path === "string" ? input.file_path : undefined)
  return {
    headline: `${tool.title || tool.kind || "Use a tool"}?`,
    detail: path ? relPath(path) : undefined,
  }
}

// single is the one choice a question asks for, if it asks for just one.
function single(item: Extract<RequestItem, { kind: "question" }>) {
  const props = Object.entries(item.request.schema?.properties ?? {})
  const choices = props.filter(([, s]) => s.oneOf || s.enum)
  const rest = props.filter(([k, s]) => !(s.oneOf || s.enum) && !k.endsWith("_custom"))
  if (choices.length !== 1 || rest.length > 0) return undefined
  const [name, schema] = choices[0]
  const options = schema.oneOf ?? schema.enum!.map((e) => ({ const: e, title: e, description: undefined }))
  return { name, schema, options }
}

// resolvedText is the one line an answered request collapses to.
export function resolvedText(item: RequestItem): string {
  const r = item.resolved
  if (!r) return "Not answered; the sandbox ended"
  const when = item.resolvedAt ? clock(item.resolvedAt) : ""
  let what: string
  switch (r.outcome) {
    case "answered": {
      const a = r.answer
      if (item.kind === "permission") {
        const o = item.request.options.find((o) => o.id === a?.optionId)
        what = o ? ({ allow_once: "Allowed once", allow_always: "Always allowed", reject_once: "Denied", reject_always: "Always denied" }[o.kind] ?? o.name) : "Answered"
      } else {
        what = a?.action === "accept" ? "Answered" : a?.action === "decline" ? "Declined" : "Dismissed"
      }
      break
    }
    case "cancelled":
      what = "Cancelled with the turn"
      break
    default:
      what = "No longer needed"
  }
  return [what, r.by, when].filter(Boolean).join(" · ")
}

function useAnswer(run: string, owner: string, request: string) {
  const [busy, setBusy] = useState(false)
  const send = async (a: Answer) => {
    setBusy(true)
    try {
      await api.answer(run, request, { ...a, by: owner || undefined })
    } catch (e: any) {
      toast.error(e.message)
      setBusy(false)
    }
  }
  return { busy, send }
}

const order = ["allow_once", "allow_always", "reject_always", "reject_once"]

function PermissionButtons({ run, owner, item, size, enterKey }: {
  run: string
  owner: string
  item: Extract<RequestItem, { kind: "permission" }>
  size: "default" | "lg"
  enterKey?: boolean
}) {
  const { busy, send } = useAnswer(run, owner, item.request.id)
  const options = item.request.options.slice().sort((a, b) => order.indexOf(a.kind) - order.indexOf(b.kind))
  const primary = options.find((o) => o.kind === "allow_once") ?? options.find((o) => o.kind.startsWith("allow"))
  const ref = useRef(primary)
  ref.current = primary

  // Enter answers with the primary option while nothing else has focus.
  useEffect(() => {
    if (!enterKey) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Enter" || e.shiftKey || e.metaKey || e.ctrlKey || e.altKey) return
      const el = document.activeElement
      if (el && el !== document.body && !(el as HTMLElement).closest?.("[data-request-dock]")) return
      if (el && /^(TEXTAREA|INPUT|BUTTON|A|SELECT)$/.test(el.tagName)) return
      if (ref.current && !busy) {
        e.preventDefault()
        send({ optionId: ref.current.id })
      }
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  }, [enterKey, busy])

  return (
    <div className="flex flex-wrap items-center gap-2">
      {options.map((o) => {
        const allow = o.kind.startsWith("allow")
        const isPrimary = o === primary
        return (
          <Button
            key={o.id}
            size={size}
            disabled={busy}
            title={o.name}
            variant={isPrimary ? "default" : allow ? "secondary" : "ghost"}
            className={cn(!allow && "ml-auto")}
            onClick={() => send({ optionId: o.id })}
          >
            {answerLabel(o)}
            {isPrimary && enterKey && <Kbd>↵</Kbd>}
          </Button>
        )
      })}
    </div>
  )
}

type Values = Record<string, unknown>

function Field({ name, schema, value, onChange }: { name: string; schema: JSONSchema; value: unknown; onChange: (v: unknown) => void }) {
  const id = `q-${name}`
  const title = schema.title ?? name
  const choices = schema.oneOf ?? schema.enum?.map((e) => ({ const: e, title: e, description: undefined }))
  const legend = (
    <>
      <legend className="mb-1 font-medium">{title}</legend>
      {schema.description && <p className="mb-1 text-muted-foreground text-sm">{schema.description}</p>}
    </>
  )
  if (schema.type === "array" && schema.items?.anyOf) {
    const picked = (value as string[] | undefined) ?? []
    return (
      <fieldset className="flex flex-col gap-2">
        {legend}
        {schema.items.anyOf.map((c) => (
          <label key={c.const} className="flex items-start gap-2.5">
            <Checkbox className="mt-0.5" checked={picked.includes(c.const)}
              onCheckedChange={(on) => onChange(on ? [...picked, c.const] : picked.filter((p) => p !== c.const))} />
            <span>
              {c.title ?? c.const}
              {c.description && <span className="block text-muted-foreground text-sm">{c.description}</span>}
            </span>
          </label>
        ))}
      </fieldset>
    )
  }
  if (choices) {
    return (
      <fieldset className="flex flex-col gap-2">
        {legend}
        <RadioGroup value={(value as string) ?? ""} onValueChange={onChange}>
          {choices.map((c) => (
            <label key={c.const} className="flex items-start gap-2.5">
              <RadioGroupItem className="mt-0.5" value={c.const} />
              <span>
                {c.title ?? c.const}
                {c.description && <span className="block text-muted-foreground text-sm">{c.description}</span>}
              </span>
            </label>
          ))}
        </RadioGroup>
      </fieldset>
    )
  }
  if (schema.type === "boolean") {
    return (
      <label className="flex items-center gap-2.5">
        <Switch checked={!!value} onCheckedChange={onChange} />
        {title}
      </label>
    )
  }
  const numeric = schema.type === "number" || schema.type === "integer"
  return (
    <div className="flex flex-col gap-1.5">
      <label htmlFor={id} className="font-medium">{title}</label>
      {schema.description && <p className="text-muted-foreground text-sm">{schema.description}</p>}
      <Input id={id} type={numeric ? "number" : "text"} value={(value as string) ?? ""}
        onChange={(e) => onChange(numeric ? (e.target.value === "" ? undefined : Number(e.target.value)) : e.target.value)} />
    </div>
  )
}

function QuestionForm({ run, owner, item }: { run: string; owner: string; item: Extract<RequestItem, { kind: "question" }> }) {
  const [values, setValues] = useState<Values>({})
  const { busy, send } = useAnswer(run, owner, item.request.id)
  const props = item.request.schema?.properties ?? {}
  const content = () =>
    Object.fromEntries(Object.entries(values).filter(([, v]) => v !== undefined && v !== "" && !(Array.isArray(v) && v.length === 0)))
  return (
    <form className="flex flex-col gap-4" onSubmit={(e) => { e.preventDefault(); send({ action: "accept", content: content() }) }}>
      {Object.entries(props).map(([name, schema]) => (
        <Field key={name} name={name} schema={schema} value={values[name]} onChange={(v) => setValues((s) => ({ ...s, [name]: v }))} />
      ))}
      <div className="flex flex-wrap items-center gap-2">
        <Button size="lg" type="submit" disabled={busy}>Answer</Button>
        <Button size="lg" type="button" variant="ghost" className="ml-auto" disabled={busy} onClick={() => send({ action: "decline" })}>Decline</Button>
      </div>
    </form>
  )
}

function QuickChoices({ run, owner, item }: { run: string; owner: string; item: Extract<RequestItem, { kind: "question" }> }) {
  const q = single(item)
  const { busy, send } = useAnswer(run, owner, item.request.id)
  return (
    <div className="flex flex-wrap gap-1.5">
      {q?.options.map((o) => (
        <Button key={o.const} variant="secondary" disabled={busy} title={o.description} onClick={() => send({ action: "accept", content: { [q.name]: o.const } })}>
          {o.title ?? o.const}
        </Button>
      ))}
      <Button asChild variant="ghost">
        <Link href={`/runs/${run}`}>Reply</Link>
      </Button>
    </div>
  )
}

function CommandLine({ command }: { command: string }) {
  return <div className="mono truncate rounded-sm bg-code px-3 py-2.25" title={command}>{command}</div>
}

// RequestCard is a blocked run on Home: where it comes from, the question
// in plain words, and the answers.
export function RequestCard({ run, title, owner, item }: { run: string; title: string; owner: string; item: RequestItem }) {
  const d = describe(item)
  return (
    <article className="flex animate-enter flex-col gap-3 rounded-box bg-card p-4">
      <Link href={`/runs/${run}`} className="flex min-w-0 items-center gap-2 text-muted-foreground text-sm hover:text-foreground">
        <StateGlyph state="waiting" />
        <span className="truncate">{title} · {age(item.time) === "now" ? "just now" : `${age(item.time)} ago`}</span>
      </Link>
      <h3 className="text-pretty font-semibold text-md">{d.headline}</h3>
      {d.command ? <CommandLine command={d.command} /> : d.detail && <p className="text-pretty text-muted-foreground text-sm">{d.detail}</p>}
      <div className="mt-auto">
        {item.kind === "permission" ? (
          <PermissionButtons run={run} owner={owner} item={item} size="default" />
        ) : (
          <QuickChoices run={run} owner={owner} item={item} />
        )}
      </div>
    </article>
  )
}

// RequestDock sits directly above the composer while the run waits.
export function RequestDock({ run, owner, item }: { run: string; owner: string; item: RequestItem }) {
  const d = describe(item)
  return (
    <div role="alert" data-request-dock className="animate-rise rounded-box bg-card">
      <div className="flex min-w-0 items-center gap-2.5 px-4 pt-3.5 text-sm">
        <span className="inline-flex h-6 shrink-0 items-center rounded-full bg-foreground px-2.5 font-medium text-[12px] text-background">Needs you</span>
        <span className="min-w-0 flex-1 truncate font-semibold">{item.kind === "permission" ? (d.command ? "Permission to run a command" : "Permission") : "Question"}</span>
        <span className="shrink-0 text-dim text-xs tnum">waiting {age(item.time)}</span>
      </div>
      <div className="flex flex-col gap-3 px-4 pt-2 pb-4">
        <div className="flex flex-col gap-1">
          <h2 className="text-pretty font-semibold text-[16px] leading-6">{d.headline}</h2>
          {d.detail && <p className="text-muted-foreground text-sm">{d.detail}</p>}
        </div>
        {d.command && <CommandLine command={d.command} />}
        {item.kind === "permission" ? (
          <PermissionButtons run={run} owner={owner} item={item} size="lg" enterKey />
        ) : (
          <QuestionForm run={run} owner={owner} item={item} />
        )}
      </div>
    </div>
  )
}
