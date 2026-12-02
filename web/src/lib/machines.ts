// What the Machines page says about the fleet: sizes, durations and states
// in the words of the page. Pure, so it can be tested without a browser.

import type { ConnKind, HostInfo, HostView, Run } from "./api.ts"
import { healthy, plural } from "./hosts.ts"
import { bucket, viewState, type Bucket } from "./states.ts"

const GiB = 2 ** 30

// gb says a size in gigabytes the short way: "64 GB", "4.1 GB". Machines
// report binary units; people read them as GB.
export function gb(n: number): string {
  const v = n / GiB
  if (v >= 10) return `${Math.round(v)} GB`
  return `${Number(v.toFixed(1))} GB`
}

// gbOf says how much of a whole is used, in one unit: "45 of 64 GB".
export function gbOf(used: number, total: number): string {
  return `${gb(used).replace(" GB", "")} of ${gb(total)}`
}

// specs is a machine's size in one line: "16 cores · 64 GB RAM · 512 GB
// disk · linux/amd64".
export function specs(info: HostInfo): string {
  return [
    plural(info.cpus, "core"),
    `${gb(info.memTotal)} RAM`,
    info.diskTotal > 0 && `${gb(info.diskTotal)} disk`,
    info.os && info.arch && `${info.os}/${info.arch}`,
  ].filter(Boolean).join(" · ")
}

// specLine is what is known of a machine's size, and whether it is the
// server itself.
export function specLine(h: HostView): string {
  return [h.local && "This server", h.info && specs(h.info)].filter(Boolean).join(" · ") || "Size not reported yet"
}

// duration says a server duration ("15m", "1h30m", "7d") in words: "15 min",
// "1 h 30 min", "7 days". "never" and "0s" are left to the caller.
export function duration(s: string): string {
  const parts: string[] = []
  for (const m of s.matchAll(/(\d+(?:\.\d+)?)(ms|s|m|h|d)/g)) {
    const n = Number(m[1])
    switch (m[2]) {
      case "d":
        parts.push(n === 1 ? "1 day" : `${n} days`)
        break
      case "h":
        parts.push(`${n} h`)
        break
      case "m":
        parts.push(`${n} min`)
        break
      case "s":
        parts.push(`${n} s`)
        break
      case "ms":
        parts.push(`${n} ms`)
        break
    }
  }
  return parts.length ? parts.join(" ") : s
}

// sleepAfter says when an idle sandbox goes to sleep.
export function sleepAfter(idle: string): string {
  if (idle === "never") return "Never"
  if (/^0+(ms|s|m|h|d)?$/.test(idle)) return "Right away"
  return `After ${duration(idle)}`
}

// ago says how long ago an instant was, to the second while it is recent:
// "4 s ago", "5 min ago", "3 h ago", "2 d ago".
export function ago(iso: string | undefined, now: number): string | undefined {
  if (!iso || iso.startsWith("0001")) return undefined
  const s = Math.max(0, Math.round((now - Date.parse(iso)) / 1000))
  if (s < 60) return `${s} s ago`
  if (s < 3600) return `${Math.floor(s / 60)} min ago`
  if (s < 86400) return `${Math.floor(s / 3600)} h ago`
  return `${Math.floor(s / 86400)} d ago`
}

// seen is when the server last heard of a machine: its last report while
// it is connected, its last connection change when it is not.
export function seen(h: HostView, now: number): string | undefined {
  return h.connected ? (ago(h.infoAt, now) ?? ago(h.lastSeen, now)) : (ago(h.lastSeen, now) ?? ago(h.infoAt, now))
}

const plain = (v: string) => v.replace(/^v/, "")

// behind says whether a machine runs another version than the server. A
// machine loads the server's binary by itself, so it is only ever behind
// for a while.
export function behind(h: HostView, server?: string): boolean {
  const own = h.info?.version
  return !!own && !!server && !h.local && plain(own) !== plain(server)
}

export type Standing = "online" | "attention" | "offline" | "revoked"

// standing is how a machine is, in one of four words.
export function standing(h: HostView): Standing {
  if (h.removed) return "revoked"
  if (!h.connected) return "offline"
  return healthy(h) ? "online" : "attention"
}

// The words are short: the pill sits beside the name in a narrow box, and
// what is wrong is said on its own line.
export const standingWord: Record<Standing, string> = {
  online: "Online",
  attention: "Degraded",
  offline: "Offline",
  revoked: "Revoked",
}

const kinds: ConnKind[] = ["control", "data", "egress"]

// problem says what is wrong with a connected machine that is not well,
// the first thing first.
export function problem(h: HostView): string | undefined {
  if (!h.connected || h.removed) return undefined
  const missing = kinds.filter((k) => !h.conns.some((c) => c.kind === k))
  if (missing.length) {
    const names = missing.map((k, i) => (i === 0 ? k[0].toUpperCase() + k.slice(1) : k))
    return `${names.join(" and ")} ${missing.length === 1 ? "connection is" : "connections are"} missing`
  }
  if (h.sync.state !== "live") return h.sync.lastError ? `Mirroring is ${h.sync.state}: ${h.sync.lastError}` : `Mirroring is ${h.sync.state}`
  if (h.info && !h.info.imageReady) return "The sandbox image is missing"
  if (h.info?.egress?.problem) return `Sandboxes have no way out: ${h.info.egress.problem}`
  if (h.info?.errors?.length) return h.info.errors[0]
  if (h.infoError) return h.infoError
  return undefined
}

const order: Record<Bucket, number> = { "needs-you": 0, working: 1, resting: 2, ended: 3 }

// runsOn are the runs whose sandboxes are on a machine: those awake, most
// urgent first, and how many sleep there with their work kept. A run that
// is starting has no sandbox yet but is getting one there.
export function runsOn(runs: Run[], hostId: string): { awake: Run[]; asleep: number } {
  const here = runs.filter((r) => r.host === hostId && r.state !== "expired")
  const isAwake = (r: Run) => !!r.container || viewState(r) === "starting"
  const awake = here
    .filter(isAwake)
    .sort((a, b) => order[bucket(a)] - order[bucket(b)] || b.updated.localeCompare(a.updated))
  return { awake, asleep: here.length - awake.length }
}

// awake counts the sandboxes awake on the connected machines. What a
// machine that is gone said last is not counted.
export function awakeOn(hosts: HostView[]): { sandboxes: number; machines: number } {
  let sandboxes = 0
  let machines = 0
  for (const h of hosts) {
    if (h.removed || !h.connected) continue
    const n = h.info?.sandboxes ?? 0
    sandboxes += n
    if (n > 0) machines++
  }
  return { sandboxes, machines }
}

// fleetLine is the status sentence under the page title.
export function fleetLine(hosts: HostView[]): string {
  const live = hosts.filter((h) => !h.removed)
  if (live.length === 0) return "No machine has joined yet."
  const { sandboxes, machines } = awakeOn(live)
  const parts = [
    sandboxes === 0
      ? "No sandbox is awake right now."
      : `${plural(sandboxes, "sandbox", "sandboxes")} ${sandboxes === 1 ? "is" : "are"} awake${live.length > 1 ? ` on ${plural(machines, "machine")}` : ""}.`,
  ]
  const offline = live.filter((h) => !h.connected)
  if (offline.length === 1) parts.push(`${offline[0].name} is offline.`)
  else if (offline.length > 1) parts.push(`${offline.length} machines are offline.`)
  return parts.join(" ")
}
