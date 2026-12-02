import type { MeterUse } from "@/lib/api"

// Time and size in words. The first level says durations in words ("4 min
// ago"); exact timers only where they tick.

// ago says how long ago an instant was.
export function ago(iso?: string): string {
  if (!iso) return ""
  const s = (Date.now() - new Date(iso).getTime()) / 1000
  if (s < 60) return "just now"
  if (s < 3600) return `${Math.floor(s / 60)} min ago`
  if (s < 86400) return `${Math.floor(s / 3600)} h ago`
  if (s < 86400 * 14) return `${Math.floor(s / 86400)} d ago`
  return new Date(iso).toLocaleDateString()
}

// age is ago without "ago", for list columns: "4 min", "3 h", "2 d".
export function age(iso?: string): string {
  if (!iso) return ""
  const s = (Date.now() - new Date(iso).getTime()) / 1000
  if (s < 60) return "now"
  if (s < 3600) return `${Math.floor(s / 60)} min`
  if (s < 86400) return `${Math.floor(s / 3600)} h`
  return `${Math.floor(s / 86400)} d`
}

// ageShort is age for narrow places such as the sidebar: "now", "4m",
// "3h", "2d".
export function ageShort(iso?: string): string {
  if (!iso) return ""
  const s = (Date.now() - new Date(iso).getTime()) / 1000
  if (s < 60) return "now"
  if (s < 3600) return `${Math.floor(s / 60)}m`
  if (s < 86400) return `${Math.floor(s / 3600)}h`
  return `${Math.floor(s / 86400)}d`
}

export function until(iso?: string): string {
  if (!iso) return ""
  const s = (new Date(iso).getTime() - Date.now()) / 1000
  if (s <= 0) return "now"
  if (s < 3600) return `in ${Math.ceil(s / 60)} min`
  if (s < 86400) return `in ${Math.round(s / 3600)} h`
  return `in ${Math.round(s / 86400)} days`
}

// resetsIn says when a usage window resets: "in 1h 48m" or "Monday 09:00".
export function resetsAt(epochSeconds?: number): string {
  if (!epochSeconds) return ""
  const t = epochSeconds * 1000
  const s = Math.max(0, (t - Date.now()) / 1000)
  if (s < 86400) {
    const h = Math.floor(s / 3600)
    const m = Math.floor((s % 3600) / 60)
    return h ? `in ${h}h ${m}m` : `in ${m}m`
  }
  return new Date(t).toLocaleString([], { weekday: "long", hour: "2-digit", minute: "2-digit" })
}

export function clock(iso: string): string {
  return new Date(iso).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })
}

// timeSpan says from when to when: "08:25 – 10:01", with the weekdays when
// the two are not on the same day, and one time when they are the same.
export function timeSpan(from: string, to: string): string {
  const a = new Date(from)
  const b = new Date(to)
  if (a.toDateString() !== b.toDateString()) {
    const day = (d: Date) => d.toLocaleString([], { weekday: "short", hour: "2-digit", minute: "2-digit" })
    return `${day(a)} – ${day(b)}`
  }
  return clock(from) === clock(to) ? clock(from) : `${clock(from)} – ${clock(to)}`
}

// countdown is a ticking timer: "25:48", or "1:02:03" above an hour.
export function countdown(ms: number): string {
  const s = Math.max(0, Math.round(ms / 1000))
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  const ss = String(s % 60).padStart(2, "0")
  return h ? `${h}:${String(m).padStart(2, "0")}:${ss}` : `${m}:${ss}`
}

// took says how long something took: "8 seconds", "6m 12s".
export function took(ms: number, long = false): string {
  const s = Math.round(ms / 1000)
  if (s < 60) return long ? `${s} ${s === 1 ? "second" : "seconds"}` : `${s}s`
  const m = Math.floor(s / 60)
  if (m < 60) return `${m}m ${s % 60}s`
  return `${Math.floor(m / 60)}h ${m % 60}m`
}

// parseDuration reads the server's durations ("15m", "1h30m", "7d",
// "never") into milliseconds; never is Infinity.
export function parseDuration(s?: string): number | undefined {
  if (!s) return undefined
  if (s === "never") return Infinity
  const units: Record<string, number> = { ms: 1, s: 1000, m: 60000, h: 3600000, d: 86400000 }
  let total = 0
  let matched = false
  for (const m of s.matchAll(/(\d+(?:\.\d+)?)(ms|s|m|h|d)/g)) {
    total += Number(m[1]) * units[m[2]]
    matched = true
  }
  return matched ? total : undefined
}

// tokens says a token count the short way: 840, 8.2k, 412k, 18.2M.
export function tokens(n: number): string {
  if (n < 1000) return `${Math.round(n)}`
  if (n < 10000) return `${(n / 1000).toFixed(1)}k`
  if (n < 1e6) return `${Math.round(n / 1000)}k`
  return `${(n / 1e6).toFixed(1)}M`
}

// inMinutes says a time still to come in whole minutes: "24 min",
// "1 h 52 min".
export function inMinutes(ms: number): string {
  const m = Math.max(0, Math.ceil(ms / 60000))
  if (m < 1) return "under a minute"
  if (m < 60) return `${m} min`
  return `${Math.floor(m / 60)} h${m % 60 ? ` ${m % 60} min` : ""}`
}

export function money(amount: number, currency = "USD"): string {
  return new Intl.NumberFormat("en", { style: "currency", currency, maximumFractionDigits: 2 }).format(amount)
}

// usd shows a cost that may be a fraction of a cent.
export function usd(amount: number): string {
  if (amount > 0 && amount < 0.01) return "<$0.01"
  return money(amount)
}

// tokenTotal is every token of a use, read and written.
export function tokenTotal(t: MeterUse["tokens"]): number {
  return t.input + t.cacheWrite + (t.cacheHour ?? 0) + t.cacheRead + t.output
}

// spendLine sums up a use: "$1.23 · 2.40M tokens". A use with answers from
// models without a price says that its cost is a floor.
export function spendLine(u: MeterUse): string {
  const cost = u.unpriced ? `at least ${usd(u.cost)}` : usd(u.cost)
  return `${cost} · ${tokens(tokenTotal(u.tokens))} tokens`
}

export function runTitle(run: { title?: string; id: string }): string {
  return run.title || `Run ${run.id.slice(-6)}`
}

const languages: Record<string, string> = {
  ts: "typescript", tsx: "tsx", js: "javascript", jsx: "jsx", mjs: "javascript", cjs: "javascript",
  go: "go", py: "python", rb: "ruby", rs: "rust", java: "java", kt: "kotlin", cs: "csharp", php: "php",
  sh: "bash", bash: "bash", zsh: "bash", fish: "fish", ps1: "powershell",
  json: "json", yaml: "yaml", yml: "yaml", toml: "toml", xml: "xml", html: "html", css: "css", scss: "scss",
  md: "markdown", mdx: "mdx", sql: "sql", c: "c", h: "c", cpp: "cpp", hpp: "cpp", swift: "swift",
  dockerfile: "docker", vue: "vue", svelte: "svelte", graphql: "graphql", ini: "ini", lua: "lua",
}

export function languageOf(path: string): string {
  const base = path.split("/").pop()?.toLowerCase() ?? ""
  if (base === "dockerfile") return "docker"
  if (base === "makefile") return "make"
  return languages[base.split(".").pop() ?? ""] ?? "text"
}

export function bytes(n?: number): string {
  if (n === undefined) return ""
  if (n < 1024) return `${Math.round(n)} B`
  if (n < 1 << 20) return `${(n / 1024).toFixed(1)} KB`
  if (n < 1 << 30) return `${(n / (1 << 20)).toFixed(1)} MB`
  return `${(n / (1 << 30)).toFixed(1)} GB`
}

// relPath shows a path in the work tree without the /work prefix.
export function relPath(path: string): string {
  return path.startsWith("/work/") ? path.slice(6) : path
}

export function splitPath(path: string): { name: string; dir: string } {
  const p = relPath(path)
  const i = p.lastIndexOf("/")
  return i < 0 ? { name: p, dir: "" } : { name: p.slice(i + 1), dir: p.slice(0, i) }
}
