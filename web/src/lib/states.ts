// Run states as the interface shows them. The server knows seven states;
// the design has nine. Sleeping and starting are read from whether the run
// has a sandbox; queued from the run's place in the server's queue, which a
// sleeping run's message has too.
// See design/DESIGN.md, section 5.

import type { Run } from "./api"

export type ViewState =
  | "queued"
  | "starting"
  | "running"
  | "waiting"
  | "idle"
  | "sleeping"
  | "failed"
  | "interrupted"
  | "expired"

export type Bucket = "needs-you" | "working" | "resting" | "ended"

export const buckets: { id: Bucket; label: string; note?: string }[] = [
  { id: "needs-you", label: "Needs you", note: "Blocked until you answer" },
  { id: "working", label: "Working" },
  { id: "resting", label: "Resting", note: "Pick up any time, nothing is lost" },
  { id: "ended", label: "Ended" },
]

export const stateLabel: Record<ViewState, string> = {
  queued: "Queued",
  starting: "Starting",
  running: "Running",
  waiting: "Waiting",
  idle: "Idle",
  sleeping: "Sleeping",
  failed: "Failed",
  interrupted: "Interrupted",
  expired: "Expired",
}

// stateWord is the word of a state beside its glyph, as the run page and
// the overview name it (design/factory-ui-e/SPEC.md, "States").
export const stateWord: Record<ViewState, string> = {
  queued: "Queued",
  starting: "Starting",
  running: "Working",
  waiting: "Needs you",
  idle: "Ready",
  sleeping: "Asleep",
  failed: "Failed",
  interrupted: "Interrupted",
  expired: "Expired",
}

export const bucketOf: Record<ViewState, Bucket> = {
  waiting: "needs-you",
  running: "working",
  starting: "working",
  queued: "working",
  idle: "resting",
  sleeping: "resting",
  failed: "ended",
  interrupted: "ended",
  expired: "ended",
}

export function viewState(run: Pick<Run, "state" | "container" | "queue">): ViewState {
  if (run.queue && !run.queue.error && run.state !== "running" && run.state !== "waiting") return "queued"
  switch (run.state) {
    case "running":
      return run.container ? "running" : "starting"
    case "idle":
      return run.container ? "idle" : "sleeping"
    default:
      return run.state
  }
}

export function bucket(run: Pick<Run, "state" | "container" | "queue">): Bucket {
  return bucketOf[viewState(run)]
}

// activity says in plain words what a run is doing or why it rests. The
// server does not yet report the live step of a working run.
export function activity(run: Run): string {
  switch (viewState(run)) {
    case "waiting":
      return "Waits for your answer"
    case "running":
      return "Working on its turn"
    case "starting":
      return "Starting the sandbox"
    case "queued":
      return run.queue?.position === 1 ? "Next in line for room on a machine" : "Waits for room on a machine"
    case "idle":
      return "Finished its turn. The sandbox stays warm"
    case "sleeping":
      return "Sandbox is asleep. Wakes up when you reply"
    case "failed":
      return "The last turn failed"
    case "interrupted":
      return "The sandbox stopped in the middle of a turn"
    case "expired":
      return run.expiredWhy ? `Expired: ${run.expiredWhy}` : "Expired. Sandbox and work state removed"
  }
}

// Permission modes get human labels. Unknown modes keep the agent's name.
export const modeLabels: Record<string, string> = {
  default: "Asks first",
  acceptEdits: "Edits freely",
  plan: "Plans only",
  auto: "Asks when risky",
  bypassPermissions: "Never asks",
  dontAsk: "Never asks",
}

// isolationLabel names a container runtime in words.
export function isolationLabel(runtime?: string): { name: string; detail: string } {
  switch (runtime) {
    case "runsc":
      return { name: "gVisor", detail: "user-space kernel" }
    case "runsc-docker":
      return { name: "gVisor", detail: "user-space kernel, with Docker inside" }
    case "kata":
    case "kata-runtime":
    case "io.containerd.kata.v2":
      return { name: "Kata", detail: "light virtual machine" }
    case "runc":
    case "":
    case undefined:
      return { name: "runc", detail: "shared kernel" }
    default:
      return { name: runtime, detail: "container runtime" }
  }
}

// agentName names the agent behind an ACP adapter: "Claude Code", "Codex".
export function agentName(pkg?: string): string {
  const p = (pkg ?? "").toLowerCase()
  if (p.includes("claude")) return "Claude Code"
  if (p.includes("codex")) return "Codex"
  if (p.includes("gemini")) return "Gemini"
  return pkg || "Agent"
}

// agentShortName is how the composer addresses the agent: "Message Claude".
export function agentShortName(pkg?: string): string {
  const p = (pkg ?? "").toLowerCase()
  if (p.includes("claude")) return "Claude"
  if (p.includes("codex")) return "Codex"
  if (p.includes("gemini")) return "Gemini"
  return "the agent"
}
