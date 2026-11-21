import { useEffect, useMemo, useRef, useState, type ReactNode } from "react"
import { ArrowUpIcon, CaretDownIcon, PlusIcon, StopIcon, XIcon } from "@phosphor-icons/react"
import { toast } from "sonner"

import {
  PromptInput,
  PromptInputProvider,
  PromptInputTextarea,
  usePromptInputAttachments,
  usePromptInputController,
} from "@/components/ai-elements/prompt-input"
import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import type { AgentCommand, ConfigOption, ImageUpload } from "@/lib/api"
import { prepareImage } from "@/lib/images"
import { modeLabels } from "@/lib/states"
import { cn } from "@/lib/utils"

import { Kbd } from "./bits"

const order = ["model", "thought_level", "mode"]

function rank(o: ConfigOption) {
  const i = order.indexOf(o.category ?? "")
  return i < 0 ? order.length : i
}

export function selectOptions(options: ConfigOption[]) {
  return options.filter((o) => o.type === "select" && (o.options?.length ?? 0) > 0).sort((a, b) => rank(a) - rank(b))
}

// choiceLabel names an option's current value the way the picker shows it:
// "Opus", "High effort", "Asks first".
export function choiceLabel(o: ConfigOption, value = o.currentValue): string {
  const c = o.options?.find((c) => c.value === value)
  const name = c?.name ?? value
  switch (o.category) {
    case "model":
      return value === "default" ? "Default model" : name.replace(/\s*\(.*\)$/, "").replace(/\s+\d+(\.\d+)*$/, "")
    case "thought_level":
      return value === "default" ? "Default effort" : `${name} effort`
    case "mode":
      return modeLabels[value] ?? name
  }
  return name
}

// shownOptions are the options a picker's trigger names: model, effort and
// mode always, any other only while it is set to something else than off or
// default, as "Ultracode".
export function shownOptions(options: ConfigOption[]): ConfigOption[] {
  return selectOptions(options).filter(
    (o) => order.includes(o.category ?? "") || !["off", "default", "false", ""].includes(o.currentValue),
  )
}

export function triggerLabel(o: ConfigOption): string {
  if (order.includes(o.category ?? "")) return choiceLabel(o)
  const v = o.options?.find((c) => c.value === o.currentValue)?.name ?? o.currentValue
  return v.toLowerCase() === "on" ? o.name : `${o.name} ${v}`
}

function choiceName(o: ConfigOption, value: string, name: string): string {
  return o.category === "mode" ? (modeLabels[value] ?? name) : name
}

// An extra group in the picker that is not an agent option, such as the
// machine of a new run.
export interface PickerGroup {
  id: string
  label: string
  value: string
  choices: { value: string; name: string; disabled?: boolean }[]
  onChange: (v: string) => void
}

// ConfigPicker is one menu for model, effort and mode, plus any extra
// groups. Its trigger shows the current choices.
export function ConfigPicker({
  options,
  onConfig,
  groups = [],
  groupsFirst = [],
  trigger,
}: {
  options: ConfigOption[]
  onConfig: (id: string, value: string) => void
  groups?: PickerGroup[]
  groupsFirst?: PickerGroup[]
  trigger: ReactNode
}) {
  const selects = selectOptions(options)
  if (selects.length === 0 && groups.length === 0 && groupsFirst.length === 0) return null
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>{trigger}</DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="w-72">
        {groupsFirst.map((g) => (
          <div key={g.id}>
            <DropdownMenuLabel className="px-3 font-medium text-muted-foreground text-sm">{g.label}</DropdownMenuLabel>
            <DropdownMenuRadioGroup value={g.value} onValueChange={g.onChange}>
              {g.choices.map((c) => (
                <DropdownMenuRadioItem key={c.value} value={c.value} disabled={c.disabled}>
                  {c.name}
                </DropdownMenuRadioItem>
              ))}
            </DropdownMenuRadioGroup>
            <DropdownMenuSeparator />
          </div>
        ))}
        {selects.map((o) => (
          <DropdownMenuSub key={o.id}>
            <DropdownMenuSubTrigger className="gap-3">
              <span className="flex-1">{o.name}</span>
              <span className="truncate text-muted-foreground">{choiceName(o, o.currentValue, o.options!.find((c) => c.value === o.currentValue)?.name ?? o.currentValue)}</span>
            </DropdownMenuSubTrigger>
            <DropdownMenuSubContent className="w-60">
              <DropdownMenuRadioGroup value={o.currentValue} onValueChange={(v) => onConfig(o.id, v)}>
                {o.options!.map((c) => (
                  <DropdownMenuRadioItem key={c.value} value={c.value} title={c.description}>
                    {choiceName(o, c.value, c.name)}
                  </DropdownMenuRadioItem>
                ))}
              </DropdownMenuRadioGroup>
            </DropdownMenuSubContent>
          </DropdownMenuSub>
        ))}
        {groups.length > 0 && selects.length > 0 && <DropdownMenuSeparator />}
        {groups.map((g) => (
          <DropdownMenuSub key={g.id}>
            <DropdownMenuSubTrigger className="gap-3">
              <span className="flex-1">{g.label}</span>
              <span className="truncate text-muted-foreground">{g.choices.find((c) => c.value === g.value)?.name ?? g.value}</span>
            </DropdownMenuSubTrigger>
            <DropdownMenuSubContent className="w-64">
              <DropdownMenuRadioGroup value={g.value} onValueChange={g.onChange}>
                {g.choices.map((c) => (
                  <DropdownMenuRadioItem key={c.value} value={c.value} disabled={c.disabled}>
                    {c.name}
                  </DropdownMenuRadioItem>
                ))}
              </DropdownMenuRadioGroup>
            </DropdownMenuSubContent>
          </DropdownMenuSub>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

export interface ComposerProps {
  variant: "home" | "run"
  options: ConfigOption[]
  commands: AgentCommand[]
  busy?: boolean
  disabled?: boolean
  placeholder: string
  autoFocus?: boolean
  // home: the label of the profile pill, such as "Claude Code · Opus"
  profile?: string
  groups?: PickerGroup[]
  groupsFirst?: PickerGroup[]
  // home: more controls beside the profile pill, such as the repository
  extra?: ReactNode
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
    <div className="flex flex-wrap gap-1.5">
      {files.map((f) => (
        <div key={f.id} className="group relative">
          <img src={f.url} alt={f.filename ?? "picture"} className="h-16 w-24 rounded-sm border object-cover" />
          <button
            type="button"
            aria-label={`Remove ${f.filename ?? "picture"}`}
            onClick={() => remove(f.id)}
            className="absolute -top-1.5 -right-1.5 flex size-5 cursor-pointer items-center justify-center rounded-full bg-foreground text-background opacity-90 hover:opacity-100"
          >
            <XIcon weight="bold" className="size-3" />
          </button>
        </div>
      ))}
    </div>
  )
}

function AddPictures({ disabled, variant }: { disabled?: boolean; variant: "home" | "run" }) {
  const { openFileDialog } = usePromptInputAttachments()
  return (
    <Button
      type="button"
      variant={variant === "home" ? "secondary" : "ghost"}
      size={variant === "home" ? "icon-lg" : "icon"}
      className="shrink-0"
      aria-label="Add images"
      title="Add images, or paste or drop them"
      disabled={disabled}
      onClick={openFileDialog}
    >
      <PlusIcon weight="bold" />
    </Button>
  )
}

function ComposerInner({
  variant,
  options,
  commands,
  busy,
  disabled,
  placeholder,
  autoFocus,
  profile,
  groups,
  groupsFirst,
  extra,
  onSubmit,
  onStop,
  onConfig,
}: ComposerProps) {
  const { textInput, attachments } = usePromptInputController()
  const [sending, setSending] = useState(false)
  const [pick, setPick] = useState(0)
  const box = useRef<HTMLDivElement>(null)
  const text = textInput.value

  // The plus in the sidebar asks Home to focus its composer.
  useEffect(() => {
    if (variant !== "home") return
    const focus = () => box.current?.querySelector("textarea")?.focus()
    window.addEventListener("factory:new-run", focus)
    return () => window.removeEventListener("factory:new-run", focus)
  }, [variant])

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

  const canSend = !disabled && !sending && (text.trim() !== "" || attachments.files.length > 0)
  const home = variant === "home"

  return (
    <div className="relative" ref={box}>
      {matches.length > 0 && (
        <div className="absolute inset-x-0 bottom-full z-20 mb-2 overflow-hidden rounded-lg border bg-popover p-1.5 shadow-float">
          {matches.map((c, i) => (
            <button
              key={c.name}
              type="button"
              onMouseDown={(e) => {
                e.preventDefault()
                choose(c)
              }}
              className={cn("flex w-full cursor-pointer items-baseline gap-3 rounded-full px-3 py-1.5 text-left", i === pick % matches.length && "bg-accent")}
            >
              <span className="mono">/{c.name}</span>
              {c.description && <span className="truncate text-muted-foreground text-sm">{c.description}</span>}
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
        className={cn(
          "rounded-xl border bg-card",
          home ? "px-3.5 pt-4.5 pb-3 pl-4.5 shadow-float" : "px-2.5 pt-3.5 pb-2.5 pl-4",
        )}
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
        <div className={cn("flex w-full flex-col", home ? "gap-3.5" : "gap-2.5")}>
          <AttachedPictures />
          <label className="sr-only" htmlFor={`composer-${variant}`}>{home ? "Task" : "Message to the agent"}</label>
          <PromptInputTextarea
            id={`composer-${variant}`}
            autoFocus={autoFocus}
            disabled={disabled}
            placeholder={placeholder}
            className={cn(
              "w-full placeholder:text-muted-foreground",
              home ? "min-h-12 text-lg tracking-[-.01em]" : "text-md",
            )}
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
          <div className={cn("flex min-w-0 items-center", home ? "-ml-1 gap-2" : "-ml-1.5 gap-1.5")}>
            <AddPictures disabled={disabled} variant={variant} />
            {home ? (
              <ConfigPicker
                options={options}
                onConfig={onConfig}
                groups={groups}
                groupsFirst={groupsFirst}
                trigger={
                  <Button type="button" variant="secondary" size="lg" disabled={disabled} className="min-w-0 shrink">
                    <span className="truncate">{profile}</span>
                    <CaretDownIcon weight="bold" className="size-3.5 shrink-0 text-muted-foreground" />
                  </Button>
                }
              />
            ) : (
              <ConfigPicker
                options={options}
                onConfig={onConfig}
                groups={groups}
                trigger={
                  <Button type="button" variant="ghost" aria-label="Model, effort and mode" disabled={disabled} className="min-w-0 shrink">
                    <span className="truncate">
                      {shownOptions(options).map((o, i) => (
                        <span key={o.id}>
                          {i > 0 && <span className="font-normal text-muted-foreground"> · </span>}
                          {triggerLabel(o)}
                        </span>
                      ))}
                    </span>
                    <CaretDownIcon weight="bold" className="size-3.5 shrink-0" />
                  </Button>
                }
              />
            )}
            {home && extra}
            {!home && commands.length > 0 && (
              <span className="hidden shrink-0 items-center gap-1.5 text-muted-foreground text-xs xl:inline-flex">
                <Kbd>/</Kbd>commands
              </span>
            )}
            <span className="min-w-0 flex-1" />
            {busy && onStop && (
              <Button type="button" variant="secondary" size="icon-lg" className="shrink-0" aria-label="Stop the agent" onClick={onStop}>
                <StopIcon weight="fill" />
              </Button>
            )}
            <Button type="submit" size="icon-lg" className="shrink-0" aria-label={home ? "Start run" : "Send"} disabled={!canSend}>
              <ArrowUpIcon weight="bold" />
            </Button>
          </div>
        </div>
      </PromptInput>
    </div>
  )
}
