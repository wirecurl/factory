import { type ComponentType, Fragment, useEffect, useMemo, useRef, useState, type ReactNode } from "react"
import { ArrowUpIcon, ChevronDownIcon, CircleDotIcon, EyeIcon, FileIcon, GitCommitHorizontalIcon, GitPullRequestIcon, MessagesSquareIcon, PlusIcon, SquareIcon, XIcon } from "lucide-react"
import { toast } from "sonner"

import {
  PromptInput,
  PromptInputProvider,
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
import { type Chosen, expandMentions, insertMention, matchMentions, type Mention, type MentionKind, mentionAt, mentionSpans, tokenFor } from "@/lib/mentions"
import { prepareImage } from "@/lib/images"
import { modeLabels } from "@/lib/states"
import { cn } from "@/lib/utils"

import { RunIcon } from "./area-icon"
import { Kbd } from "./bits"
import { type CaretAsk, MentionEditor } from "./mention-editor"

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
  // home: the label of the profile pill, such as "Claude Code · Opus";
  // run: the profile's name, named first in the picker when it can be
  // switched
  profile?: string
  groups?: PickerGroup[]
  groupsFirst?: PickerGroup[]
  // home: more controls beside the profile pill, such as the repository
  extra?: ReactNode
  // run: how full the agent's context is, shown beside the send button
  context?: { used: number; size: number }
  // run: the credential in use, named in the picker when it can be switched
  credential?: string
  // run: something goes with the message besides what is typed, such as
  // notes on lines of code; then it may be sent with no text
  ready?: boolean
  // run: what goes with the message, shown in the field above the text
  attached?: ReactNode
  // run: what "@" offers to name: files, turns, commits, ports, runs,
  // issues; told what is typed after the "@", to search for more
  mentions?: Mention[]
  onMentionQuery?: (query: string | undefined) => void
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
            <XIcon strokeWidth={2.5} className="size-3" />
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
      <PlusIcon />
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
      className={cn("hidden shrink-0 items-center gap-1.5 px-1 text-xs tnum @[22rem]/composer:inline-flex", p >= 90 ? "text-foreground" : "text-muted-foreground")}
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
    <div className="absolute inset-x-0 bottom-full z-20 mb-2 flex max-h-[min(26rem,55vh)] flex-col overflow-hidden rounded-lg bg-popover text-popover-foreground shadow-float">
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
                {c.skill && <span className="ml-auto shrink-0 text-dim text-xs">Skill</span>}
              </span>
              {c.description && (
                <span className={cn("text-muted-foreground text-sm leading-snug", on ? "line-clamp-3" : "truncate")}>{c.description}</span>
              )}
            </div>
          )
        })}
      </div>
      <MenuKeys count={commands.length} one="command" many="commands" />
    </div>
  )
}

// MenuKeys is the foot of a list above the composer: its keys and its count.
function MenuKeys({ count, one, many }: { count: number; one: string; many: string }) {
  return (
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
        {count} {count === 1 ? one : many}
      </span>
    </div>
  )
}

const mentionIcons: Record<MentionKind, ComponentType<{ className?: string }>> = {
  file: FileIcon,
  turn: MessagesSquareIcon,
  commit: GitCommitHorizontalIcon,
  port: EyeIcon,
  run: RunIcon,
  issue: CircleDotIcon,
  pull: GitPullRequestIcon,
}

// MentionMenu lists what "@" may name: files, earlier turns, commits and
// the preview's ports, each with its kind's icon, its name and a muted
// detail in one line.
function MentionMenu({ id, mentions, current, grouped, onHover, onChoose }: {
  id: string
  mentions: Mention[]
  current: number
  // with nothing typed yet, the list stands in parts with their names
  grouped: boolean
  onHover: (i: number) => void
  onChoose: (m: Mention) => void
}) {
  const list = useRef<HTMLDivElement>(null)
  const pointer = useRef("")
  useEffect(() => {
    list.current?.querySelector(`#${CSS.escape(`${id}-${current}`)}`)?.scrollIntoView({ block: "nearest" })
  }, [id, current])
  return (
    <div className="absolute inset-x-0 bottom-full z-20 mb-2 flex max-h-[min(26rem,55vh)] flex-col overflow-hidden rounded-lg bg-popover text-popover-foreground shadow-float">
      <div ref={list} id={id} role="listbox" aria-label="Mention" className="min-h-0 flex-1 overflow-y-auto overscroll-contain p-1.5">
        {mentions.map((m, i) => {
          const on = i === current
          const Icon = mentionIcons[m.kind]
          const head = grouped && m.group !== mentions[i - 1]?.group
          return (
            <Fragment key={`${m.kind}:${m.insert}`}>
              {head && <div role="presentation" className={cn("px-3 pt-1.5 pb-1 text-dim text-xs", i > 0 && "mt-1.5")}>{m.group}</div>}
              <div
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
                  onChoose(m)
                }}
                className={cn("flex min-w-0 cursor-pointer items-center gap-2.5 rounded-[10px] px-3 py-1.5 text-sm", on && "bg-accent text-accent-foreground")}
              >
                <Icon className="size-4 shrink-0 text-muted-foreground" />
                <span className={cn("shrink-0 whitespace-nowrap", m.kind === "commit" && "mono text-xs")}>{m.label}</span>
                {m.detail && <span className="min-w-0 truncate text-muted-foreground">{m.detail}</span>}
              </div>
            </Fragment>
          )
        })}
      </div>
      <MenuKeys count={mentions.length} one="match" many="matches" />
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
  ready,
  attached,
  mentions,
  onMentionQuery,
  context,
  credential,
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
    const focus = () => box.current?.querySelector<HTMLElement>("[contenteditable]")?.focus()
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
    const next = `/${c.name} `
    textInput.setInput(next)
    setCaretAsk({ at: next.length })
  }
  // "@" offers the run's files, turns, commits and ports wherever a word
  // starts with it; the caret tells which word is being typed.
  const [caret, setCaret] = useState(0)
  // where the field is to put its caret once it shows a changed text
  const [caretAsk, setCaretAsk] = useState<CaretAsk>()
  const [mentionPick, setMentionPick] = useState({ query: "", at: 0 })
  // The mentions taken from the list stand in the text as tokens, drawn
  // as pills; sent, each becomes what it names.
  const [chosen, setChosen] = useState<Chosen[]>([])
  const spans = useMemo(() => mentionSpans(text, chosen), [text, chosen])
  const tokenStarts = useMemo(() => {
    const out = new Set<number>()
    let pos = 0
    for (const sp of spans) {
      if ("chosen" in sp) out.add(pos)
      pos += sp.text.length
    }
    return out
  }, [spans])
  const typed = mentions?.length && !open ? mentionAt(text, Math.min(caret, text.length)) : undefined
  // A pill is not a mention being typed.
  const at = typed && !tokenStarts.has(typed.start) ? typed : undefined
  const atQuery = at?.query
  useEffect(() => onMentionQuery?.(atQuery), [atQuery, onMentionQuery])
  const found = useMemo(() => (atQuery !== undefined && mentions ? matchMentions(mentions, atQuery) : []), [atQuery, mentions])
  const mentionOpen = !!at && found.length > 0 && dismissed !== text
  const mentionCurrent = !mentionOpen ? -1 : mentionPick.query === at!.query ? Math.min(mentionPick.at, found.length - 1) : 0
  const mentionPickAt = (i: number) => setMentionPick({ query: at?.query ?? "", at: i })
  const mention = (m: Mention) => {
    if (!at) return
    const token = tokenFor(m, chosen)
    const next = insertMention(text, at, token)
    if (!chosen.some((c) => c.token === token)) setChosen([...chosen, { token, kind: m.kind, insert: m.insert }])
    textInput.setInput(next.text)
    setCaret(next.caret)
    setCaretAsk({ at: next.caret })
  }
  const onEdit = (v: string, at: number) => {
    textInput.setInput(v)
    setCaret(at)
  }
  // One list is open at a time; the keys go to it.
  const menuId = open ? `commands-${variant}` : mentionOpen ? `mentions-${variant}` : undefined
  const menuCount = open ? matches.length : found.length
  const menuCurrent = open ? current : mentionCurrent
  const moveMenu = (i: number) => (open ? pickAt(i) : mentionPickAt(i))
  const takeMenu = () => (open ? choose(matches[current]) : mention(found[mentionCurrent]))
  // A run's message keeps the size of the conversation, and its field is
  // two lines high before it grows. For a new run the task is one line of
  // the page, at the size of the page's text.
  const textSize = variant === "home" ? "min-h-8 text-[15px]" : "text-md"
  const canSend = !disabled && !sending && (text.trim() !== "" || attachments.files.length > 0 || !!ready)
  const home = variant === "home"

  return (
    <div className="@container/composer relative" ref={box}>
      {/* A slash with no commands to offer says why, rather than nothing. */}
      {text === "/" && commands.length === 0 && dismissed !== text && (
        <div role="status" className="absolute inset-x-0 bottom-full z-20 mb-2 rounded-lg bg-popover px-4 py-3 text-muted-foreground text-sm shadow-float">
          The agent has not named its commands yet. They show here once its session has started.
        </div>
      )}
      {mentionOpen && <MentionMenu id={`mentions-${variant}`} mentions={found} current={mentionCurrent} grouped={atQuery === ""} onHover={mentionPickAt} onChoose={mention} />}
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
          "rounded-box",
          // In a run the composer holds the bottom under the conversation.
          // A white card stands out on the light ground; on the dark one a
          // card barely does, so there it takes the surface of inputs.
          home ? "bg-card px-3 pt-4 pb-3 pl-4" : "bg-card px-2.5 pt-3 pb-2.5 pl-3.5 shadow-float dark:bg-secondary",
        )}
        onSubmit={async ({ text, files }) => {
          const t = text.trim()
          // Throwing keeps what was typed and attached; returning would clear it.
          if (sending) throw new Error("already sending")
          if (!t && files.length === 0 && !ready) return
          setSending(true)
          try {
            let images: ImageUpload[]
            try {
              images = await Promise.all(files.map(prepareImage))
            } catch (e: any) {
              toast.error(e.message)
              throw e
            }
            await onSubmit(expandMentions(t, chosen), images)
            textInput.clear()
            setChosen([])
          } finally {
            setSending(false)
          }
        }}
      >
        <div className={cn("flex w-full flex-col", home ? "gap-3.5" : "gap-2.5")}>
          <AttachedPictures />
          {attached}
          <MentionEditor
            value={text}
            chosen={chosen}
            icons={mentionIcons}
            caret={caretAsk}
            label={home ? "Task" : "Message to the agent"}
            placeholder={placeholder}
            disabled={disabled}
            autoFocus={autoFocus}
            className={textSize}
            combobox={menuId ? { controls: menuId, active: `${menuId}-${menuCurrent}` } : undefined}
            onChange={onEdit}
            onCaret={setCaret}
            onFiles={(files) => attachments.add(files)}
            onKeyDown={(e) => {
              // Backspace in an empty field takes the last picture.
              if (e.key === "Backspace" && !text && attachments.files.length > 0) {
                e.preventDefault()
                attachments.remove(attachments.files.at(-1)!.id)
                return
              }
              if (!menuId) return
              if (e.key === "ArrowDown" || e.key === "ArrowUp") {
                e.preventDefault()
                moveMenu((menuCurrent + (e.key === "ArrowDown" ? 1 : menuCount - 1)) % menuCount)
              } else if (e.key === "Tab" || (e.key === "Enter" && !e.shiftKey)) {
                e.preventDefault()
                takeMenu()
              } else if (e.key === "Escape") {
                e.preventDefault()
                setDismissed(text)
              }
            }}
          />
          <div className={cn("flex min-w-0 items-center", home ? "-ml-1 gap-2" : "-ml-1.5 gap-1.5")}>
            <AddPictures disabled={disabled} variant={variant} />
            {home ? (
              // On a phone the pickers keep their names and scroll sideways
              // between the add button and the send button.
              <div className="flex min-w-0 flex-1 items-center gap-2 overflow-x-auto overscroll-x-contain [scrollbar-width:none] max-md:[&>*]:shrink-0">
                <ConfigPicker
                  options={options}
                  onConfig={onConfig}
                  groups={groups}
                  groupsFirst={groupsFirst}
                  trigger={
                    <Button type="button" variant="secondary" size="lg" disabled={disabled} className="min-w-0 shrink max-md:max-w-60">
                      <span className="truncate">{profile}</span>
                      <ChevronDownIcon className="size-3.5 shrink-0 text-muted-foreground" />
                    </Button>
                  }
                />
                {extra}
              </div>
            ) : (
              <ConfigPicker
                options={options}
                onConfig={onConfig}
                groups={groups}
                groupsFirst={groupsFirst}
                trigger={
                  <Button
                    type="button"
                    variant="secondary"
                    aria-label={`${profile ? "Profile, model" : "Model"}, effort${credential ? ", mode and credential" : " and mode"}`}
                    disabled={disabled}
                    // A pill of its own on the composer: inputs' surface on the
                    // light card, a step above it on the dark one.
                    className="min-w-0 shrink dark:bg-accent dark:hover:bg-accent/70"
                  >
                    {/* The first choice, the profile or the model, always
                        shows; the others give way to the field's other
                        controls. */}
                    {(() => {
                      const labels = [
                        ...(profile ? [{ key: "profile", text: profile }] : []),
                        ...shownOptions(options).map((o) => ({ key: o.id, text: triggerLabel(o) })),
                        ...(credential ? [{ key: "credential", text: credential }] : []),
                      ]
                      return (
                        <>
                          {labels[0] && <span className="shrink-0">{labels[0].text}</span>}
                          {labels.length > 1 && (
                            // The button's gap is the space before the first dot.
                            <span className="-ml-0.5 min-w-0 truncate">
                              {labels.slice(1).map((l, i) => (
                                <span key={l.key}>
                                  <span className="font-normal text-muted-foreground">{i > 0 ? " · " : "· "}</span>
                                  {l.text}
                                </span>
                              ))}
                            </span>
                          )}
                        </>
                      )
                    })()}
                    <ChevronDownIcon className="size-3.5 shrink-0" />
                  </Button>
                }
              />
            )}
            {!home && commands.length > 0 && (
              <span className="hidden shrink-0 items-center gap-1.5 text-muted-foreground text-xs @[36rem]/composer:inline-flex">
                <Kbd>/</Kbd>commands
              </span>
            )}
            {!home && <span className="min-w-0 flex-1" />}
            {!home && context && <ContextMeter used={context.used} size={context.size} />}
            {busy && onStop && (
              <Button type="button" variant="secondary" size="icon-lg" className={cn("shrink-0 rounded-full", !home && "dark:bg-accent dark:hover:bg-accent/70")} aria-label="Stop the agent" onClick={onStop}>
                <SquareIcon fill="currentColor" />
              </Button>
            )}
            <Button type="submit" size="icon-lg" className="shrink-0 rounded-full" aria-label={home ? "Start run" : "Send"} disabled={!canSend}>
              <ArrowUpIcon strokeWidth={2.25} />
            </Button>
          </div>
        </div>
      </PromptInput>
    </div>
  )
}
