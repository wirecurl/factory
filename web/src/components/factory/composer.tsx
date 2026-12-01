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
import { matchCommands } from "@/lib/commands"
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

// shownOptions are the options a picker's trigger names: model and mode
// always, any other only while it is set to something that says more than
// off or default. "Default effort" tells nobody anything; "High effort" and
// "Ultracode" do.
export function shownOptions(options: ConfigOption[]): ConfigOption[] {
  const always = ["model", "mode"]
  return selectOptions(options).filter(
    (o) => always.includes(o.category ?? "") || !["off", "default", "false", ""].includes(o.currentValue),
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
  // run: how full the agent's context is, shown beside the send button
  context?: { used: number; size: number }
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
      className={cn("shrink-0", variant === "home" && "rounded-full")}
      aria-label="Add images"
      title="Add images, or paste or drop them"
      disabled={disabled}
      onClick={openFileDialog}
    >
      <PlusIcon weight="bold" />
    </Button>
  )
}

// ContextMeter says how full the agent's context is, all the time and not
// only once it is nearly full: a small ring and the share in percent.
function ContextMeter({ used, size }: { used: number; size: number }) {
  if (size <= 0) return null
  const p = Math.max(0, Math.min(100, Math.round((used / size) * 100)))
  return (
    <span
      className={cn("hidden shrink-0 items-center gap-1.5 px-1 text-xs tnum sm:inline-flex", p >= 90 ? "text-foreground" : "text-muted-foreground")}
      title={`The agent's context: ${used.toLocaleString()} of ${size.toLocaleString()} tokens`}
    >
      <svg viewBox="0 0 16 16" aria-hidden className="size-3.5 -rotate-90">
        <circle cx="8" cy="8" r="6" fill="none" strokeWidth="2.5" className="stroke-accent" />
        <circle cx="8" cy="8" r="6" fill="none" strokeWidth="2.5" stroke="currentColor" pathLength={100} strokeDasharray={`${p} 100`} />
      </svg>
      {p}% context
    </span>
  )
}

// CommandMenu lists the agent's slash commands above the composer: the name
// and what it takes in mono, the description below it in one line, the
// chosen one in full. Arrow keys move, Tab or Enter take one, Escape hides.
function CommandMenu({
  id,
  commands,
  current,
  onHover,
  onChoose,
}: {
  id: string
  commands: AgentCommand[]
  current: number
  onHover: (i: number) => void
  onChoose: (c: AgentCommand) => void
}) {
  const list = useRef<HTMLDivElement>(null)
  // Browsers send a mouse move when the list scrolls under a resting pointer;
  // only a pointer that really moved takes the choice from the keyboard.
  const pointer = useRef("")
  useEffect(() => {
    list.current?.children[current]?.scrollIntoView({ block: "nearest" })
  }, [current])

  return (
    <div className="absolute inset-x-0 bottom-full z-20 mb-2 flex max-h-[min(26rem,55vh)] flex-col overflow-hidden rounded-lg border bg-popover text-popover-foreground shadow-float">
      <div ref={list} id={id} role="listbox" aria-label="Commands" className="min-h-0 flex-1 overflow-y-auto overscroll-contain p-1.5">
        {commands.map((c, i) => {
          const on = i === current
          return (
            <div
              key={c.name}
              id={`${id}-${i}`}
              role="option"
              aria-selected={on}
              onMouseMove={(e) => {
                const at = `${e.clientX},${e.clientY}`
                if (at === pointer.current) return
                pointer.current = at
                if (!on) onHover(i)
              }}
              onMouseDown={(e) => {
                e.preventDefault()
                onChoose(c)
              }}
              className={cn("flex cursor-pointer flex-col gap-0.5 rounded-[10px] px-3 py-2", on && "bg-accent text-accent-foreground")}
            >
              <span className="flex min-w-0 items-baseline gap-2">
                <span className="mono shrink-0 whitespace-nowrap font-medium text-sm">/{c.name}</span>
                {c.hint && <span className="mono truncate text-muted-foreground text-xs">{c.hint}</span>}
              </span>
              {c.description && (
                <span className={cn("text-muted-foreground text-sm leading-snug", on ? "line-clamp-3" : "truncate")}>{c.description}</span>
              )}
            </div>
          )
        })}
      </div>
      <div className="hidden shrink-0 items-center gap-4 border-t px-4.5 py-2 text-muted-foreground text-xs sm:flex">
        <span className="inline-flex items-center gap-1.5">
          <Kbd>↑</Kbd>
          <Kbd>↓</Kbd>
          choose
        </span>
        <span className="inline-flex items-center gap-1.5">
          <Kbd>Tab</Kbd>
          insert
        </span>
        <span className="inline-flex items-center gap-1.5">
          <Kbd>Esc</Kbd>
          close
        </span>
        <span className="ml-auto tnum">
          {commands.length} {commands.length === 1 ? "command" : "commands"}
        </span>
      </div>
    </div>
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
  context,
  onSubmit,
  onStop,
  onConfig,
}: ComposerProps) {
  const { textInput, attachments } = usePromptInputController()
  const [sending, setSending] = useState(false)
  // The chosen command, for the query it was chosen at; a new query starts at the top.
  const [pick, setPick] = useState({ query: "", at: 0 })
  const box = useRef<HTMLDivElement>(null)
  const text = textInput.value

  // The plus in the sidebar asks Home to focus its composer.
  useEffect(() => {
    if (variant !== "home") return
    const focus = () => box.current?.querySelector("textarea")?.focus()
    window.addEventListener("factory:new-run", focus)
    return () => window.removeEventListener("factory:new-run", focus)
  }, [variant])

  // Slash commands are offered while the first word is being typed. Escape
  // hides them until the text changes.
  const slash = /^\/(\S*)$/.exec(text)
  const query = slash?.[1]
  const [dismissed, setDismissed] = useState<string | null>(null)
  const matches = useMemo(() => (query === undefined ? [] : matchCommands(commands, query)), [query, commands])
  const open = matches.length > 0 && dismissed !== text
  const current = !open ? -1 : pick.query === query ? Math.min(pick.at, matches.length - 1) : 0
  const pickAt = (at: number) => setPick({ query: query ?? "", at })
  const choose = (c: AgentCommand) => {
    textInput.setInput(`/${c.name} `)
  }
  const canSend = !disabled && !sending && (text.trim() !== "" || attachments.files.length > 0)
  const home = variant === "home"

  return (
    <div className="relative" ref={box}>
      {open && (
        <CommandMenu
          id={`commands-${variant}`}
          commands={matches}
          current={current}
          onHover={pickAt}
          onChoose={choose}
        />
      )}
      <PromptInput
        accept="image/*"
        multiple
        globalDrop
        maxFiles={10}
        maxFileSize={40 * 1024 * 1024}
        onError={(e) => toast.error(e.message)}
        className={cn(
          "rounded-box bg-card",
          home ? "px-3 pt-4 pb-3 pl-4" : "px-2.5 pt-3 pb-2.5 pl-3.5",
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
            role={open ? "combobox" : undefined}
            aria-expanded={open ? true : undefined}
            aria-controls={open ? `commands-${variant}` : undefined}
            aria-activedescendant={open ? `commands-${variant}-${current}` : undefined}
            onKeyDown={(e) => {
              if (!open || e.nativeEvent.isComposing) return
              if (e.key === "ArrowDown" || e.key === "ArrowUp") {
                e.preventDefault()
                pickAt((current + (e.key === "ArrowDown" ? 1 : matches.length - 1)) % matches.length)
              } else if (e.key === "Tab" || (e.key === "Enter" && !e.shiftKey)) {
                e.preventDefault()
                choose(matches[current])
              } else if (e.key === "Escape") {
                e.preventDefault()
                setDismissed(text)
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
            {!home && context && <ContextMeter used={context.used} size={context.size} />}
            {busy && onStop && (
              <Button type="button" variant="secondary" size="icon-lg" className="shrink-0 rounded-full" aria-label="Stop the agent" onClick={onStop}>
                <StopIcon weight="fill" />
              </Button>
            )}
            <Button type="submit" size="icon-lg" className="shrink-0 rounded-full" aria-label={home ? "Start run" : "Send"} disabled={!canSend}>
              <ArrowUpIcon weight="bold" />
            </Button>
          </div>
        </div>
      </PromptInput>
    </div>
  )
}
