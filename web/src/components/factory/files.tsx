import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react"
import { createPortal } from "react-dom"
import { ChevronDownIcon, ChevronUpIcon, CopyIcon, InfoIcon, LoaderCircleIcon, MessageCircleQuestionIcon, MessageSquareIcon, PinIcon, TextQuoteIcon, XIcon } from "lucide-react"
import type { BundledLanguage, ThemedToken } from "shiki"
import { toast } from "sonner"

import { TokenSpan, useTokens } from "@/components/ai-elements/code-block"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Popover, PopoverAnchor, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { Textarea } from "@/components/ui/textarea"
import { api, type FileContent, type FileStat, type TreeEntry } from "@/lib/api"
import { parsePatch, patchKey, statusWord, type DiffLine } from "@/lib/patch"
import { lineLabel, resolveImport, type Note } from "@/lib/refs"
import { asideWaiting, type AsideThread } from "@/lib/run-view"
import { cn } from "@/lib/utils"

import { Empty, Facts, IconButton, Segmented } from "./bits"
import { FileCount } from "./changes"
import { AgentText, useLinks } from "./code-links"
import { bytes, languageOf, splitPath } from "./format"

// useTree loads the run's work tree, again after every turn. It works
// while the sandbox sleeps.
export function useTree(run: string, version: number) {
  const [tree, setTree] = useState<{ entries?: TreeEntry[]; truncated?: boolean; error?: string }>({})
  useEffect(() => {
    let alive = true
    api.files(run).then(
      (t) => alive && setTree({ entries: t.entries, truncated: !!t.truncated }),
      (e) => alive && setTree({ error: e.message }),
    )
    return () => {
      alive = false
    }
  }, [run, version])
  return tree
}
export type RunTree = ReturnType<typeof useTree>

function copy(text: string) {
  navigator.clipboard.writeText(text).then(() => toast.success("Path copied."), () => toast.error("Copying did not work; select it by hand."))
}

// FileInfo is what there is to know about a file, behind an icon: and in
// which turns the agent changed it, each leading to its place in the
// conversation.
function FileInfo({ path, stat, file }: { path: string; stat?: FileStat; file?: FileContent }) {
  const { touches, jump } = useLinks()
  const turns = touches.get(path) ?? []
  const lines = file && !file.binary ? file.text.split("\n").length - (file.text.endsWith("\n") ? 1 : 0) : undefined
  const items: [string, ReactNode][] = [
    ["Status", stat ? (stat.status === "modified" ? "changed by the run" : `${statusWord[stat.status]}${stat.oldPath ? `, from ${stat.oldPath}` : ""}`) : "unchanged since the run started"],
  ]
  if (stat && !stat.binary) items.push(["Changes", <FileCount key="c" file={stat} />])
  if (turns.length) {
    items.push(["Changed in", (
      <span key="t" className="flex flex-wrap gap-x-2">
        {turns.map((t) => (
          <button key={t.key} type="button" onClick={() => jump(t.key)} className="cursor-pointer underline decoration-dotted underline-offset-2 hover:decoration-solid">turn {t.turn}</button>
        ))}
      </span>
    )])
  }
  if (file) items.push(["Size", `${bytes(file.size)}${file.truncated ? ", only the beginning is shown" : ""}`])
  if (lines !== undefined) items.push(["Lines", lines.toLocaleString("en-US")])
  items.push(["Kind", file?.binary ? "binary" : languageOf(path)])
  return (
    <Popover>
      <PopoverTrigger asChild>
        <IconButton label="About this file" className="size-7 shrink-0 [&_svg]:size-3.5"><InfoIcon /></IconButton>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-80">
        <div className="mb-3 flex items-start gap-2">
          <p className="mono min-w-0 flex-1 break-all">{path}</p>
          <IconButton label="Copy the path" className="-mt-1 size-7 shrink-0 [&_svg]:size-3.5" onClick={() => copy(path)}><CopyIcon /></IconButton>
        </div>
        <Facts items={items} />
      </PopoverContent>
    </Popover>
  )
}

// A Row is one line of the file or of its diff, with its tokens where the
// line is the file's own.
interface Row extends DiffLine {
  tokens?: ThemedToken[]
}

const importSpec = /(?:\bfrom\s*|\bimport\s*\(?\s*|\brequire\(\s*|@import\s+(?:url\()?)(['"])([^'"\n]+)\1/

// cut parts tokens at a column: those before it and those from it on.
function cut(tokens: ThemedToken[], at: number): [ThemedToken[], ThemedToken[]] {
  const head: ThemedToken[] = []
  const tail: ThemedToken[] = []
  let pos = 0
  for (const t of tokens) {
    const end = pos + t.content.length
    if (end <= at) head.push(t)
    else if (pos >= at) tail.push(t)
    else {
      head.push({ ...t, content: t.content.slice(0, at - pos) })
      tail.push({ ...t, content: t.content.slice(at - pos) })
    }
    pos = end
  }
  return [head, tail]
}

// How a line with a note on it is underlined, and more so while its note
// is open.
const noteMark = {
  note: "underline decoration-foreground/35 decoration-[1.5px] underline-offset-[5px] [text-decoration-skip-ink:none]",
  open: "underline decoration-foreground/80 decoration-[1.5px] underline-offset-[5px] [text-decoration-skip-ink:none]",
  // lines asked about on the side, which go to nobody
  aside: "underline decoration-dashed decoration-foreground/35 decoration-[1.5px] underline-offset-[5px] [text-decoration-skip-ink:none]",
  asideOpen: "underline decoration-dashed decoration-foreground/80 decoration-[1.5px] underline-offset-[5px] [text-decoration-skip-ink:none]",
}

// LineText draws a line, from its tokens where there are any; the module
// an import names is a link to its file. A line with a note on it is
// underlined from its first character on, not under its indent.
function LineText({ row, link, mark }: { row: Row; link?: { spec: string; open: () => void }; mark?: keyof typeof noteMark }) {
  const linked = (text: string) => (
    <button type="button" onClick={link!.open} title="Open the file" className="cursor-pointer underline decoration-dotted underline-offset-2 hover:decoration-solid">{text}</button>
  )
  const indent = mark ? (/^\s*/.exec(row.text)?.[0].length ?? 0) : 0
  const marked = (body: ReactNode) => (mark ? <span className={noteMark[mark]}>{body}</span> : body)
  if (!row.tokens) {
    if (!link) return <>{row.text.slice(0, indent)}{marked(row.text.slice(indent) || " ")}</>
    const at = row.text.indexOf(link.spec)
    return marked(<>{row.text.slice(0, at)}{linked(link.spec)}{row.text.slice(at + link.spec.length)}</>)
  }
  if (row.tokens.length === 0) return <> </>
  const draw = (tokens: ThemedToken[], from: number) =>
    tokens.map((t, i) => {
      if (link) {
        const bare = t.content.replace(/^['"]|['"]$/g, "")
        if (bare === link.spec) {
          const lead = /^['"]/.test(t.content) ? t.content[0] : ""
          const tail = t.content.length > bare.length + lead.length ? t.content[t.content.length - 1] : ""
          return <span key={from + i}><TokenSpan token={{ ...t, content: lead }} />{linked(bare)}<TokenSpan token={{ ...t, content: tail }} /></span>
        }
      }
      return <TokenSpan key={from + i} token={t} />
    })
  if (!mark) return <>{draw(row.tokens, 0)}</>
  const [head, tail] = cut(row.tokens, indent)
  return <>{draw(head, 0)}{marked(draw(tail, head.length))}</>
}

const sign: Record<Row["type"], string> = { " ": " ", "+": "+", "-": "−", "…": " " }

function NoteEditor({ initial = "", onSave, onCancel }: { initial?: string; onSave: (text: string) => void; onCancel: () => void }) {
  const [text, setText] = useState(initial)
  return (
    <div className="flex flex-col gap-2 font-sans">
      <Textarea
        autoFocus
        value={text}
        onChange={(e) => setText(e.target.value)}
        placeholder="What should the agent do here?"
        className="min-h-16 text-sm"
        onKeyDown={(e) => {
          if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
            e.preventDefault()
            if (text.trim()) onSave(text)
          } else if (e.key === "Escape") {
            e.stopPropagation()
            onCancel()
          }
        }}
      />
      <div className="flex items-center justify-end gap-1.5">
        <Button size="sm" variant="ghost" className="hover:bg-accent" onClick={onCancel}>Cancel</Button>
        <Button size="sm" disabled={!text.trim()} title="⌘↵" onClick={() => onSave(text)}>Save</Button>
      </div>
    </div>
  )
}

// NotePeek shows the notes on a line: each with its lines, its words or
// that it has none, and to edit, comment or remove it.
function NotePeek({ notes, stale, onHold }: { notes: Note[]; stale: (n: Note) => boolean; onHold: () => void }) {
  const { updateNote, removeNote } = useLinks()
  const [editing, setEditing] = useState<string>()
  return (
    <>
      {notes.map((n) => (
        <div key={n.id} className="flex flex-col gap-1.5">
          <div className="flex items-center gap-2 text-muted-foreground text-xs">
            <span className="mr-auto">
              {n.side === "old" ? "Removed lines" : "Lines"} {lineLabel(n)}{stale(n) && " · the file changed since"}
            </span>
            {editing !== n.id && (
              <button type="button" onClick={() => { onHold(); setEditing(n.id) }} className="cursor-pointer hover:text-foreground">
                {n.text.trim() ? "Edit" : "Add a comment"}
              </button>
            )}
            <button type="button" aria-label="Remove the note" onClick={() => removeNote(n.id)} className="flex size-5 cursor-pointer items-center justify-center rounded-full hover:bg-accent hover:text-foreground">
              <XIcon className="size-3.5" />
            </button>
          </div>
          {editing === n.id ? (
            <NoteEditor initial={n.text} onSave={(t) => { updateNote(n.id, t); setEditing(undefined) }} onCancel={() => setEditing(undefined)} />
          ) : n.text.trim() ? (
            <p className="whitespace-pre-wrap">{n.text.trim()}</p>
          ) : (
            <p className="text-muted-foreground">The lines go as they are, without a comment.</p>
          )}
        </div>
      ))}
      {notes.length > 0 && <span className="text-dim text-xs">{notes.length === 1 ? "Goes" : "Go"} with your next message.</span>}
    </>
  )
}

// AsidePeek shows the threads of questions asked about a line on the side:
// each question with its answer, a field for one more, and a way to hand
// the thread to the agent as a note with the next message.
function AsidePeek({ threads, onHold, onNote }: {
  threads: AsideThread[]
  onHold: () => void
  onNote: (n: Omit<Note, "id" | "key">) => void
}) {
  return (
    <>
      {threads.map((t) => <AsideThreadView key={t.id} thread={t} onHold={onHold} onNote={onNote} />)}
    </>
  )
}

function AsideThreadView({ thread: t, onHold, onNote }: { thread: AsideThread; onHold: () => void; onNote: (n: Omit<Note, "id" | "key">) => void }) {
  const { ask } = useLinks()
  const [text, setText] = useState("")
  const [sending, setSending] = useState(false)
  const waiting = asideWaiting(t)
  const answered = t.turns.filter((x) => x.answer)
  const send = () => {
    if (!text.trim() || sending) return
    setSending(true)
    ask({ thread: t.id, text }).then(() => setText(""), () => {}).finally(() => setSending(false))
  }
  const handOver = () => {
    const said = answered.map((x) => `Q: ${x.text.trim()}\nA: ${x.answer!.trim()}`).join("\n\n")
    onNote({ path: t.path, from: t.from, to: t.to, side: t.side, lang: t.lang ?? "", snippet: t.snippet ?? "", text: `I asked about these lines on the side:\n\n${said}` })
    toast.success("Added to your next message")
  }
  return (
    <div className="flex flex-col gap-2.5">
      <span className="flex items-center gap-1.5 text-muted-foreground text-xs">
        <MessageCircleQuestionIcon className="size-3.5" />
        Asked on the side · {t.side === "old" ? "removed lines" : "lines"} {lineLabel(t)}
      </span>
      {t.turns.map((x) => (
        <div key={x.id} className="flex flex-col gap-1.5">
          <p className="whitespace-pre-wrap"><span className="text-muted-foreground">{x.by ?? "Someone"}: </span>{x.text}</p>
          {x.answer !== undefined ? (
            <div className="prose-agent max-h-72 overflow-y-auto rounded-[10px] bg-secondary px-3 py-2 text-sm dark:bg-background/60">
              <AgentText text={x.answer || "(no answer)"} />
            </div>
          ) : x.failed ? (
            <p className="text-muted-foreground">{x.failed}</p>
          ) : (
            <p className="flex items-center gap-1.5 text-muted-foreground"><LoaderCircleIcon className="size-3.5 animate-spin" />Reading the code…</p>
          )}
        </div>
      ))}
      <Textarea
        value={text}
        onFocus={onHold}
        onChange={(e) => setText(e.target.value)}
        placeholder="Ask more"
        className="min-h-12 text-sm"
        onKeyDown={(e) => {
          if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
            e.preventDefault()
            send()
          }
        }}
      />
      <div className="flex items-center justify-end gap-1.5">
        {answered.length > 0 && (
          <Button size="sm" variant="ghost" className="mr-auto hover:bg-accent" onClick={handOver} title="The questions and answers go with your next message, as a note on these lines">
            Give to the agent
          </Button>
        )}
        <Button size="sm" disabled={!text.trim() || sending || waiting} title="⌘↵" onClick={send}>Ask</Button>
      </div>
    </div>
  )
}

// Picked is the lines a selection touches, and where the selection ends
// on screen, for the bar that floats there.
interface Picked {
  lo: number
  hi: number
  x: number
  y: number
}

// rowOf finds the line a node of the selection is in.
function rowOf(node: Node | null): number | undefined {
  const el = node instanceof Element ? node : node?.parentElement
  const row = el?.closest<HTMLElement>("[data-row]")
  return row ? Number(row.dataset.row) : undefined
}

// FloatingBar is the bar that floats under a selection of lines: Comment,
// Add to message and Ask, or, once Comment or Ask is chosen, the field to
// write in. It sits on the page, where the selection ends, and keeps
// inside it.
function FloatingBar({ at, writing, onComment, onAsk, onAdd, onSave, onClose }: {
  at: { x: number; y: number }
  writing: Writing
  onComment: () => void
  onAsk: () => void
  onAdd: () => void
  onSave: (text: string) => void
  onClose: () => void
}) {
  const [text, setText] = useState("")
  const self = useRef<HTMLDivElement>(null)
  // The bar is as wide as its buttons; where it goes is known once it is.
  const [size, setSize] = useState({ w: 0, h: 0 })
  useLayoutEffect(() => {
    const el = self.current
    if (el) setSize({ w: el.offsetWidth, h: el.offsetHeight })
  }, [writing])
  const left = Math.max(8, Math.min(at.x - 12, window.innerWidth - size.w - 8))
  const below = at.y + 8 + size.h < window.innerHeight - 8
  const style = below ? { left, top: at.y + 6 } : { left, bottom: window.innerHeight - at.y + 28 }
  const item = "flex h-8 cursor-pointer items-center gap-1.5 rounded-[10px] px-2.5 text-muted-foreground text-sm hover:bg-accent hover:text-foreground [&_svg]:size-4"
  return createPortal(
    <div
      ref={self}
      role="dialog"
      aria-label="The selected lines"
      style={{ ...style, visibility: size.w ? undefined : "hidden" }}
      // Clicks here keep the selection, and are not the code's own.
      onMouseDown={(e) => !writing && e.preventDefault()}
      onMouseUp={(e) => e.stopPropagation()}
      onKeyUp={(e) => e.stopPropagation()}
      className={cn(
        "fixed z-50 animate-pop rounded-[14px] bg-popover p-1 font-sans text-popover-foreground shadow-float ring-1 ring-foreground/5",
        writing && "w-88",
      )}
    >
      {writing ? (
        <div className="flex flex-col gap-1.5 p-1">
          <Textarea
            autoFocus
            value={text}
            onChange={(e) => setText(e.target.value)}
            placeholder={writing === "ask" ? "What do you want to know about these lines?" : "What should the agent do here?"}
            className="min-h-20 resize-none border-0 bg-transparent text-sm shadow-none focus-visible:ring-0 dark:bg-transparent"
            onKeyDown={(e) => {
              if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
                e.preventDefault()
                if (text.trim()) onSave(text)
              } else if (e.key === "Escape") onClose()
            }}
          />
          <div className="flex items-center gap-1.5">
            <span className="mr-auto pl-2 text-dim text-xs">{writing === "ask" ? "Answered on the side; the agent goes on" : "Goes with your next message"}</span>
            <Button size="sm" variant="ghost" className="hover:bg-accent" onClick={onClose}>Cancel</Button>
            <Button size="sm" disabled={!text.trim()} title="⌘↵" onClick={() => onSave(text)}>{writing === "ask" ? "Ask" : "Comment"}</Button>
          </div>
        </div>
      ) : (
        <div className="flex items-center gap-0.5">
          <button type="button" className={item} onClick={onComment}><MessageSquareIcon />Comment</button>
          <button type="button" className={item} onClick={onAdd}><TextQuoteIcon />Add to message</button>
          <button type="button" className={item} onClick={onAsk} title="A session that only reads answers here, while the agent goes on"><MessageCircleQuestionIcon />Ask</button>
        </div>
      )}
    </div>,
    document.body,
  )
}

// Lines draws a file or its diff line by line. Lines are picked as text is:
// select them, and a bar floats under the selection to comment on them or
// let them go with the next message as they are; a click on a line number
// selects its line, shift and a click more. Notes on the file's lines show
// under them.
// markOf is how a line with notes or questions on it is underlined.
function markOf(on: (Note | AsideThread)[], open?: string[]): keyof typeof noteMark | undefined {
  if (on.length === 0) return undefined
  const shown = on.some((n) => open?.includes(n.id))
  if (on.some((n) => !("turns" in n))) return shown ? "open" : "note"
  return shown ? "asideOpen" : "aside"
}

// Writing is what the bar under a selection is being written for.
type Writing = false | "comment" | "ask"

function Lines({ rows, path, lang, mode, notes, asides, stale, files, initial, onNote }: {
  rows: Row[]
  path: string
  lang: string
  mode: "file" | "changes"
  notes: Note[]
  asides: AsideThread[]
  stale: (n: Note) => boolean
  files: Set<string>
  initial?: { from: number; to: number }
  onNote: (n: Omit<Note, "id" | "key">) => void
}) {
  const { open, ask } = useLinks()
  const both = mode === "changes"
  const box = useRef<HTMLDivElement>(null)
  const [picked, setPicked] = useState<Picked>()
  const [writing, setWritingState] = useState<Writing>(false)
  // Whether a comment is being written, for the page's events, which come
  // before the next render: focus in the field moves the selection away.
  const writingNow = useRef(false)
  const setWriting = (on: Writing) => {
    writingNow.current = !!on
    setWritingState(on)
  }
  const anchor = useRef<number | undefined>(undefined)
  const findRow = (no: number, side: "new" | "old") => rows.findIndex((r) => r.type !== "…" && (side === "old" ? r.type === "-" : r.type !== "-") && r.no === no)

  // read takes the lines the page's selection touches, if it lies here.
  const read = () => {
    if (writingNow.current) return
    const s = window.getSelection()
    if (!s || s.isCollapsed || !s.rangeCount || !box.current?.contains(s.anchorNode) || !box.current.contains(s.focusNode)) {
      setPicked(undefined)
      return
    }
    const a = rowOf(s.anchorNode)
    const b = rowOf(s.focusNode)
    if (a === undefined || b === undefined) return setPicked(undefined)
    const rects = s.getRangeAt(0).getClientRects()
    const last = rects[rects.length - 1] ?? s.getRangeAt(0).getBoundingClientRect()
    setPicked({ lo: Math.min(a, b), hi: Math.max(a, b), x: last.left, y: last.bottom })
  }

  // select puts the page's selection on whole lines, as if dragged.
  const select = (lo: number, hi: number) => {
    const text = (i: number) => box.current?.querySelector(`[data-row="${i}"] [data-text]`)
    const first = text(lo)
    const last = text(hi)
    if (!first || !last) return
    window.getSelection()?.setBaseAndExtent(first, 0, last, last.childNodes.length)
    read()
  }

  // Lines asked for are selected once they are drawn, and come into view.
  useEffect(() => {
    if (!initial) return
    const lo = findRow(initial.from, "new")
    const hi = findRow(initial.to, "new")
    if (lo < 0) return
    box.current?.querySelector(`[data-row="${lo}"]`)?.scrollIntoView({ block: "center" })
    const f = requestAnimationFrame(() => select(lo, hi >= 0 ? hi : lo))
    return () => cancelAnimationFrame(f)
    // once, for the lines the view was opened at
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  // The bar follows the selection; it goes when the selection does, but
  // not while a comment is being written.
  useEffect(() => {
    if (writing) return
    const onChange = () => {
      if (writingNow.current) return
      const s = window.getSelection()
      if (!s || s.isCollapsed) setPicked(undefined)
    }
    document.addEventListener("selectionchange", onChange)
    return () => document.removeEventListener("selectionchange", onChange)
  }, [writing])
  // It moves with the scroll.
  useEffect(() => {
    if (!picked || writing) return
    const onScroll = () => read()
    window.addEventListener("scroll", onScroll, true)
    return () => window.removeEventListener("scroll", onScroll, true)
    // read reads the live selection
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [picked, writing])

  const close = () => {
    setWriting(false)
    setPicked(undefined)
    window.getSelection()?.removeAllRanges()
  }
  // place is the picked lines as a note or a question names them.
  const place = () => {
    if (!picked) return
    const chosen = rows.slice(picked.lo, picked.hi + 1).filter((r) => r.type !== "…")
    if (!chosen.length) return
    const kept = chosen.filter((r) => r.type !== "-")
    const side: "new" | "old" = kept.length ? "new" : "old"
    const nums = (side === "new" ? kept : chosen).map((r) => r.no ?? 0).filter(Boolean)
    const mixed = mode === "changes" && chosen.some((r) => r.type !== " ")
    return {
      path,
      from: Math.min(...nums),
      to: Math.max(...nums),
      side,
      lang: mixed ? "diff" : lang,
      snippet: chosen.map((r) => (mixed ? `${r.type === "-" ? "-" : r.type === "+" ? "+" : " "}${r.text}` : r.text)).join("\n"),
    }
  }
  const makeNote = (text: string) => {
    const at = place()
    if (at) onNote({ ...at, text })
    close()
  }
  const makeQuestion = (text: string) => {
    const at = place()
    if (!at) return close()
    ask({ ...at, text }).then(close, () => {})
  }

  // The notes and the questions on a line: it is underlined, and under the
  // pointer, or with a click that selects nothing, shows them.
  const onRow = <T extends { side: "new" | "old"; from: number; to: number }>(list: T[], r: Row) =>
    r.type === "…" || r.no === undefined ? [] : list.filter((n) => (n.side === "old") === (r.type === "-") && r.no! >= n.from && r.no! <= n.to)
  const notesOn = (r: Row): (Note | AsideThread)[] => [...onRow(notes, r), ...onRow(asides, r)]
  const [peek, setPeek] = useState<{ ids: string[]; el: HTMLElement; held: boolean }>()
  const peekTimer = useRef<ReturnType<typeof setTimeout>>(undefined)
  useEffect(() => () => clearTimeout(peekTimer.current), [])
  // The notes open under their last line, so they cover none of theirs.
  const under = (on: (Note | AsideThread)[], el: HTMLElement) => {
    const last = Math.max(...on.map((n) => findRow(n.to, n.side)))
    return box.current?.querySelector<HTMLElement>(`[data-row="${last}"] [data-text]`) ?? el
  }
  const hoverNote = (on: (Note | AsideThread)[] | undefined, el?: HTMLElement) => {
    clearTimeout(peekTimer.current)
    if (peek?.held || writing) return
    peekTimer.current = setTimeout(() => setPeek(on?.length && el ? { ids: on.map((n) => n.id), el: under(on, el), held: false } : undefined), on ? 250 : 200)
  }
  const peeked = peek ? notes.filter((n) => peek.ids.includes(n.id)) : []
  const peekedAsides = peek ? asides.filter((t) => peek.ids.includes(t.id)) : []
  const hold = () => peek && setPeek({ ...peek, held: true })

  return (
    <div ref={box} className="mono pt-1 pb-2 leading-[1.6] [--pick-tint:color-mix(in_oklab,var(--foreground)_14%,transparent)] selection:bg-foreground/25" onMouseUp={() => setTimeout(read)} onKeyUp={read}>
      {rows.map((r, i) => {
        const spec = r.type !== "-" && r.type !== "…" ? importSpec.exec(r.text)?.[2] : undefined
        const target = spec ? resolveImport(path, spec, files) : undefined
        const inPick = picked && i >= picked.lo && i <= picked.hi && r.type !== "…"
        const on = notesOn(r)
        const gutter = (n: number | undefined, label: string) => (
          <span
            aria-label={n ? `${label} ${n}` : undefined}
            onMouseDown={(e) => {
              if (r.type === "…" || e.button !== 0) return
              e.preventDefault()
              const from = e.shiftKey && anchor.current !== undefined ? anchor.current : i
              if (!e.shiftKey) anchor.current = i
              select(Math.min(from, i), Math.max(from, i))
            }}
            className={cn("w-10 shrink-0 select-none pr-2 text-right tnum", r.type === "…" ? "text-transparent" : "cursor-pointer text-muted-foreground/60 hover:text-foreground")}
          >
            {n ?? ""}
          </span>
        )
        return (
          <div key={i}>
            <div
              data-row={i}
              className={cn(
                "flex px-2",
                r.type === "+" && "bg-diff-add-bg",
                r.type === "-" && "bg-diff-del-bg",
                r.type === "…" && "select-none text-muted-foreground",
                // A layer over the row's own ground, so diff lines show it too.
                inPick && writing && "bg-[linear-gradient(var(--pick-tint),var(--pick-tint))]",
              )}
            >
              {both && gutter(r.type === "-" ? r.no : r.old, "Line before")}
              {gutter(r.type === "-" ? (both ? undefined : r.no) : r.no, "Line")}
              {both && <span className={cn("w-4 shrink-0 select-none", r.type === "+" && "text-diff-add", r.type === "-" && "text-diff-del")}>{sign[r.type]}</span>}
              <span
                data-text
                onMouseEnter={on.length ? (e) => e.buttons === 0 && hoverNote(on, e.currentTarget) : undefined}
                onMouseLeave={on.length ? () => hoverNote(undefined) : undefined}
                onClick={on.length ? (e) => {
                  // A click that selects nothing keeps the notes open.
                  if (!window.getSelection()?.isCollapsed) return
                  clearTimeout(peekTimer.current)
                  setPeek({ ids: on.map((n) => n.id), el: under(on, e.currentTarget), held: true })
                } : undefined}
                className={cn("min-w-0 flex-1 whitespace-pre-wrap [overflow-wrap:anywhere]", r.type === "…" && "font-sans text-xs leading-[1.9]")}
              >
                <LineText
                  row={r}
                  mark={markOf(on, peek?.ids)}
                  link={spec && target ? { spec, open: () => open({ kind: "file", path: target }) } : undefined}
                />
              </span>
            </div>
          </div>
        )
      })}
      <Popover
        open={!!peek && peeked.length + peekedAsides.length > 0}
        onOpenChange={(o) => {
          if (!o) setPeek(undefined)
        }}
      >
        <PopoverAnchor virtualRef={{ current: peek?.el ?? null }} />
        <PopoverContent
          side="bottom"
          align="start"
          sideOffset={6}
          onOpenAutoFocus={(e) => e.preventDefault()}
          onMouseEnter={() => clearTimeout(peekTimer.current)}
          onMouseLeave={() => hoverNote(undefined)}
          className={cn("flex max-h-[70vh] flex-col gap-3 overflow-y-auto p-3 font-sans text-sm", peekedAsides.length ? "w-[28rem]" : "w-80")}
        >
          <NotePeek key={peek?.ids.join()} notes={peeked} stale={stale} onHold={hold} />
          <AsidePeek threads={peekedAsides} onHold={hold} onNote={onNote} />
        </PopoverContent>
      </Popover>
      {picked && (
        <FloatingBar
          key={`${picked.lo}-${picked.hi}`}
          at={picked}
          writing={writing}
          onComment={() => setWriting("comment")}
          onAsk={() => setWriting("ask")}
          onAdd={() => makeNote("")}
          onSave={writing === "ask" ? makeQuestion : makeNote}
          onClose={close}
        />
      )}
    </div>
  )
}

// FileView shows one file of the work tree, read-only, or what the run
// changed in it. The switch between the two is always there. Long lines
// wrap, so the file never scrolls sideways. Its controls (path, switch,
// info, pin) go into bar where one is given, a row its holder keeps in
// place; otherwise into a row of its own. A changed file can be marked as
// viewed, and steps lead to the changed files before and after it. Lines
// can be picked to comment on; focus picks some from the start.
export function FileView({ run, path, version, stat, patch, bar, viewed, steps, onKeep, files, focus, defaultMode = stat ? "changes" : "file" }: {
  run: string
  path: string
  version: number
  stat?: FileStat
  patch?: string
  bar?: HTMLElement | null
  viewed?: { on: boolean; set: (on: boolean) => void }
  steps?: { at: number; count: number; prev?: () => void; next?: () => void }
  // keeps the file open in a tab; left out where it already is one
  onKeep?: () => void
  // the files of the work tree, to follow imports
  files: Set<string>
  focus?: { from: number; to: number }
  defaultMode?: "file" | "changes"
}) {
  const links = useLinks()
  const [file, setFile] = useState<FileContent>()
  const [error, setError] = useState<string>()
  const [mode, setMode] = useState<"file" | "changes">(defaultMode)

  useEffect(() => {
    if (stat?.status === "deleted") return
    let alive = true
    setFile(undefined)
    api.file(run, path).then(
      (f) => alive && (setFile(f), setError(undefined)),
      (e) => alive && setError(e.message),
    )
    return () => {
      alive = false
    }
  }, [run, path, version, stat?.status])

  const lang = languageOf(path)
  const text = file && !file.binary ? file.text : undefined
  const tokens = useTokens(text, lang as BundledLanguage)
  const fileLines = useMemo(() => {
    if (text === undefined) return undefined
    const l = text.split("\n")
    if (l[l.length - 1] === "") l.pop()
    return l
  }, [text])
  const rows = useMemo<Row[] | undefined>(() => {
    if (mode === "changes") {
      if (!patch) return undefined
      // The file's tokens colour the lines it still has.
      return parsePatch(patch).map((l) => (l.type !== "-" && l.type !== "…" && l.no && fileLines?.[l.no - 1] === l.text ? { ...l, tokens: tokens?.[l.no - 1] } : l))
    }
    return fileLines?.map((t, i) => ({ type: " " as const, text: t, no: i + 1, tokens: tokens?.[i] }))
  }, [mode, patch, fileLines, tokens])

  const key = patchKey(path, patch)
  const notes = links.notes.filter((n) => n.path === path)
  const asides = links.asides.filter((t) => t.path === path)
  const { name, dir } = splitPath(path)

  let body: ReactNode
  if (rows) {
    body = (
      <Lines key={mode} rows={rows} path={path} lang={lang} mode={mode} notes={notes} asides={asides} stale={(n) => n.key !== key}
        files={files} initial={focus} onNote={(n) => links.addNote({ ...n, key })} />
    )
  } else if (mode === "changes") {
    body = stat?.binary ? <Empty title="A binary file">Its changes are not shown.</Empty>
      : <Empty title="No changes">The run has not changed this file since it started.</Empty>
  } else if (stat?.status === "deleted") body = <Empty title="The run deleted this file" />
  else if (error) body = <Empty title="This file cannot be shown">{error}</Empty>
  else if (!file) body = <Empty title="Loading" />
  else body = <p className="px-3 text-muted-foreground text-sm">A binary file; its content is not shown.</p>

  const controls = (
    <>
      <span className="mono flex min-w-48 flex-1 items-baseline" title={path}>
        {dir && <span className="min-w-0 truncate text-muted-foreground">{dir}/</span>}
        <span className="shrink-0 font-medium">{name}</span>
        {notes.length > 0 && <span className="ml-2 flex shrink-0 items-center gap-1 self-center font-sans text-muted-foreground text-xs" title="Notes that go with your next message"><MessageSquareIcon className="size-3" />{notes.length}</span>}
        {asides.length > 0 && <span className="ml-2 flex shrink-0 items-center gap-1 self-center font-sans text-muted-foreground text-xs" title="Questions asked on the side">{asides.some(asideWaiting) ? <LoaderCircleIcon className="size-3 animate-spin" /> : <MessageCircleQuestionIcon className="size-3" />}{asides.length}</span>}
      </span>
      <div className="ml-auto flex shrink-0 items-center gap-1">
        {viewed && (
          <label className="mr-1 flex cursor-pointer items-center gap-1.5 text-muted-foreground text-xs">
            <Checkbox checked={viewed.on} onCheckedChange={(v) => viewed.set(v === true)} aria-label={`Viewed ${path}`} />
            Viewed
          </label>
        )}
        {steps && (
          <span className="flex items-center">
            <IconButton label="Previous changed file" disabled={!steps.prev} className="size-7 [&_svg]:size-4" onClick={steps.prev}><ChevronUpIcon /></IconButton>
            <span className="min-w-9 text-center text-dim text-xs tnum">{steps.at > 0 ? `${steps.at}/${steps.count}` : steps.count}</span>
            <IconButton label="Next changed file" disabled={!steps.next} className="size-7 [&_svg]:size-4" onClick={steps.next}><ChevronDownIcon /></IconButton>
          </span>
        )}
        <Segmented
          label="Show"
          value={mode}
          onChange={setMode}
          options={[
            { value: "file", label: "File" },
            { value: "changes", label: "Changes" },
          ]}
        />
        <FileInfo path={path} stat={stat} file={file} />
        {onKeep && <IconButton label="Keep open in a tab" className="size-7 shrink-0 [&_svg]:size-3.5" onClick={onKeep}><PinIcon /></IconButton>}
      </div>
    </>
  )

  return (
    <div className="flex min-h-0 min-w-0 flex-1 flex-col">
      {bar ? createPortal(controls, bar) : <div className="flex min-h-10 shrink-0 flex-wrap items-center gap-x-2 gap-y-1 px-2.5 py-1">{controls}</div>}
      <div className="min-h-0 flex-1 overflow-y-auto pb-3">{body}</div>
    </div>
  )
}
