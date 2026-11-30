// Housekeeping in one line. A sandbox that nobody talks to sleeps, wakes
// when its page is opened, restarts its servers and sleeps again; a run
// left alone for a day collects dozens of such notices. The conversation
// shows notices that follow each other as one line that opens: "Slept and
// woke up 6 times · 11:21 – 20:30".

export interface RoutineNote {
  routine?: "sleep" | "wake" | "server"
  tone: "info" | "warn" | "error"
  time: string
}

export interface RoutineSummary {
  // what happened, most telling first
  parts: string[]
  // how many of the notes are warnings, such as a server that did not start
  warnings: number
  from: string
  to: string
}

// The fewest notices that are worth folding.
export const foldFrom = 2

function times(n: number): string {
  return n === 1 ? "" : ` ${n} times`
}

// summarizeRoutine says what a row of routine notices amounts to.
export function summarizeRoutine(notes: RoutineNote[]): RoutineSummary {
  const count = (r: RoutineNote["routine"]) => notes.filter((n) => n.routine === r).length
  const wakes = count("wake")
  const sleeps = count("sleep")
  const warnings = notes.filter((n) => n.tone !== "info").length
  const first = notes[0]
  const last = notes[notes.length - 1]
  const parts: string[] = []
  if (wakes > 0 && first?.routine === "sleep") parts.push(`Slept and woke up${times(wakes)}`)
  else if (wakes > 0) parts.push(`Woke up${times(wakes)}`)
  else if (sleeps > 0) parts.push("Went to sleep")
  else parts.push(`Restarted a server${times(count("server") - warnings)}`)
  // The row ends asleep: say so, it is the state the reader finds the run in.
  if (wakes > 0 && last?.routine === "sleep") parts.push("asleep again")
  if (warnings > 0) parts.push(`a server ended with an error${times(warnings)}`)
  return { parts, warnings, from: first?.time ?? "", to: last?.time ?? "" }
}

// fold groups notices that follow each other. What it returns is the list
// with every row of at least foldFrom routine notices replaced by one entry.
export function fold<T, N extends T & RoutineNote>(items: T[], isRoutine: (it: T) => it is N): (T | { row: N[] })[] {
  const out: (T | { row: N[] })[] = []
  let row: N[] = []
  const flush = () => {
    if (row.length >= foldFrom) out.push({ row })
    else out.push(...row)
    row = []
  }
  for (const it of items) {
    if (isRoutine(it)) row.push(it)
    else {
      flush()
      out.push(it)
    }
  }
  flush()
  return out
}
