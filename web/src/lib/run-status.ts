// The line under a run's title: one sentence that says where the run
// stands, and how long its work is kept. See design/factory-ui-e/SPEC.md,
// "Run".

import type { Run } from "./api.ts"
import { viewState } from "./states.ts"

// What the sentence needs of the run's conversation.
export interface StatusFacts {
  // when the open turns started
  turnStarts: string[]
  // the last turn that ended: how long it took and how
  lastTurn?: { ms?: number; outcome: "done" | "stopped" | "ended" | "failed"; message?: string }
  // the request the run waits on
  pending?: { kind: "permission" | "question"; time: string }
  // how many files the run changed, once known
  changed?: number
}

// span says a stretch of time short and round: "40 s", "12 min",
// "1 h 5 min".
export function span(ms: number): string {
  const s = Math.max(0, Math.round(ms / 1000))
  if (s < 60) return `${s} s`
  const m = Math.round(s / 60)
  if (m < 60) return `${m} min`
  return `${Math.floor(m / 60)} h${m % 60 ? ` ${m % 60} min` : ""}`
}

// keepWords says a retention like "14d" in words: "14 days".
export function keepWords(keep: string): string {
  const m = /^(\d+)([dhm])$/.exec(keep)
  if (!m) return keep
  const n = Number(m[1])
  const unit = { d: "day", h: "hour", m: "minute" }[m[2] as "d" | "h" | "m"]
  return `${n} ${unit}${n === 1 ? "" : "s"}`
}

// statusLine says in one sentence where the run stands: what it waits for,
// how long it has worked, how its last turn went.
export function statusLine(run: Run, f: StatusFacts, now: number): string {
  const state = viewState(run)
  const since = (iso: string) => now - Date.parse(iso)
  switch (state) {
    case "waiting": {
      const what = f.pending?.kind === "question" ? "answer" : "permission"
      const waited = since(f.pending?.time ?? run.updated)
      return waited < 60000 ? `Waiting for your ${what}` : `Waiting ${span(waited)} for your ${what}`
    }
    case "running": {
      const starts = f.turnStarts.map(Date.parse).filter((t) => !Number.isNaN(t))
      return starts.length ? `Working for ${span(now - Math.min(...starts))}` : "Working on its turn"
    }
    case "starting":
      return "Starting the sandbox"
    case "queued": {
      const q = run.queue
      const place = q && q.of > 1 ? ` (${q.position} of ${q.of})` : ""
      const waited = q ? since(q.since) : 0
      return `Waiting${waited >= 60000 ? ` ${span(waited)}` : ""} for room on a machine${place}`
    }
    case "idle":
    case "sleeping": {
      const files = f.changed === undefined ? "" : f.changed === 0 ? ", no files changed" : `, ${f.changed} ${f.changed === 1 ? "file" : "files"} changed`
      const answered = f.lastTurn?.ms !== undefined ? `Answered in ${span(f.lastTurn.ms)}${files}` : `Ready${files}`
      return state === "sleeping" ? `${answered} · asleep, wakes with your next message` : answered
    }
    case "failed":
      if (run.queue?.error) return `Could not start: ${run.queue.error}`
      return f.lastTurn?.outcome === "failed" && f.lastTurn.message ? `Failed: ${f.lastTurn.message}` : "The last turn failed"
    case "interrupted":
      return "The sandbox stopped in the middle of a turn"
    case "expired":
      return run.expiredWhy ? `Work state removed, ${run.expiredWhy}` : "Work state removed; the conversation is kept"
  }
}
