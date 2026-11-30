// State glyphs and the mark. The glyph paths come from
// design/reference/state-glyphs.ts: the frame is the sandbox, the block is
// the work. Waiting is the only solid glyph.

import type { SVGProps } from "react"
import { CheckIcon, CircleDashedIcon, CircleIcon, DiamondIcon, MinusIcon, XIcon } from "lucide-react"

import markSvg from "@design/logo/mark.svg?raw"
import type { ViewState } from "@/lib/states"
import { stateLabel } from "@/lib/states"
import { cn } from "@/lib/utils"

const FRAME = "M5.5 2.5h5a3 3 0 0 1 3 3v5a3 3 0 0 1-3 3h-5a3 3 0 0 1-3-3v-5a3 3 0 0 1 3-3z"
const BLOCK = "M6.6 5.2h2.8a1.4 1.4 0 0 1 1.4 1.4v2.8a1.4 1.4 0 0 1-1.4 1.4H6.6a1.4 1.4 0 0 1-1.4-1.4V6.6a1.4 1.4 0 0 1 1.4-1.4z"

const glyphs: Record<ViewState, { stroke: string; fill: string; dashed?: boolean; pulse?: boolean; color: string }> = {
  waiting: {
    stroke: "",
    fill: "M5.5 2h5A3.5 3.5 0 0 1 14 5.5v5a3.5 3.5 0 0 1-3.5 3.5h-5A3.5 3.5 0 0 1 2 10.5v-5A3.5 3.5 0 0 1 5.5 2zM7.2 4.6h1.6v4.2H7.2zM7.2 9.9h1.6v1.6H7.2z",
    color: "text-state-waiting",
  },
  running: { stroke: FRAME, fill: BLOCK, pulse: true, color: "text-state-running" },
  starting: { stroke: "M2.5 7V5.5a3 3 0 0 1 3-3H7M13.5 9v1.5a3 3 0 0 1-3 3H9", fill: "", pulse: true, color: "text-state-starting" },
  queued: { stroke: FRAME, fill: "", dashed: true, color: "text-state-queued" },
  idle: { stroke: FRAME, fill: "M5.6 9h4.8a.9.9 0 0 1 0 1.8H5.6a.9.9 0 0 1 0-1.8z", color: "text-state-idle" },
  sleeping: { stroke: "", fill: BLOCK, color: "text-state-sleeping" },
  failed: { stroke: FRAME + "M6.2 6.2l3.6 3.6M9.8 6.2l-3.6 3.6", fill: "", color: "text-state-failed" },
  interrupted: { stroke: FRAME, fill: "M6 5.6h1.4v4.8H6zM8.6 5.6H10v4.8H8.6z", color: "text-state-interrupted" },
  expired: { stroke: FRAME + "M3.4 12.6l9.2-9.2", fill: "", color: "text-state-expired" },
}

export function StateGlyph({
  state,
  size = 16,
  className,
  label = true,
  still = false,
  ...props
}: { state: ViewState; size?: number; label?: boolean; still?: boolean } & SVGProps<SVGSVGElement>) {
  const g = glyphs[state]
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      role={label ? "img" : undefined}
      aria-label={label ? stateLabel[state] : undefined}
      aria-hidden={label ? undefined : true}
      className={cn("shrink-0 overflow-visible", g.color, g.pulse && !still && "animate-state-pulse", className)}
      {...props}
    >
      {g.stroke && (
        <path
          d={g.stroke}
          fill="none"
          stroke="currentColor"
          strokeWidth={1.6}
          strokeLinecap="round"
          strokeLinejoin="round"
          strokeDasharray={g.dashed ? "1.6 2.4" : undefined}
        />
      )}
      {g.fill && <path d={g.fill} fill="currentColor" fillRule="evenodd" />}
    </svg>
  )
}

// StateMark is the state of a run as the lists of the navigation draw it: a
// small plain shape in the line of the title. Solid shapes work or wait,
// outlines rest.
export function StateMark({ state, className }: { state: ViewState; className?: string }) {
  const shape = () => {
    switch (state) {
      case "waiting":
        return <DiamondIcon className="size-2.5 fill-current" />
      case "running":
        return <span className="size-2 animate-state-pulse rounded-full bg-current" />
      case "starting":
        return <span className="size-1 animate-state-pulse rounded-full bg-current" />
      case "queued":
        return <CircleDashedIcon className="size-2.5" strokeWidth={2.5} />
      case "idle":
        return <CheckIcon className="size-3" strokeWidth={2.25} />
      case "failed":
        return <XIcon className="size-3" strokeWidth={2.25} />
      case "interrupted":
        return <span className="size-2 rounded-[2px] bg-current" />
      case "sleeping":
        return <CircleIcon className="size-2.5" strokeWidth={2.5} />
      case "expired":
        return <MinusIcon className="size-2.5" strokeWidth={2.5} />
    }
  }
  return (
    <span role="img" aria-label={stateLabel[state]} className={cn("flex h-5 w-3.5 shrink-0 items-center justify-center text-muted-foreground", className)}>
      {shape()}
    </span>
  )
}

const markPath = /\sd="([^"]+)"/.exec(markSvg)?.[1] ?? ""

// Mark is the logo: one line draws a box and loops once at the corner. It
// stands alone in the app, without a tile.
export function Mark({ className, ...props }: SVGProps<SVGSVGElement>) {
  return (
    <svg viewBox="0 0 24 24" aria-hidden className={cn("size-6.5 shrink-0", className)} {...props}>
      <path d={markPath} fill="currentColor" fillRule="evenodd" />
    </svg>
  )
}
