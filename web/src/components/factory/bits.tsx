// Small building blocks every screen shares. They carry the rules of
// design/DESIGN.md so that screens stay plain layout: list rows are 56px with
// hairlines, meters are grey and turn ink from 90%, section labels are 13px
// medium and muted.

import { useCallback, useEffect, useLayoutEffect, useRef, useState, type ComponentProps, type ReactNode } from "react"
import { Link } from "wouter"

import { columns, useLayout } from "@/hooks/use-layout"
import { cn } from "@/lib/utils"

export function SectionLabel({ className, ...props }: ComponentProps<"h2">) {
  return <h2 className={cn("font-medium text-muted-foreground text-sm", className)} {...props} />
}

// Count is the small filled pill that counts what needs the user.
export function Count({ n, className }: { n: number; className?: string }) {
  return (
    <span key={n} className={cn("inline-flex h-4.5 animate-pop items-center rounded-full bg-signal px-1.75 font-semibold text-[11px] text-signal-foreground leading-none tnum", className)}>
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

// Meter is a usage or load bar. Grey, full ink from 90%.
export function Meter({ value, className }: { value: number; className?: string }) {
  const p = Math.max(0, Math.min(100, value))
  return (
    <span className={cn("block h-1.5 min-w-0 overflow-hidden rounded-[3px] bg-accent", className)}>
      <i className={cn("block h-full rounded-[3px] transition-[width,background-color] duration-500 ease-(--ease-out-soft)", p >= 90 ? "bg-foreground" : "bg-muted-foreground")} style={{ width: `${p}%` }} />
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

export function Ring({ value, className }: { value: number; className?: string }) {
  const p = Math.max(0, Math.min(100, value))
  return (
    <svg viewBox="0 0 36 36" aria-hidden className={cn("size-7 shrink-0 -rotate-90", p >= 90 ? "text-foreground" : "text-muted-foreground", className)}>
      <circle cx="18" cy="18" r="15.9155" fill="none" strokeWidth="4" className="stroke-accent" />
      <circle cx="18" cy="18" r="15.9155" fill="none" strokeWidth="4" strokeLinecap="round" stroke="currentColor" strokeDasharray={`${p} 100`} className="transition-[stroke-dasharray] duration-700 ease-(--ease-out-soft)" />
    </svg>
  )
}

// ListCard holds list rows; rows are separated by hairlines.
export function ListCard({ className, ...props }: ComponentProps<"div">) {
  return <div className={cn("overflow-hidden rounded-lg border bg-card shadow-card [&>*+*]:border-t", className)} {...props} />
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

// Segmented is a pill track with one selected segment. The selection
// slides from one segment to the next.
export function Segmented<T extends string>({
  value,
  onChange,
  options,
  className,
  label,
}: {
  value: T
  onChange: (v: T) => void
  options: { value: T; label: ReactNode; count?: number }[]
  className?: string
  label?: string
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
    <div ref={track} role="tablist" aria-label={label} className={cn("relative inline-flex flex-wrap gap-0.5 rounded-full bg-muted p-[3px]", className)}>
      {mark && (
        <span
          aria-hidden
          style={{ left: mark.left, top: mark.top, width: mark.width, height: mark.height }}
          className={cn(
            "absolute rounded-full bg-card shadow-[0_1px_2px_oklch(0_0_0/.12)] dark:bg-accent dark:shadow-[inset_0_1px_0_oklch(1_0_0/.06)]",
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
            "relative inline-flex h-7 cursor-pointer items-center gap-1.5 whitespace-nowrap rounded-full px-3 font-medium text-muted-foreground text-sm transition-colors duration-(--duration-quick) hover:text-foreground",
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

// Page is the scrolling content of a page with a centered column.
export function Page({ width, className, children }: { width?: string; className?: string; children: ReactNode }) {
  const { layout } = useLayout()
  width ??= columns.page[layout.width]
  return (
    <div className="h-full overflow-y-auto">
      <div className={cn("mx-auto flex w-full flex-col gap-6 px-8 pt-10 pb-16", width, className)}>{children}</div>
    </div>
  )
}

// PageHeader is a page title with one muted sentence and at most one
// primary action on the right.
export function PageHeader({ title, sub, action, back }: { title: ReactNode; sub?: ReactNode; action?: ReactNode; back?: ReactNode }) {
  return (
    <header className="flex flex-wrap items-center gap-3">
      <div className="flex min-w-50 flex-1 flex-col gap-1">
        {back}
        <h1 className="font-semibold text-xl tracking-[-.01em]">{title}</h1>
        {sub && <p className="text-muted-foreground text-sm">{sub}</p>}
      </div>
      {action}
    </header>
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

// Tag is a neutral pill for ports and similar labels; selected is ink.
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
    <span className={cn("mono whitespace-nowrap tnum", className)}>
      <span className="text-diff-add">+{add}</span> <span className="text-diff-del">−{del}</span>
    </span>
  )
}
