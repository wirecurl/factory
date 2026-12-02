import { createContext, useCallback, useContext, useMemo, useState, type MouseEvent, type ReactNode } from "react"
import { MessageSquareIcon, TextQuoteIcon, XIcon } from "lucide-react"
import { Link } from "wouter"

import { MessageResponse } from "@/components/ai-elements/message"
import { HoverCard, HoverCardContent, HoverCardTrigger } from "@/components/ui/hover-card"

import type { AsideQuestion } from "@/lib/api"
import { findRefs, lineLabel, linkifyMarkdown, parseRefHref, refHref, resolvePath, splitLinks, type Known, type Note, type Ref, type Touch } from "@/lib/refs"
import type { AsideThread } from "@/lib/run-view"
import { cn } from "@/lib/utils"

import { splitPath } from "./format"

// Where the code view is asked to go: a file, perhaps lines of it, and
// whether to show the file or its changes. at tells one ask from the next.
export interface CodeTarget {
  path: string
  from?: number
  to?: number
  mode?: "file" | "changes"
  at: number
}

// Links joins a run's conversation, its code and the composer: what the
// run knows to make links, going to a place in the code or the
// conversation, and the notes on lines that go with the next message.
export interface Links {
  known: Known
  open: (ref: Ref, mode?: "file" | "changes") => void
  touches: Map<string, Touch[]>
  jump: (key: string) => void
  notes: Note[]
  addNote: (n: Omit<Note, "id">) => void
  updateNote: (id: string, text: string) => void
  removeNote: (id: string) => void
  clearNotes: () => void
  // questions about lines, answered on the side, and how to ask one
  asides: AsideThread[]
  ask: (q: AsideQuestion) => Promise<void>
}

const empty: Links = {
  known: { files: new Set() },
  open: () => {},
  touches: new Map(),
  jump: () => {},
  notes: [],
  addNote: () => {},
  updateNote: () => {},
  removeNote: () => {},
  clearNotes: () => {},
  asides: [],
  ask: async () => {},
}

const LinksContext = createContext<Links>(empty)
export const LinksProvider = LinksContext.Provider
export function useLinks() {
  return useContext(LinksContext)
}

// useNotes keeps a run's notes in this browser until they are sent.
export function useNotes(run: string) {
  const key = `factory.notes.${run}`
  const read = (): Note[] => {
    try {
      const v = JSON.parse(localStorage.getItem(key) ?? "[]")
      return Array.isArray(v) ? v : []
    } catch {
      return []
    }
  }
  const [state, setState] = useState(() => ({ key, notes: read() }))
  // Another run's notes are read when the run changes.
  const notes = state.key === key ? state.notes : read()
  const save = useCallback(
    (change: (n: Note[]) => Note[]) =>
      setState((s) => {
        const next = change(s.key === key ? s.notes : read())
        localStorage.setItem(key, JSON.stringify(next))
        return { key, notes: next }
      }),
    // read depends on key only
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [key],
  )
  return {
    notes,
    addNote: (n: Omit<Note, "id">) => save((all) => [...all, { ...n, id: `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}` }]),
    updateNote: (id: string, text: string) => save((all) => all.map((n) => (n.id === id ? { ...n, text } : n))),
    removeNote: (id: string) => save((all) => all.filter((n) => n.id !== id)),
    clearNotes: () => save(() => []),
  }
}

const linkClass = "cursor-pointer underline decoration-dotted decoration-from-font underline-offset-2 hover:decoration-solid"

// RefLink is a reference in text: inside the app it goes to the place,
// outside it opens a new tab.
export function RefLink({ refTo, url, children, className }: { refTo?: Ref; url?: string; children: ReactNode; className?: string }) {
  const links = useLinks()
  if (url) return <a href={url} target="_blank" rel="noreferrer" className={cn(linkClass, className)}>{children}</a>
  // Another run is a page of the app.
  if (refTo?.kind === "run") return <Link href={refHref(refTo)} className={cn(linkClass, className)}>{children}</Link>
  const go = (e: MouseEvent) => {
    e.preventDefault()
    if (refTo) links.open(refTo)
  }
  return <a href={refTo ? refHref(refTo) : undefined} onClick={go} className={cn(linkClass, className)}>{children}</a>
}

// MarkdownLink takes the place of links in the agent's messages: the
// references made by linkifyMarkdown stay in the app.
export function MarkdownLink({ href, children }: { href?: string; children?: ReactNode }) {
  // The markdown's sanitizer prefixes links within the page.
  const ref = href ? parseRefHref(sameApp(href.replace(/^#user-content-/, "#"))) : undefined
  if (ref) return <RefLink refTo={ref}>{children}</RefLink>
  return <a href={href} target="_blank" rel="noreferrer" className={linkClass}>{children}</a>
}
export const markdownLinks = { a: MarkdownLink }

// AgentText is what an agent wrote, as markdown, with the paths, lines and
// other references it names as links.
export function AgentText({ text, animating = false }: { text: string; animating?: boolean }) {
  const { known } = useLinks()
  const linked = useMemo(() => linkifyMarkdown(text, known), [text, known])
  return <MessageResponse isAnimating={animating} components={markdownLinks}>{linked}</MessageResponse>
}

// sameApp makes a full address of this app a path, as links to other runs
// are kept.
function sameApp(href: string): string {
  try {
    const u = new URL(href, window.location.origin)
    return u.origin === window.location.origin && !href.startsWith("#") ? u.pathname : href
  } catch {
    return href
  }
}

// LinkedText shows plain text with its references as links. Inline code
// that is a reference as a whole becomes one too.
export function LinkedText({ text }: { text: string }) {
  const out: ReactNode[] = []
  const parts = splitLinks(text)
  parts.forEach((part, i) => {
    if (!("href" in part)) {
      // Where another run's work is, written for the agent after its link,
      // is muted.
      const before = parts[i - 1]
      const afterRun = !!before && "href" in before && parseRefHref(before.href)?.kind === "run"
      const note = afterRun ? /^ \(another run: [^)]*\)/.exec(part.text)?.[0] : undefined
      if (note) out.push(<span key={`${i}n`} className="text-muted-foreground">{note}</span>)
      out.push(<PlainLinked key={i} text={note ? part.text.slice(note.length) : part.text} />)
      return
    }
    const ref = parseRefHref(part.href)
    if (ref) out.push(<RefLink key={i} refTo={ref}>{part.text}</RefLink>)
    else if (/^https?:\/\//.test(part.href)) out.push(<RefLink key={i} url={part.href}>{part.text}</RefLink>)
    else out.push(<span key={i}>[{part.text}]({part.href})</span>)
  })
  return <>{out}</>
}

function PlainLinked({ text }: { text: string }) {
  const { known } = useLinks()
  const parts: ReactNode[] = []
  let i = 0
  for (const piece of text.split(/(`[^`\n]+`)/)) {
    if (piece.startsWith("`") && piece.endsWith("`") && piece.length > 2) {
      const inner = piece.slice(1, -1)
      const hit = findRefs(inner, known).find((r) => r.start === 0 && r.end === inner.length)
      const code = <code className="rounded-sm bg-background/60 px-1 font-mono text-[0.9em]">{inner}</code>
      parts.push(hit ? <RefLink key={i++} refTo={hit.ref} url={hit.url}>{code}</RefLink> : <span key={i++}>{code}</span>)
      continue
    }
    let at = 0
    for (const r of findRefs(piece, known)) {
      parts.push(piece.slice(at, r.start))
      parts.push(<RefLink key={i++} refTo={r.ref} url={r.url}>{r.text}</RefLink>)
      at = r.end
    }
    parts.push(piece.slice(at))
  }
  return <>{parts}</>
}

// MessageText is what a person wrote: text with its references as links,
// and the code blocks of notes on lines as small blocks.
export function MessageText({ text, className }: { text: string; className?: string }) {
  const blocks = text.split(/^(```|~~~~)[\w-]*\n([\s\S]*?)\n\1$/m)
  const out: ReactNode[] = []
  for (let i = 0; i < blocks.length; i += 3) {
    if (blocks[i].trim()) out.push(<p key={i} className="whitespace-pre-wrap text-pretty"><LinkedText text={blocks[i].replace(/^\n+|\n+$/g, "")} /></p>)
    if (i + 2 < blocks.length) out.push(<pre key={i + 2} className="mono max-h-40 overflow-auto rounded-[10px] bg-background/60 px-3 py-2 text-xs">{blocks[i + 2]}</pre>)
  }
  return <div className={cn("flex flex-col gap-2", className)}>{out}</div>
}

// NotePills shows, inside the composer, the notes that go with the next
// message: one pill for each, with its place. A pill leads back to its
// lines; held under the pointer it shows the comment and the lines.
export function NotePills() {
  const { notes, open, removeNote, known } = useLinks()
  if (notes.length === 0) return null
  return (
    <ul aria-label="Notes on the code that go with the message" className="flex flex-wrap gap-1.5">
      {notes.map((n) => {
        const said = n.text.trim()
        const gone = known.files.size > 0 && !known.files.has(n.path) && !resolvePath(n.path, known.files)
        const Icon = said ? MessageSquareIcon : TextQuoteIcon
        return (
          <li key={n.id}>
            <HoverCard openDelay={250} closeDelay={80}>
              <HoverCardTrigger asChild>
                <span className="group/pill inline-flex h-7 max-w-64 items-center rounded-full bg-secondary text-sm dark:bg-accent">
                  <button
                    type="button"
                    onClick={() => open({ kind: "file", path: n.path, from: n.from, to: n.to }, n.side === "old" ? "changes" : undefined)}
                    className="flex min-w-0 cursor-pointer items-center gap-1.5 py-1 pl-2.5"
                  >
                    <Icon className="size-3.5 shrink-0 text-muted-foreground" />
                    <span className={cn("truncate", gone && "line-through")}>{splitPath(n.path).name}</span>
                    <span className="-ml-1.5 shrink-0 text-muted-foreground tnum">:{lineLabel(n)}</span>
                  </button>
                  <button
                    type="button"
                    aria-label={`Remove the note on ${splitPath(n.path).name} ${lineLabel(n)}`}
                    onClick={() => removeNote(n.id)}
                    className="mr-1 ml-0.5 flex size-5 shrink-0 cursor-pointer items-center justify-center rounded-full text-muted-foreground hover:bg-foreground/10 hover:text-foreground"
                  >
                    <XIcon className="size-3" />
                  </button>
                </span>
              </HoverCardTrigger>
              <HoverCardContent align="start" side="top" className="flex w-96 flex-col gap-2 p-3 text-sm">
                <span className="truncate text-muted-foreground text-xs" title={n.path}>
                  {n.path} · {n.side === "old" ? "removed lines" : "lines"} {lineLabel(n)}{gone && " · the file is gone"}
                </span>
                {said && <p className="whitespace-pre-wrap">{n.text.trim()}</p>}
                <pre className="mono max-h-36 overflow-hidden rounded-[10px] bg-secondary px-2.5 py-2 text-xs dark:bg-background/60">{n.snippet}</pre>
                {!said && <span className="text-dim text-xs">The lines go as they are, without a comment.</span>}
              </HoverCardContent>
            </HoverCard>
          </li>
        )
      })}
    </ul>
  )
}
