import { useMemo, useState } from "react"
import { SquareIcon } from "lucide-react"

import {
  PromptInput,
  PromptInputBody,
  PromptInputButton,
  PromptInputFooter,
  PromptInputProvider,
  PromptInputSelect,
  PromptInputSelectContent,
  PromptInputSelectItem,
  PromptInputSelectTrigger,
  PromptInputSelectValue,
  PromptInputSubmit,
  PromptInputTextarea,
  PromptInputTools,
  usePromptInputController,
} from "@/components/ai-elements/prompt-input"
import type { AgentCommand, ConfigOption } from "@/lib/api"
import { cn } from "@/lib/utils"

const order = ["model", "thought_level", "mode"]

function rank(o: ConfigOption) {
  const i = order.indexOf(o.category ?? "")
  return i < 0 ? order.length : i
}

export interface ComposerProps {
  options: ConfigOption[]
  commands: AgentCommand[]
  busy?: boolean
  disabled?: boolean
  placeholder?: string
  autoFocus?: boolean
  onSubmit: (text: string) => Promise<unknown>
  onStop?: () => void
  onConfig: (id: string, value: string) => void
}

export function Composer(props: ComposerProps) {
  return (
    <PromptInputProvider>
      <ComposerInner {...props} />
    </PromptInputProvider>
  )
}

function ComposerInner({ options, commands, busy, disabled, placeholder, autoFocus, onSubmit, onStop, onConfig }: ComposerProps) {
  const { textInput } = usePromptInputController()
  const [sending, setSending] = useState(false)
  const [pick, setPick] = useState(0)
  const text = textInput.value

  // Slash commands are offered while the first word is being typed.
  const slash = /^\/(\S*)$/.exec(text)
  const matches = useMemo(() => {
    if (!slash) return []
    const q = slash[1].toLowerCase()
    return commands.filter((c) => c.name.toLowerCase().includes(q)).slice(0, 8)
  }, [slash?.[1], commands])
  const choose = (c: AgentCommand) => {
    textInput.setInput(`/${c.name} `)
    setPick(0)
  }

  const selects = options.filter((o) => o.type === "select" && (o.options?.length ?? 0) > 0).sort((a, b) => rank(a) - rank(b))

  return (
    <div className="relative">
      {matches.length > 0 && (
        <div className="absolute inset-x-0 bottom-full z-20 mb-2 overflow-hidden rounded-lg border bg-popover shadow-md">
          {matches.map((c, i) => (
            <button
              key={c.name}
              type="button"
              onMouseDown={(e) => {
                e.preventDefault()
                choose(c)
              }}
              className={cn("flex w-full items-baseline gap-3 px-3 py-2 text-left text-sm", i === pick % matches.length && "bg-accent")}
            >
              <span className="font-mono">/{c.name}</span>
              {c.description && <span className="truncate text-muted-foreground text-xs">{c.description}</span>}
            </button>
          ))}
        </div>
      )}
      <PromptInput
        onSubmit={async ({ text }) => {
          const t = text.trim()
          if (!t || sending) return
          setSending(true)
          try {
            await onSubmit(t)
            textInput.clear()
          } finally {
            setSending(false)
          }
        }}
      >
        <PromptInputBody>
          <PromptInputTextarea
            autoFocus={autoFocus}
            disabled={disabled}
            placeholder={placeholder ?? (busy ? "Send a message; the agent takes it into its current work" : "Message the agent, or / for commands")}
            onKeyDown={(e) => {
              if (matches.length === 0) return
              if (e.key === "ArrowDown" || e.key === "ArrowUp") {
                e.preventDefault()
                setPick((p) => (p + (e.key === "ArrowDown" ? 1 : matches.length - 1)) % matches.length)
              } else if (e.key === "Tab" || (e.key === "Enter" && !e.shiftKey)) {
                e.preventDefault()
                choose(matches[pick % matches.length])
              } else if (e.key === "Escape") {
                textInput.setInput(text + " ")
              }
            }}
          />
        </PromptInputBody>
        <PromptInputFooter>
          <PromptInputTools className="flex-wrap">
            {selects.map((o) => (
              <PromptInputSelect key={o.id} value={o.currentValue} onValueChange={(v) => onConfig(o.id, v)}>
                <PromptInputSelectTrigger className="h-8 text-xs" title={o.description ?? o.name}>
                  {o.category !== "model" && <span className="text-muted-foreground">{o.name}</span>}
                  <PromptInputSelectValue />
                </PromptInputSelectTrigger>
                <PromptInputSelectContent>
                  {o.options!.map((c) => (
                    <PromptInputSelectItem key={c.value} value={c.value} title={c.description}>
                      {c.name}
                    </PromptInputSelectItem>
                  ))}
                </PromptInputSelectContent>
              </PromptInputSelect>
            ))}
          </PromptInputTools>
          <div className="flex items-center gap-1">
            {busy && onStop && (
              <PromptInputButton tooltip="Stop the agent" variant="outline" onClick={onStop}>
                <SquareIcon className="size-4" />
              </PromptInputButton>
            )}
            <PromptInputSubmit status={sending ? "submitted" : "ready"} disabled={disabled || !text.trim()} />
          </div>
        </PromptInputFooter>
      </PromptInput>
    </div>
  )
}
