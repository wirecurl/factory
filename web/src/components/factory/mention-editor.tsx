import { type ComponentType, type KeyboardEvent, useEffect, useLayoutEffect, useRef } from "react"
import { XIcon } from "lucide-react"

import { type Chosen, type MentionKind, mentionSpans } from "@/lib/mentions"
import { cn } from "@/lib/utils"

// MentionEditor is the composer's field: plain text with the mentions
// taken from the list as pills in it, the same pills as the notes above
// the text, each with its icon, its name and a ×. Its value is the text
// with each pill as its token ("@wallets.ts"), as the composer sends it.
//
// The field is editable HTML. React draws nothing inside it: the browser
// owns what is typed, and the field is built anew from the value only when
// the value changes from outside, so typing keeps its own undo.

export interface CaretAsk {
  at: number // in the value, after the tokens before it
}

export function MentionEditor({ value, chosen, icons, caret, placeholder, disabled, autoFocus, className, label, combobox, onChange, onCaret, onKeyDown, onFiles }: {
  value: string
  chosen: Chosen[]
  icons: Record<MentionKind, ComponentType<{ className?: string }>>
  // where the caret is to go once the value is drawn
  caret?: CaretAsk
  placeholder?: string
  disabled?: boolean
  autoFocus?: boolean
  className?: string
  label: string
  combobox?: { controls: string; active: string }
  onChange: (value: string, caret: number) => void
  onCaret: (caret: number) => void
  onKeyDown?: (e: KeyboardEvent<HTMLDivElement>) => void
  onFiles?: (files: File[]) => void
}) {
  const box = useRef<HTMLDivElement>(null)
  const templates = useRef<HTMLDivElement>(null)
  // The value the field shows now, to tell a change from outside.
  const drawn = useRef<string | null>(null)
  const composing = useRef(false)

  // A pill as the field holds it: not editable, its token kept.
  const pill = (c: Chosen) => {
    const el = document.createElement("span")
    el.contentEditable = "false"
    el.dataset.token = c.token
    el.title = c.insert
    el.className =
      "mx-px inline-flex h-6 select-none items-center gap-1 rounded-full bg-secondary pr-0.5 pl-2 align-[-0.17em] text-sm leading-none dark:bg-accent"
    const icon = templates.current?.querySelector(`[data-icon="${c.kind}"] svg`)?.cloneNode(true) as SVGElement | undefined
    if (icon) {
      icon.setAttribute("class", "size-3.5 shrink-0 text-muted-foreground")
      el.append(icon)
    }
    const lines = c.kind === "file" ? (/:\d+(?:-\d+)?$/.exec(c.token)?.[0] ?? "") : ""
    const name = document.createElement("span")
    name.className = "max-w-64 truncate"
    name.textContent = c.token.slice(1, c.token.length - lines.length)
    el.append(name)
    if (lines) {
      const l = document.createElement("span")
      l.className = "-ml-1 text-muted-foreground tnum"
      l.textContent = lines
      el.append(l)
    }
    const x = templates.current?.querySelector('[data-icon="remove"]')?.cloneNode(true) as HTMLElement | undefined
    if (x) {
      x.removeAttribute("data-icon")
      x.setAttribute("aria-label", `Remove ${c.token.slice(1)}`)
      el.append(x)
    }
    return el
  }

  // build draws the value: text, line breaks, pills.
  const build = (v: string) => {
    const root = box.current
    if (!root) return
    const nodes: Node[] = []
    for (const sp of mentionSpans(v, chosen)) {
      if ("chosen" in sp) {
        nodes.push(pill(sp.chosen))
        continue
      }
      sp.text.split("\n").forEach((line, i) => {
        if (i > 0) nodes.push(document.createElement("br"))
        if (line) nodes.push(document.createTextNode(line))
      })
    }
    // A last line that is empty needs a break of its own to show.
    if (v.endsWith("\n")) nodes.push(document.createElement("br"))
    root.replaceChildren(...nodes)
    drawn.current = v
  }

  // The value changed from outside: sent and cleared, a pill put in.
  useLayoutEffect(() => {
    if (drawn.current !== value) build(value)
    // build reads the chosen pills of this render
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [value, chosen])

  useLayoutEffect(() => {
    if (caret && box.current) {
      box.current.focus()
      placeCaret(box.current, caret.at)
    }
  }, [caret])

  useEffect(() => {
    if (autoFocus) box.current?.focus()
  }, [autoFocus])

  // The caret is told as it moves, for the list of mentions.
  useEffect(() => {
    const onSelection = () => {
      const root = box.current
      if (root && document.activeElement === root) {
        const at = caretOf(root)
        if (at !== undefined) onCaret(at)
      }
    }
    document.addEventListener("selectionchange", onSelection)
    return () => document.removeEventListener("selectionchange", onSelection)
  }, [onCaret])

  const sync = () => {
    const root = box.current
    if (!root || composing.current) return
    const v = serialize(root)
    drawn.current = v
    onChange(v, caretOf(root) ?? v.length)
  }

  return (
    <div className="relative min-w-0">
      {/* Icons to copy into pills; never shown. */}
      <div ref={templates} hidden aria-hidden>
        {Object.entries(icons).map(([kind, Icon]) => <span key={kind} data-icon={kind}><Icon /></span>)}
        <button type="button" data-icon="remove" tabIndex={-1} data-remove className="ml-0.5 flex size-5 shrink-0 cursor-pointer items-center justify-center rounded-full text-muted-foreground hover:bg-foreground/10 hover:text-foreground">
          <XIcon className="size-3" />
        </button>
      </div>
      {!value && placeholder && (
        <div aria-hidden className={cn("pointer-events-none absolute inset-x-0 top-0 truncate text-muted-foreground", className)}>{placeholder}</div>
      )}
      <div
        ref={box}
        role={combobox ? "combobox" : "textbox"}
        aria-multiline
        aria-label={label}
        aria-expanded={combobox ? true : undefined}
        aria-controls={combobox?.controls}
        aria-activedescendant={combobox?.active}
        aria-disabled={disabled || undefined}
        contentEditable={!disabled}
        suppressContentEditableWarning
        spellCheck
        className={cn("max-h-48 min-h-12 overflow-y-auto whitespace-pre-wrap break-words outline-none [overflow-wrap:anywhere]", className)}
        onInput={sync}
        onCompositionStart={() => (composing.current = true)}
        onCompositionEnd={() => {
          composing.current = false
          sync()
        }}
        onKeyDown={(e) => {
          onKeyDown?.(e)
          if (e.defaultPrevented || e.nativeEvent.isComposing) return
          if (e.key === "Enter") {
            e.preventDefault()
            if (e.shiftKey) {
              document.execCommand("insertLineBreak")
              return
            }
            const form = e.currentTarget.closest("form")
            const send = form?.querySelector<HTMLButtonElement>('button[type="submit"]')
            if (send && !send.disabled) form?.requestSubmit()
          }
        }}
        onMouseDown={(e) => {
          // The × of a pill takes the pill out.
          const x = (e.target as HTMLElement).closest("[data-remove]")
          const p = x?.closest("[data-token]")
          if (!p) return
          e.preventDefault()
          const next = p.nextSibling
          // The space after it goes with it.
          if (next?.nodeType === Node.TEXT_NODE && next.textContent?.startsWith(" ")) next.textContent = next.textContent.slice(1)
          const at = offsetBefore(box.current!, p)
          p.remove()
          box.current!.focus()
          placeCaret(box.current!, at)
          sync()
        }}
        onPaste={(e) => {
          e.preventDefault()
          const files = [...e.clipboardData.items].filter((i) => i.kind === "file").map((i) => i.getAsFile()).filter((f): f is File => !!f)
          if (files.length) {
            onFiles?.(files)
            return
          }
          // Only text comes in, never another page's markup.
          document.execCommand("insertText", false, e.clipboardData.getData("text/plain"))
        }}
        onDrop={(e) => {
          // Text dropped in comes as text; files go to the composer's drop.
          if (e.dataTransfer.files.length) return
          e.preventDefault()
          document.execCommand("insertText", false, e.dataTransfer.getData("text/plain"))
        }}
      />
    </div>
  )
}

// serialize reads the field's value: its text, a token for each pill, a
// line break for each break. The break the browser keeps at the very end,
// to show an empty last line, is not part of it.
export function serialize(root: Node): string {
  let out = ""
  const walk = (node: Node, last: boolean) => {
    node.childNodes.forEach((child, i) => {
      const isLast = last && i === node.childNodes.length - 1
      if (child.nodeType === Node.TEXT_NODE) out += child.textContent ?? ""
      else if (child instanceof HTMLElement) {
        if (child.dataset.token) out += child.dataset.token
        else if (child.tagName === "BR") {
          if (!isLast) out += "\n"
        } else if (child.tagName === "DIV" || child.tagName === "P") {
          // Some browsers put new lines in blocks.
          if (out && !out.endsWith("\n")) out += "\n"
          walk(child, isLast)
        } else walk(child, isLast)
      }
    })
  }
  walk(root, true)
  return out
}

// caretOf tells where the caret is in the value.
function caretOf(root: HTMLElement): number | undefined {
  const s = window.getSelection()
  if (!s || !s.rangeCount || !root.contains(s.focusNode)) return undefined
  const r = document.createRange()
  r.setStart(root, 0)
  r.setEnd(s.focusNode!, s.focusOffset)
  const div = document.createElement("div")
  div.append(r.cloneContents())
  // A break right before the caret counts, though it ends what is read.
  return serialize(div).length + (div.lastChild instanceof HTMLBRElement ? 1 : 0)
}

// offsetBefore is where in the value a node of the field starts.
function offsetBefore(root: HTMLElement, node: Node): number {
  const r = document.createRange()
  r.setStart(root, 0)
  r.setEndBefore(node)
  const div = document.createElement("div")
  div.append(r.cloneContents())
  return serialize(div).length + (div.lastChild instanceof HTMLBRElement ? 1 : 0)
}

// placeCaret puts the caret at a place in the value: in a text, or after a
// pill or a break.
function placeCaret(root: HTMLElement, at: number) {
  let left = at
  const r = document.createRange()
  for (const child of root.childNodes) {
    if (left === 0 && child.nodeType !== Node.TEXT_NODE) {
      r.setStartBefore(child)
      r.collapse(true)
      apply(r)
      return
    }
    const len = child.nodeType === Node.TEXT_NODE ? (child.textContent ?? "").length : child instanceof HTMLElement && child.dataset.token ? child.dataset.token.length : child instanceof HTMLBRElement ? 1 : 0
    if (child.nodeType === Node.TEXT_NODE && left <= len) {
      r.setStart(child, left)
      r.collapse(true)
      apply(r)
      return
    }
    if (left < len) {
      // Inside a pill: after it.
      r.setStartAfter(child)
      r.collapse(true)
      apply(r)
      return
    }
    left -= len
    if (left === 0) {
      r.setStartAfter(child)
      r.collapse(true)
      apply(r)
      return
    }
  }
  r.selectNodeContents(root)
  r.collapse(false)
  apply(r)
}

function apply(r: Range) {
  const s = window.getSelection()
  s?.removeAllRanges()
  s?.addRange(r)
}
