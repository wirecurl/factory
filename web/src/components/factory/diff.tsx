// Diffs in the design's own treatment: code on --code, added and removed
// lines on the diff tints, line numbers muted. Diffs are the only colored
// thing in the interface.

import { useMemo } from "react"

import { type DiffLine } from "@/lib/patch"
import { cn } from "@/lib/utils"

export type { DiffLine }

function splitLines(s: string): string[] {
  if (s === "") return []
  const lines = s.split("\n")
  if (lines[lines.length - 1] === "") lines.pop()
  return lines
}

// lineDiff compares two texts line by line. Edits are usually local, so the
// common start and end are cut first; a middle too large to compare shows
// as removed and added in full.
export function lineDiff(oldText: string, newText: string): DiffLine[] {
  const a = splitLines(oldText)
  const b = splitLines(newText)
  let start = 0
  while (start < a.length && start < b.length && a[start] === b[start]) start++
  let endA = a.length
  let endB = b.length
  while (endA > start && endB > start && a[endA - 1] === b[endB - 1]) {
    endA--
    endB--
  }
  const out: DiffLine[] = []
  for (let i = 0; i < start; i++) out.push({ type: " ", text: a[i], no: i + 1 })
  const n = endA - start
  const m = endB - start
  if (n * m > 2_500_000) {
    for (let i = start; i < endA; i++) out.push({ type: "-", text: a[i], no: i + 1 })
    for (let j = start; j < endB; j++) out.push({ type: "+", text: b[j], no: j + 1 })
  } else {
    // Longest common subsequence, filled from the end.
    const w = m + 1
    const t = new Uint32Array((n + 1) * w)
    for (let i = n - 1; i >= 0; i--) {
      for (let j = m - 1; j >= 0; j--) {
        t[i * w + j] = a[start + i] === b[start + j] ? t[(i + 1) * w + j + 1] + 1 : Math.max(t[(i + 1) * w + j], t[i * w + j + 1])
      }
    }
    let i = 0
    let j = 0
    while (i < n || j < m) {
      if (i < n && j < m && a[start + i] === b[start + j]) {
        out.push({ type: " ", text: b[start + j], no: start + j + 1 })
        i++
        j++
      } else if (j < m && (i === n || t[i * w + j + 1] >= t[(i + 1) * w + j])) {
        out.push({ type: "+", text: b[start + j], no: start + j + 1 })
        j++
      } else {
        out.push({ type: "-", text: a[start + i], no: start + i + 1 })
        i++
      }
    }
  }
  for (let k = 0; k < a.length - endA; k++) out.push({ type: " ", text: a[endA + k], no: endB + k + 1 })
  return out
}

// fold keeps changed lines with a little context and folds the rest into
// "N more lines".
export function fold(lines: DiffLine[], context = 3): DiffLine[] {
  const keep = new Uint8Array(lines.length)
  lines.forEach((l, i) => {
    if (l.type === "+" || l.type === "-") {
      for (let k = Math.max(0, i - context); k <= Math.min(lines.length - 1, i + context); k++) keep[k] = 1
    }
  })
  const out: DiffLine[] = []
  let skipped = 0
  lines.forEach((l, i) => {
    if (keep[i] || l.type === "…") {
      if (skipped) out.push({ type: "…", text: `${skipped} unchanged ${skipped === 1 ? "line" : "lines"}` })
      skipped = 0
      out.push(l)
    } else skipped++
  })
  if (skipped) out.push({ type: "…", text: `${skipped} unchanged ${skipped === 1 ? "line" : "lines"}` })
  return out
}

export function counts(lines: DiffLine[]): { add: number; del: number } {
  let add = 0
  let del = 0
  for (const l of lines) {
    if (l.type === "+") add++
    else if (l.type === "-") del++
  }
  return { add, del }
}

const sign: Record<DiffLine["type"], string> = { " ": " ", "+": "+", "-": "−", "…": " " }

// DiffBlock draws the lines of a diff. plain leaves added lines untinted,
// for a file that is new and so all additions. A patch has the numbers of
// both sides and shows them in two columns; long lines wrap, so a narrow
// column never scrolls sideways.
export function DiffBlock({ lines, max = 400, plain, className }: { lines: DiffLine[]; max?: number; plain?: boolean; className?: string }) {
  const shown = lines.slice(0, max)
  const both = lines.some((l) => l.old !== undefined)
  return (
    <div className={cn("mono rounded-sm bg-code py-2 leading-[1.6]", className)}>
      {shown.map((l, i) => (
        <div
          key={i}
          className={cn(
            "flex px-3",
            l.type === "+" && !plain && "bg-diff-add-bg",
            l.type === "-" && "bg-diff-del-bg",
            l.type === "…" && "text-muted-foreground",
          )}
        >
          {both && <span className="w-8 shrink-0 select-none pr-2 text-right text-muted-foreground opacity-60 tnum">{l.type === "-" ? l.no : l.old ?? ""}</span>}
          <span className="w-8 shrink-0 select-none pr-2 text-right text-muted-foreground opacity-60 tnum">{l.type === "-" ? (both ? "" : l.no) : l.no ?? ""}</span>
          <span className={cn("w-4 shrink-0 select-none", l.type === "+" && "text-diff-add", l.type === "-" && "text-diff-del")}>{sign[l.type]}</span>
          <span className={cn("min-w-0 flex-1 whitespace-pre-wrap [overflow-wrap:anywhere]", l.type === "…" && "font-sans text-xs leading-[1.9]")}>{l.text || " "}</span>
        </div>
      ))}
      {lines.length > max && (
        <div className="flex px-3 text-muted-foreground">
          <span className={cn("shrink-0", both ? "w-20" : "w-12")} />
          {lines.length - max} more lines
        </div>
      )}
    </div>
  )
}

// TextDiff shows a tool's change of one file from its old to its new text.
export function TextDiff({ oldText, newText, className }: { oldText: string | null; newText: string; className?: string }) {
  const lines = useMemo(() => fold(lineDiff(oldText ?? "", newText)), [oldText, newText])
  return <DiffBlock lines={lines} className={className} />
}

export function useDiffCounts(diffs?: { oldText: string | null; newText: string }[]) {
  return useMemo(() => {
    let add = 0
    let del = 0
    for (const d of diffs ?? []) {
      const c = counts(lineDiff(d.oldText ?? "", d.newText))
      add += c.add
      del += c.del
    }
    return { add, del }
  }, [diffs])
}
