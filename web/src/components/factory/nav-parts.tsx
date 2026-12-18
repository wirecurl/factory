import type { ReactNode } from "react"
import { Link } from "wouter"

import { Popover, PopoverContent, PopoverDescription, PopoverHeader, PopoverTitle, PopoverTrigger } from "@/components/ui/popover"
import type { Run } from "@/lib/api"
import { runNote } from "@/lib/run-groups"
import { since } from "@/lib/since"
import { bucket, viewState } from "@/lib/states"
import { cn } from "@/lib/utils"

import { runTitle } from "./format"
import { StateMark } from "./glyph"

// The parts of the sidebar and of the navigation of Settings. They have no
// lines; groups are told apart by their labels, and the object that is open
// is filled and semibold.

export function Column({ label, title, lead, actions, live, footer, page, children }: {
  label: string
  title: string
  // before the title, such as the way back
  lead?: ReactNode
  actions?: ReactNode
  // whether the list is live, and one figure: a dot beside the title
  live?: { on: boolean; text: string }
  footer?: ReactNode
  // On a phone the list is the page: it has the whole width and the title
  // of a page, and scrolls as one with its head.
  page?: boolean
  children: ReactNode
}) {
  const head = (
    <div className={cn("flex shrink-0 items-center gap-0.5", page ? "h-14 pr-2 pl-4" : "h-15 pt-2 pr-3", !page && (lead ? "pl-2.5" : "pl-5"))}>
      {lead}
      <h2 className={cn("min-w-0 truncate font-semibold tracking-[-.01em]", page ? "text-[28px] leading-9" : "text-[17px]")}>{title}</h2>
      {live && <LiveDot {...live} />}
      <span className="flex-1" />
      {actions}
    </div>
  )
  if (page) {
    return (
      <div className="flex min-w-0 flex-1 flex-col">
        {head}
        <nav aria-label={label} className="flex flex-col gap-3 px-1 pt-1 pb-6">{children}</nav>
      </div>
    )
  }
  return (
    <aside aria-label={label} className="flex w-(--w-nav2) shrink-0 flex-col bg-nav2">
      {head}
      <nav aria-label={label} className="flex min-h-0 flex-1 flex-col gap-2.5 overflow-y-auto px-2.5 pt-2 pb-4">{children}</nav>
      {footer}
    </aside>
  )
}

// LiveDot says whether the list follows the server: a small quiet dot while
// it does, a ring while it does not. What it stands for is in its popover.
export function LiveDot({ on, text }: { on: boolean; text: string }) {
  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          aria-label={on ? `Live, ${text}` : text}
          className="group/live flex size-3.5 shrink-0 -translate-y-1 cursor-pointer items-center justify-center rounded-full outline-none focus-visible:outline-2 focus-visible:outline-ring"
        >
          <span
            aria-hidden
            className={cn(
              "size-1.5 rounded-full transition-colors duration-(--duration-quick)",
              on ? "bg-dim group-hover/live:bg-muted-foreground group-aria-expanded/live:bg-foreground" : "shadow-[inset_0_0_0_1px_var(--dim)] group-hover/live:shadow-[inset_0_0_0_1px_var(--muted-foreground)]",
            )}
          />
        </button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-64">
        <PopoverHeader>
          <PopoverTitle>{on ? "Live" : "Not connected"}</PopoverTitle>
          <PopoverDescription>
            {on ? `${text[0].toUpperCase()}${text.slice(1)}. The list follows the server as things change.` : "The list shows what was known last, until the server answers again."}
          </PopoverDescription>
        </PopoverHeader>
      </PopoverContent>
    </Popover>
  )
}

export function Group({ label, count, hint, children }: { label: string; count?: number; hint?: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-px">
      <h3 className="flex items-baseline gap-2 px-2.5 py-1.5 max-md:px-3">
        <span className="label truncate">{label}</span>
        {count !== undefined && <span className="text-dim text-xs tnum">{count}</span>}
        {hint && <span className="ml-auto truncate text-dim text-xs">{hint}</span>}
      </h3>
      {children}
    </section>
  )
}

// Item is one object of a list: its name, one line about it, and a short
// fact on the right. The name is semibold where the object is open or needs
// the user, regular where it rests.
export function Item({ href, on, mark, title, note, meta, weight = "medium", tip, external }: {
  href: string
  on?: boolean
  mark?: ReactNode
  title: string
  note?: string
  meta?: ReactNode
  weight?: "regular" | "medium" | "semibold"
  tip?: string
  external?: boolean
}) {
  // On the near-white of the light theme the selection takes the soft
  // grey of inputs; --accent there reads as a block.
  const className = cn(
    "flex items-start gap-2.5 rounded-[14px] px-2.5 py-1.75 transition-colors duration-(--duration-quick) hover:bg-secondary/60 active:bg-secondary dark:hover:bg-accent/60 dark:active:bg-accent max-md:px-3 max-md:py-2.5",
    on && "bg-secondary hover:bg-secondary dark:bg-accent dark:hover:bg-accent",
  )
  const body = (
    <>
      {mark}
      <span className="flex min-w-0 flex-1 flex-col">
        <span className={cn("truncate", on || weight === "semibold" ? "font-semibold" : weight === "medium" && "font-medium")}>{title}</span>
        {note && <span className="note truncate">{note}</span>}
      </span>
      {meta !== undefined && <span className="shrink-0 text-dim text-xs leading-5 tnum">{meta}</span>}
    </>
  )
  if (external) return <a href={href} target="_blank" rel="noreferrer" title={tip} className={className}>{body}</a>
  return <Link href={href} aria-current={on ? "page" : undefined} title={tip} className={className}>{body}</Link>
}

// RunItem is a run in a list of the sidebar: its state, title and what
// else the list can say about it.
export function RunItem({ run, on }: { run: Run; on: boolean }) {
  const state = viewState(run)
  const b = bucket(run)
  return (
    <Item
      href={`/runs/${run.id}`}
      on={on}
      mark={<StateMark state={state} className={b === "needs-you" ? "text-foreground" : undefined} />}
      title={runTitle(run)}
      note={runNote(run)}
      meta={since(run.updated)}
      weight={b === "needs-you" ? "semibold" : state === "sleeping" || state === "expired" ? "regular" : "medium"}
      tip={`${runTitle(run)} · ${run.owner}`}
    />
  )
}
