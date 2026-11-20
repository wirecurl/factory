import { useMemo, useState } from "react"
import { ImagePlusIcon, SquareIcon, XIcon } from "lucide-react"
import { toast } from "sonner"

import {
  PromptInput,
  PromptInputBody,
  PromptInputButton,
  PromptInputFooter,
  PromptInputHeader,
  PromptInputProvider,
  PromptInputSelect,
  PromptInputSelectContent,
  PromptInputSelectItem,
  PromptInputSelectTrigger,
  PromptInputSelectValue,
  PromptInputSubmit,
  PromptInputTextarea,
  PromptInputTools,
  usePromptInputAttachments,
  usePromptInputController,
} from "@/components/ai-elements/prompt-input"
import type { AgentCommand, ConfigOption, ImageUpload } from "@/lib/api"
import { prepareImage } from "@/lib/images"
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
  onSubmit: (text: string, images: ImageUpload[]) => Promise<unknown>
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

// Pictures waiting to be sent, above the text.
function AttachedPictures() {
  const { files, remove } = usePromptInputAttachments()
  if (files.length === 0) return null
  return (
    <PromptInputHeader className="gap-2 px-3 pt-3">
      {files.map((f) => (
        <div key={f.id} className="group relative">
          <img src={f.url} alt={f.filename ?? "picture"} className="size-16 rounded-md border object-cover" />
          <button
            type="button"
            aria-label={`Remove ${f.filename ?? "picture"}`}
            onClick={() => remove(f.id)}
            className="absolute -top-1.5 -right-1.5 flex size-5 items-center justify-center rounded-full border bg-background opacity-80 shadow-sm hover:opacity-100"
          >
            <XIcon className="size-3" />
          </button>
        </div>
      ))}
    </PromptInputHeader>
  )
}

function AddPicture({ disabled }: { disabled?: boolean }) {
  const { openFileDialog } = usePromptInputAttachments()
  return (
    <PromptInputButton tooltip="Add pictures (or paste, or drop them here)" disabled={disabled} onClick={openFileDialog}>
      <ImagePlusIcon className="size-4" />
    </PromptInputButton>
  )
}

function ComposerInner({ options, commands, busy, disabled, placeholder, autoFocus, onSubmit, onStop, onConfig }: ComposerProps) {
  const { textInput, attachments } = usePromptInputController()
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
        accept="image/*"
        multiple
        globalDrop
        maxFiles={10}
        maxFileSize={40 * 1024 * 1024}
        onError={(e) => toast.error(e.message)}
        onSubmit={async ({ text, files }) => {
          const t = text.trim()
          // Throwing keeps what was typed and attached; returning would clear it.
          if (sending) throw new Error("already sending")
          if (!t && files.length === 0) return
          setSending(true)
          try {
            let images: ImageUpload[]
            try {
              images = await Promise.all(files.map(prepareImage))
            } catch (e: any) {
              toast.error(e.message)
              throw e
            }
            await onSubmit(t, images)
            textInput.clear()
          } finally {
            setSending(false)
          }
        }}
      >
        <AttachedPictures />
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
            <AddPicture disabled={disabled} />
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
            <PromptInputSubmit status={sending ? "submitted" : "ready"} disabled={disabled || (!text.trim() && attachments.files.length === 0)} />
          </div>
        </PromptInputFooter>
      </PromptInput>
    </div>
  )
}
