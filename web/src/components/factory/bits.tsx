// Small building blocks every screen shares. They carry the rules of
// the design so that screens stay plain layout: boxes are borderless fills on
// the content ground with 18px corners, what you click is a pill, list rows
// are 46px, meters are an ink fill on a quiet track, section labels are 13px
// medium and muted. See design/factory-ui-e/SPEC.md.

import { useCallback, useEffect, useLayoutEffect, useRef, useState, type ComponentProps, type ReactNode } from "react"
import { Link } from "wouter"
import { ChevronRightIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { columns } from "@/hooks/use-layout"
import { cn } from "@/lib/utils"

export function SectionLabel({ className, ...props }: ComponentProps<"h2">) {
  return <h2 className={cn("font-medium text-muted-foreground text-sm", className)} {...props} />
}

// Count is the number beside a label that counts what needs the user: a
// plain figure in full ink, no badge around it.
export function Count({ n, className }: { n: number; className?: string }) {
  return (
    <span key={n} className={cn("inline-block animate-pop font-semibold text-signal-text tnum", className)}>
      {n}
    </span>
  )
}

export function Kbd({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <kbd className={cn("inline-flex h-5 min-w-5 items-center justify-center rounded-[6px] px-1.25 font-medium font-sans text-[11px] leading-none opacity-60 shadow-[inset_0_0_0_1px_currentColor]", className)}>
      {children}
    </kbd>
  )
}

// IconButton is an action without words: 32px, with a tooltip that names it
// and its shortcut. Actions are icon buttons; text stays on the one primary
// action of a page.
export function IconButton({ label, keys, className, children, ...props }: ComponentProps<typeof Button> & { label: string; keys?: string }) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Button variant="ghost" size="icon" aria-label={label} className={cn("rounded-[10px]", className)} {...props}>
          {children}
        </Button>
      </TooltipTrigger>
      <TooltipContent sideOffset={6}>
        {label}
        {keys && <kbd data-slot="kbd" className="font-sans opacity-70">{keys}</kbd>}
      </TooltipContent>
    </Tooltip>
  )
}

export function Avatar({ name, className }: { name?: string; className?: string }) {
  return (
    <span
      title={name}
      className={cn("inline-flex size-6 shrink-0 items-center justify-center rounded-full bg-accent font-semibold text-[10px] uppercase tracking-[.02em]", className)}
    >
      {(name || "?").slice(0, 2)}
    </span>
  )
}

// Meter is a usage or load bar: an ink fill on a quiet track.
export function Meter({ value, className }: { value: number; className?: string }) {
  const p = Math.max(0, Math.min(100, value))
  return (
    <span className={cn("block h-1.5 min-w-0 overflow-hidden rounded-full bg-track", className)}>
      <i className={cn("block h-full rounded-full transition-[width,background-color] duration-500 ease-(--ease-out-soft)", "bg-foreground")} style={{ width: `${p}%` }} />
    </span>
  )
}

// LabeledMeter is a meter with its name and value above it, and an optional
// line below.
export function LabeledMeter({ label, value, note, className }: { label: string; value: number; note?: string; className?: string }) {
  return (
    <span className={cn("flex flex-col gap-1.5", className)}>
      <span className="flex justify-between text-xs">
        <span className="text-muted-foreground">{label}</span>
        <span className="tnum">{Math.round(value)}%</span>
      </span>
      <Meter value={value} />
      {note && <span className="text-muted-foreground text-xs tnum">{note}</span>}
    </span>
  )
}

// ListCard holds list rows in a borderless box. Nothing parts the rows but
// their height; the row under the pointer is filled.
export function ListCard({ className, ...props }: ComponentProps<"div">) {
  return <div className={cn("overflow-hidden rounded-box bg-card py-1", className)} {...props} />
}

const rowClass = "flex min-h-(--row-h) w-full items-center gap-3 px-4 py-2.5 text-left transition-colors duration-(--duration-quick)"

// Row is one line of a list card. With href it is a link, with onClick a
// button, otherwise plain.
export function Row({
  href,
  onClick,
  className,
  children,
}: {
  href?: string
  onClick?: () => void
  className?: string
  children: ReactNode
}) {
  if (href) {
    return (
      <Link href={href} className={cn(rowClass, "hover:bg-muted", className)}>
        {children}
      </Link>
    )
  }
  if (onClick) {
    return (
      <button type="button" onClick={onClick} className={cn(rowClass, "cursor-pointer hover:bg-muted", className)}>
        {children}
      </button>
    )
  }
  return <div className={cn(rowClass, className)}>{children}</div>
}

// RowText is the name and one secondary line on the left of a row.
export function RowText({ title, sub, className, strong = true }: { title: ReactNode; sub?: ReactNode; className?: string; strong?: boolean }) {
  return (
    <span className={cn("flex min-w-0 flex-1 flex-col", className)}>
      <span className={cn("truncate", strong && "font-medium")}>{title}</span>
      {sub && <span className="truncate text-muted-foreground text-sm">{sub}</span>}
    </span>
  )
}

// Segmented is a track with one selected segment. The selection
// slides from one segment to the next.
export function Segmented<T extends string>({
  value,
  onChange,
  options,
  className,
  label,
  size = "default",
}: {
  value: T
  onChange: (v: T) => void
  options: { value: T; label: ReactNode; count?: number }[]
  className?: string
  label?: string
  size?: "default" | "sm"
}) {
  const track = useRef<HTMLDivElement>(null)
  const buttons = useRef(new Map<string, HTMLButtonElement>())
  const [mark, setMark] = useState<{ left: number; top: number; width: number; height: number }>()
  const [moved, setMoved] = useState(false)
  const measure = useCallback(() => {
    const el = buttons.current.get(value)
    setMark(el ? { left: el.offsetLeft, top: el.offsetTop, width: el.offsetWidth, height: el.offsetHeight } : undefined)
  }, [value])
  useLayoutEffect(measure, [measure, options.length, options.map((o) => o.count).join()])
  useEffect(() => {
    const el = track.current
    if (!el) return
    const ro = new ResizeObserver(measure)
    ro.observe(el)
    return () => ro.disconnect()
  }, [measure])
  // The first placement does not slide in from nowhere.
  useEffect(() => {
    if (mark && !moved) requestAnimationFrame(() => setMoved(true))
  }, [mark, moved])
  return (
    <div ref={track} role="tablist" aria-label={label} className={cn("relative inline-flex flex-wrap rounded-full bg-muted", size === "sm" ? "gap-0.5 p-[3px]" : "gap-1 p-1", className)}>
      {mark && (
        <span
          aria-hidden
          style={{ left: mark.left, top: mark.top, width: mark.width, height: mark.height }}
          className={cn(
            "absolute rounded-full bg-background shadow-[0_1px_2px_oklch(0_0_0/.12)] dark:bg-accent dark:shadow-[inset_0_1px_0_oklch(1_0_0/.06)]",
            moved && "transition-[left,top,width,height] duration-(--duration-base) ease-(--ease-out-soft)",
          )}
        />
      )}
      {options.map((o) => (
        <button
          key={o.value}
          ref={(el) => {
            if (el) buttons.current.set(o.value, el)
            else buttons.current.delete(o.value)
          }}
          type="button"
          role="tab"
          aria-selected={o.value === value}
          onClick={() => onChange(o.value)}
          className={cn(
            "relative inline-flex cursor-pointer items-center gap-1.5 whitespace-nowrap rounded-full font-medium text-muted-foreground transition-colors duration-(--duration-quick) hover:text-foreground",
            size === "sm" ? "h-6 px-3 text-xs" : "h-8 px-4 text-sm",
            o.value === value && "text-foreground",
          )}
        >
          {o.label}
          {o.count !== undefined && <span className="opacity-60 tnum">{o.count}</span>}
        </button>
      ))}
    </div>
  )
}

// Reveal opens and closes its content by growing in height. The content is
// made the first time it opens and kept after.
export function Reveal({ open, children, className }: { open: boolean; children: ReactNode; className?: string }) {
  const [seen, setSeen] = useState(open)
  useEffect(() => {
    if (open) setSeen(true)
  }, [open])
  return (
    <div
      inert={!open}
      className={cn(
        "grid transition-[grid-template-rows,opacity] duration-(--duration-base) ease-(--ease-out-soft)",
        open ? "grid-rows-[1fr] opacity-100" : "grid-rows-[0fr] opacity-0",
        className,
      )}
    >
      <div className="min-h-0 overflow-hidden">{seen && children}</div>
    </div>
  )
}

// Page is the scrolling content of a page: one column with a measure, in
// the middle of its area on every page, also beside the navigation of the
// settings. The area that scrolls spans the whole space, so the scroll bar
// sits at the edge.
// Page is the scrolling content of a page. bar, such as a SaveBar, stays at
// the bottom of the view: below short content, over long content. On a
// phone the document scrolls instead, so the browser can hide its bars.
export function Page({ width = columns.page, className, bar, children }: { width?: string; className?: string; bar?: ReactNode; children: ReactNode }) {
  return (
    <div className="flex h-full min-w-0 flex-1 flex-col overflow-y-auto overscroll-contain max-md:h-auto max-md:overflow-visible">
      <div className={cn("mx-auto flex w-full shrink-0 grow flex-col gap-6 px-8 pt-8 pb-16 max-md:gap-5 max-md:px-4 max-md:pt-1 max-md:pb-10", width, className)}>{children}</div>
      {bar}
    </div>
  )
}

// SaveBar holds the one primary action of a form page. It rises once
// something is changed and stays in view while one scrolls, so the way to
// keep a change is always where the change was made; a disabled button in
// the header said neither that there was something to save nor where. ⌘S
// saves, and closing or reloading the browser page asks first.
export function SaveBar({ changed, saving, disabled, onSave, onDiscard, label = "Save changes", note = "Unsaved changes" }: {
  changed: boolean
  saving?: boolean
  // the change cannot be saved as it is, e.g. a name is missing
  disabled?: boolean
  onSave: () => void
  onDiscard: () => void
  label?: string
  note?: ReactNode
}) {
  const blocked = !!saving || !!disabled
  useEffect(() => {
    if (!changed) return
    const onKey = (e: KeyboardEvent) => {
      if (!(e.metaKey || e.ctrlKey) || e.key.toLowerCase() !== "s") return
      e.preventDefault()
      if (!blocked) onSave()
    }
    const onLeave = (e: BeforeUnloadEvent) => e.preventDefault()
    window.addEventListener("keydown", onKey)
    window.addEventListener("beforeunload", onLeave)
    return () => {
      window.removeEventListener("keydown", onKey)
      window.removeEventListener("beforeunload", onLeave)
    }
  }, [changed, blocked, onSave])
  if (!changed) return null
  return (
    <div className="pointer-events-none sticky bottom-0 z-20 flex shrink-0 justify-center px-8 pb-5 max-md:bottom-(--dock,0px) max-md:px-3 max-md:pb-3">
      <div
        role="region"
        aria-label="Unsaved changes"
        className="pointer-events-auto flex animate-in items-center gap-1 rounded-full bg-secondary py-1.5 pr-1.5 pl-5 max-md:w-full max-md:pl-4 shadow-[0_10px_30px_-6px_rgb(0_0_0/.45)] duration-(--duration-quick) fade-in-0 slide-in-from-bottom-3"
      >
        <span className="mr-2 truncate text-muted-foreground text-sm">{note}</span>
        <Button variant="ghost" className="hover:bg-accent" onClick={onDiscard} disabled={saving}>Discard</Button>
        <Button onClick={onSave} disabled={blocked}>
          {saving ? "Saving…" : label}
          <Kbd className="ml-0.5 max-md:hidden">⌘S</Kbd>
        </Button>
      </div>
    </div>
  )
}

// PageHeader is a page title (22px) with one muted sentence, and on the
// right the page's icon actions and at most one primary action.
export function PageHeader({ title, sub, action, back, badge }: { title: ReactNode; sub?: ReactNode; action?: ReactNode; back?: ReactNode; badge?: ReactNode }) {
  return (
    <header className="flex flex-wrap items-start gap-3">
      <div className="flex min-w-50 flex-1 flex-col gap-1">
        {back}
        <div className="flex min-w-0 items-center gap-3 max-md:flex-wrap max-md:gap-y-1.5">
          <h1 className="min-w-0 truncate font-semibold text-[22px] leading-8 tracking-[-.01em] max-md:whitespace-normal max-md:text-[28px] max-md:leading-9 max-md:[overflow-wrap:anywhere]">{title}</h1>
          {badge}
        </div>
        {sub && <p className="text-muted-foreground text-sm text-pretty">{sub}</p>}
      </div>
      {action && <div className="flex shrink-0 items-center gap-1.5 pt-0.5">{action}</div>}
    </header>
  )
}

// Box is a borderless box on the content ground: the one way content is
// grouped. Nothing inside it is parted by lines, only by space.
export function Box({ className, ...props }: ComponentProps<"section">) {
  return <section className={cn("flex min-w-0 flex-col gap-3 rounded-box bg-card p-4", className)} {...props} />
}

// BoxHead names a box: its icon and title, a quiet note on the right, and
// a chevron when the whole head leads to the page behind it.
export function BoxHead({ icon, title, note, href }: { icon?: ReactNode; title: ReactNode; note?: ReactNode; href?: string }) {
  const inner = (
    <>
      {icon && <span aria-hidden className="flex shrink-0 text-muted-foreground [&_svg]:size-4">{icon}</span>}
      <h2 className={cn("min-w-0 flex-1 truncate font-semibold text-[15px]", note && "max-md:flex-none")}>{title}</h2>
      {note && <span className="shrink-0 truncate text-dim text-[12.5px] max-md:min-w-0 max-md:flex-1 max-md:shrink max-md:text-right">{note}</span>}
      {href && <ChevronRightIcon aria-hidden className="size-4 shrink-0 text-muted-foreground" />}
    </>
  )
  return href ? (
    <Link href={href} className="-mx-2 -my-1 flex min-w-0 items-center gap-2.5 rounded-[12px] px-2 py-1 transition-colors duration-(--duration-quick) hover:bg-accent">{inner}</Link>
  ) : (
    <div className="flex min-w-0 items-center gap-2.5">{inner}</div>
  )
}

// SettingRow is one setting in a box: its name and a one-line explanation
// on the left, the control on the right.
export function SettingRow({ label, note, children, className }: { label: ReactNode; note?: ReactNode; children?: ReactNode; className?: string }) {
  return (
    // On a phone a control that leaves its name less than half the row
    // moves under it.
    <div className={cn("flex min-h-11 items-center gap-4 max-md:flex-wrap max-md:gap-y-2", className)}>
      <div className="flex min-w-0 flex-1 flex-col max-md:min-w-[55%]">
        <span className="font-medium">{label}</span>
        {note && <span className="text-[12.5px] text-dim leading-4.5">{note}</span>}
      </div>
      {children !== undefined && <div className="flex shrink-0 items-center max-md:ml-auto max-md:max-w-full">{children}</div>}
    </div>
  )
}

export function Empty({ title, children, className }: { title: string; children?: ReactNode; className?: string }) {
  return (
    <div className={cn("flex flex-col items-center gap-1 px-6 py-12 text-center", className)}>
      <p className="font-medium">{title}</p>
      {children && <p className="max-w-md text-balance text-muted-foreground text-sm">{children}</p>}
    </div>
  )
}

// Tag is a neutral label for ports and the like; selected is ink.
export function Tag({ selected, className, ...props }: ComponentProps<"button"> & { selected?: boolean }) {
  return (
    <button
      type="button"
      className={cn(
        "inline-flex h-6 cursor-pointer items-center gap-1.5 whitespace-nowrap rounded-full px-2.5 font-medium text-xs leading-none transition-colors duration-(--duration-quick)",
        selected ? "bg-foreground text-background" : "bg-muted text-muted-foreground hover:text-foreground",
        className,
      )}
      {...props}
    />
  )
}

// Facts is a two-column list of labels and values, as in popovers.
export function Facts({ items, className }: { items: [string, ReactNode][]; className?: string }) {
  return (
    <dl className={cn("grid grid-cols-[96px_minmax(0,1fr)] gap-y-2 text-sm", className)}>
      {items.map(([k, v]) => (
        <div key={k} className="contents">
          <dt className="text-muted-foreground">{k}</dt>
          <dd className="min-w-0 truncate">{v}</dd>
        </div>
      ))}
    </dl>
  )
}

export function DiffCount({ add, del, className }: { add: number; del: number; className?: string }) {
  return (
    <span className={cn("whitespace-nowrap tnum", className)}>
      <span className="text-diff-add">+{add}</span> <span className="text-diff-del">−{del}</span>
    </span>
  )
}

// Chip is a small outlined label beside a name: a pull request number,
// "new", "default". It says something; it is not clicked.
export function Chip({ className, ...props }: ComponentProps<"span">) {
  return <span className={cn("inline-flex h-4.5 shrink-0 items-center rounded-full border border-input px-1.5 text-[11px] text-muted-foreground leading-none tnum", className)} {...props} />
}

// MiniMeter is a meter the height of a hairline, for single lines.
export function MiniMeter({ value, className }: { value: number; className?: string }) {
  const p = Math.max(0, Math.min(100, value))
  return (
    <span className={cn("block h-1 overflow-hidden rounded-full bg-track", className)}>
      <i className={cn("block h-full rounded-full transition-[width,background-color] duration-500 ease-(--ease-out-soft)", "bg-foreground")} style={{ width: `${p}%` }} />
    </span>
  )
}

// Field is a labelled input of a form, with a hint below it.
export function Field({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
  return (
    <label className="flex flex-col gap-1.5 text-sm">
      <span className="font-medium">{label}</span>
      {children}
      {hint && <span className="text-muted-foreground text-xs">{hint}</span>}
    </label>
  )
}
