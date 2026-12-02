import { useRef, useState } from "react"

import { navBounds, useLayout, type NavPane } from "@/hooks/use-layout"
import { cn } from "@/lib/utils"

// ResizeHandle sizes the pane next to it. Drag it, use the arrow keys when it
// has focus, or double-click it to go back to the default (or to do what
// onDouble says, named by doubleHint). Home and Escape always reset. The
// width shows live while dragging and is saved when the drag ends.
export function ResizeHandle({
  value,
  min,
  max,
  direction,
  label,
  onChange,
  onReset,
  onDouble,
  doubleHint,
  className,
}: {
  value: number
  min: number
  max: number
  // 1 when dragging right makes the pane wider, -1 for a pane on the right
  direction: 1 | -1
  label: string
  onChange: (width: number, done: boolean) => void
  onReset: () => void
  onDouble?: () => void
  doubleHint?: string
  className?: string
}) {
  const start = useRef<{ x: number; width: number } | null>(null)
  const [dragging, setDragging] = useState(false)
  const clamp = (w: number) => Math.round(Math.max(min, Math.min(max, w)))
  const at = (x: number) => clamp(start.current!.width + (x - start.current!.x) * direction)

  return (
    <div
      role="separator"
      aria-orientation="vertical"
      aria-label={label}
      aria-valuenow={value}
      aria-valuemin={min}
      aria-valuemax={max}
      tabIndex={0}
      title={`${label}. Double-click to ${doubleHint ?? "reset"}.`}
      onPointerDown={(e) => {
        if (e.button !== 0) return
        e.preventDefault()
        e.currentTarget.setPointerCapture(e.pointerId)
        start.current = { x: e.clientX, width: value }
        setDragging(true)
      }}
      onPointerMove={(e) => {
        if (start.current) onChange(at(e.clientX), false)
      }}
      onPointerUp={(e) => {
        if (!start.current) return
        onChange(at(e.clientX), true)
        start.current = null
        setDragging(false)
      }}
      onPointerCancel={() => {
        start.current = null
        setDragging(false)
      }}
      onDoubleClick={onDouble ?? onReset}
      onKeyDown={(e) => {
        const step = e.shiftKey ? 48 : 16
        if (e.key === "ArrowLeft") onChange(clamp(value - step * direction), true)
        else if (e.key === "ArrowRight") onChange(clamp(value + step * direction), true)
        else if (e.key === "Home" || e.key === "Escape") onReset()
        else return
        e.preventDefault()
      }}
      className={cn(
        "group/handle relative z-10 flex w-2 shrink-0 cursor-col-resize touch-none select-none justify-center outline-none",
        className,
      )}
    >
      <span
        className={cn(
          "my-auto h-10 w-1 rounded-full bg-transparent transition-colors group-hover/handle:bg-input group-focus-visible/handle:bg-ring",
          dragging && "bg-ring!",
        )}
      />
    </div>
  )
}

// cssWidth is the width the design gives a navigation in this window.
function cssWidth(pane: NavPane): number {
  const px = parseFloat(getComputedStyle(document.documentElement).getPropertyValue(`--w-${pane}`))
  return Number.isFinite(px) ? px : navBounds[pane].min
}

// NavHandle sizes a navigation from its right edge. It takes no room of its
// own: it lies over the edge, mostly on the side of the content, so the
// navigation's scrollbar stays free. The width shows live through onLive and
// is kept in the layout when the drag ends.
export function NavHandle({ pane, label, live, onLive }: {
  pane: NavPane
  label: string
  live?: number
  onLive: (width: number | undefined) => void
}) {
  const { layout, set } = useLayout()
  const { min, max } = navBounds[pane]
  return (
    <ResizeHandle
      className="-mr-1.5 -ml-0.5"
      label={label}
      value={live ?? layout[pane] ?? cssWidth(pane)}
      min={min}
      max={max}
      direction={1}
      onChange={(w, done) => {
        if (done) {
          onLive(undefined)
          set({ [pane]: w })
        } else onLive(w)
      }}
      onReset={() => {
        onLive(undefined)
        set({ [pane]: undefined })
      }}
    />
  )
}
