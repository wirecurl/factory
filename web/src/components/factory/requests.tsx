import { useState } from "react"
import { toast } from "sonner"
import { CheckIcon, MessageCircleQuestionIcon, ShieldQuestionIcon, XIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group"
import { Switch } from "@/components/ui/switch"
import { api, type Answer, type JSONSchema, type Permission, type Question, type Resolved } from "@/lib/api"
import { cn } from "@/lib/utils"

import { CodeBlock } from "@/components/ai-elements/code-block"
import type { Tool } from "@/lib/api"

// The tool card above already shows the change in full; the request names
// what the agent wants to do.
function PermissionSubject({ tool }: { tool: Tool }) {
  const input = (tool.input ?? {}) as Record<string, unknown>
  const command = typeof input.command === "string" ? input.command : undefined
  return (
    <div className="space-y-2 text-sm">
      <div>{tool.title || tool.kind || "Use a tool"}</div>
      {command && command !== tool.title && <CodeBlock code={command} language="bash" />}
    </div>
  )
}

function Outcome({ resolved, labels }: { resolved: Resolved; labels?: Record<string, string> }) {
  let text: string
  switch (resolved.outcome) {
    case "answered": {
      const a = resolved.answer
      const what = a?.optionId ? (labels?.[a.optionId] ?? a.optionId) : a?.action === "accept" ? "Answered" : a?.action === "decline" ? "Declined" : "Dismissed"
      text = resolved.by ? `${what} · ${resolved.by}` : what
      break
    }
    case "cancelled":
      text = "Cancelled with the turn"
      break
    default:
      text = "No longer needed"
  }
  return <div className="text-muted-foreground text-xs">{text}</div>
}

function Frame({ open, icon, title, children }: { open: boolean; icon: React.ReactNode; title: string; children: React.ReactNode }) {
  return (
    <div
      className={cn(
        "space-y-3 rounded-lg border p-3",
        open ? "border-amber-300 bg-amber-50/60 dark:border-amber-800 dark:bg-amber-950/30" : "opacity-80",
      )}
    >
      <div className="flex items-center gap-2 font-medium text-sm">
        {icon}
        {title}
      </div>
      {children}
    </div>
  )
}

export function PermissionRequest({ run, owner, request, resolved, live }: {
  run: string
  owner: string
  request: Permission
  resolved?: Resolved
  live: boolean
}) {
  const [busy, setBusy] = useState(false)
  const open = !resolved && live
  const answer = async (optionId: string) => {
    setBusy(true)
    try {
      await api.answer(run, request.id, { optionId, by: owner || undefined })
    } catch (e: any) {
      toast.error(e.message)
      setBusy(false)
    }
  }
  const labels = Object.fromEntries(request.options.map((o) => [o.id, o.name]))
  return (
    <Frame open={open} icon={<ShieldQuestionIcon className="size-4 text-amber-600" />} title="The agent asks for permission">
      <PermissionSubject tool={request.tool} />
      {open ? (
        <div className="flex flex-wrap gap-2">
          {request.options.map((o) => {
            const allow = o.kind.startsWith("allow")
            return (
              <Button key={o.id} size="sm" disabled={busy} variant={allow ? (o.kind === "allow_once" ? "default" : "outline") : "outline"}
                className={cn(!allow && "text-destructive")} onClick={() => answer(o.id)}>
                {allow ? <CheckIcon /> : <XIcon />}
                {o.name}
              </Button>
            )
          })}
        </div>
      ) : resolved ? (
        <Outcome resolved={resolved} labels={labels} />
      ) : (
        <div className="text-muted-foreground text-xs">Not answered; the sandbox ended</div>
      )}
    </Frame>
  )
}

type Values = Record<string, unknown>

function Field({ name, schema, value, onChange }: { name: string; schema: JSONSchema; value: unknown; onChange: (v: unknown) => void }) {
  const id = `q-${name}`
  const title = schema.title ?? name
  const choices = schema.oneOf ?? schema.enum?.map((e) => ({ const: e, title: e, description: undefined }))
  if (schema.type === "array" && schema.items?.anyOf) {
    const picked = (value as string[] | undefined) ?? []
    return (
      <fieldset className="space-y-2">
        <legend className="mb-1 font-medium text-sm">{title}</legend>
        {schema.description && <p className="text-muted-foreground text-xs">{schema.description}</p>}
        {schema.items.anyOf.map((c) => (
          <label key={c.const} className="flex items-start gap-2 text-sm">
            <Checkbox className="mt-0.5" checked={picked.includes(c.const)}
              onCheckedChange={(on) => onChange(on ? [...picked, c.const] : picked.filter((p) => p !== c.const))} />
            <span>
              {c.title ?? c.const}
              {c.description && <span className="block text-muted-foreground text-xs">{c.description}</span>}
            </span>
          </label>
        ))}
      </fieldset>
    )
  }
  if (choices) {
    return (
      <fieldset className="space-y-2">
        <legend className="mb-1 font-medium text-sm">{title}</legend>
        {schema.description && <p className="text-muted-foreground text-xs">{schema.description}</p>}
        <RadioGroup value={(value as string) ?? ""} onValueChange={onChange}>
          {choices.map((c) => (
            <label key={c.const} className="flex items-start gap-2 text-sm">
              <RadioGroupItem className="mt-0.5" value={c.const} />
              <span>
                {c.title ?? c.const}
                {c.description && <span className="block text-muted-foreground text-xs">{c.description}</span>}
              </span>
            </label>
          ))}
        </RadioGroup>
      </fieldset>
    )
  }
  if (schema.type === "boolean") {
    return (
      <label className="flex items-center gap-2 text-sm">
        <Switch checked={!!value} onCheckedChange={onChange} />
        {title}
      </label>
    )
  }
  const numeric = schema.type === "number" || schema.type === "integer"
  return (
    <div className="space-y-1">
      <Label htmlFor={id}>{title}</Label>
      {schema.description && <p className="text-muted-foreground text-xs">{schema.description}</p>}
      <Input id={id} type={numeric ? "number" : "text"} value={(value as string) ?? ""}
        onChange={(e) => onChange(numeric ? (e.target.value === "" ? undefined : Number(e.target.value)) : e.target.value)} />
    </div>
  )
}

export function QuestionRequest({ run, owner, request, resolved, live }: {
  run: string
  owner: string
  request: Question
  resolved?: Resolved
  live: boolean
}) {
  const [values, setValues] = useState<Values>({})
  const [busy, setBusy] = useState(false)
  const open = !resolved && live
  const props = request.schema?.properties ?? {}
  const send = async (a: Answer) => {
    setBusy(true)
    try {
      await api.answer(run, request.id, { ...a, by: owner || undefined })
    } catch (e: any) {
      toast.error(e.message)
      setBusy(false)
    }
  }
  const content = () => Object.fromEntries(Object.entries(values).filter(([, v]) => v !== undefined && v !== "" && !(Array.isArray(v) && v.length === 0)))
  return (
    <Frame open={open} icon={<MessageCircleQuestionIcon className="size-4 text-amber-600" />} title={request.message || "The agent has a question"}>
      {open ? (
        <form className="space-y-4" onSubmit={(e) => { e.preventDefault(); send({ action: "accept", content: content() }) }}>
          {Object.entries(props).map(([name, schema]) => (
            <Field key={name} name={name} schema={schema} value={values[name]} onChange={(v) => setValues((s) => ({ ...s, [name]: v }))} />
          ))}
          <div className="flex gap-2">
            <Button size="sm" type="submit" disabled={busy}>Answer</Button>
            <Button size="sm" type="button" variant="outline" disabled={busy} onClick={() => send({ action: "decline" })}>Decline</Button>
          </div>
        </form>
      ) : resolved ? (
        <>
          {resolved.answer?.content && Object.keys(resolved.answer.content).length > 0 && (
            <dl className="space-y-1 text-sm">
              {Object.entries(resolved.answer.content).map(([k, v]) => (
                <div key={k} className="flex gap-2">
                  <dt className="text-muted-foreground">{props[k]?.title ?? k}:</dt>
                  <dd>{Array.isArray(v) ? v.join(", ") : String(v)}</dd>
                </div>
              ))}
            </dl>
          )}
          <Outcome resolved={resolved} />
        </>
      ) : (
        <div className="text-muted-foreground text-xs">Not answered; the sandbox ended</div>
      )}
    </Frame>
  )
}
