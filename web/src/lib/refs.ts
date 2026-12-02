// References between a run's conversation and its code: paths, lines,
// commits, pull requests and ports in what the agent and the user write,
// imports between files, comments on lines that go to the agent, and the
// turns in which the agent touched a file.

import type { Item } from "./run-view.ts"

// What the run knows, to tell a reference from a word.
export interface Known {
  files: Set<string> // paths relative to /work, of the tree and the changes
  repo?: string // owner/name on GitHub
  commits?: string[] // full or short hashes of the branch's commits
  ports?: number[] // ports something listens on in the sandbox
  turns?: number // how many turns the conversation has had
}

// A reference inside the app; links elsewhere are plain URLs.
export type Ref =
  | { kind: "file"; path: string; from?: number; to?: number }
  | { kind: "port"; port: number }
  | { kind: "turn"; turn: number }
  | { kind: "run"; id: string }

// A run's address in the app, as messages name other runs.
const runPath = /^\/runs\/([0-9a-f][0-9a-f-]{7,63})$/

const workRoot = /^(?:\/work\/|\.\/)/

// resolvePath finds the file a token names: its path, a path under /work,
// or a file name or tail of a path that only one file has.
export function resolvePath(token: string, files: Set<string>): string | undefined {
  const t = token.replace(workRoot, "")
  if (!t || t.endsWith("/")) return undefined
  if (files.has(t)) return t
  if (!t.includes(".") && !t.includes("/")) return undefined
  let found: string | undefined
  for (const f of files) {
    if (f.endsWith(`/${t}`)) {
      if (found) return undefined
      found = f
    }
  }
  return found
}

export function refHref(ref: Ref): string {
  if (ref.kind === "port") return `#fx-port=${ref.port}`
  if (ref.kind === "turn") return `#fx-turn=${ref.turn}`
  if (ref.kind === "run") return `/runs/${ref.id}`
  const lines = ref.from ? `&l=${ref.from}${ref.to && ref.to !== ref.from ? `-${ref.to}` : ""}` : ""
  return `#fx-file=${encodeURIComponent(ref.path)}${lines}`
}

export function parseRefHref(href: string): Ref | undefined {
  const run = runPath.exec(href)
  if (run) return { kind: "run", id: run[1] }
  const port = /^#fx-port=(\d+)$/.exec(href)
  if (port) return { kind: "port", port: Number(port[1]) }
  const turn = /^#fx-turn=(\d+)$/.exec(href)
  if (turn) return { kind: "turn", turn: Number(turn[1]) }
  const file = /^#fx-file=([^&]+)(?:&l=(\d+)(?:-(\d+))?)?$/.exec(href)
  if (!file) return undefined
  const from = file[2] ? Number(file[2]) : undefined
  return { kind: "file", path: decodeURIComponent(file[1]), from, to: file[3] ? Number(file[3]) : from }
}

// One reference found in a text: where it is and where it leads, inside
// the app (ref) or out (url).
export interface Found {
  start: number
  end: number
  text: string
  ref?: Ref
  url?: string
}

// Text that is already a link is left alone: URLs and markdown links.
const skip = /https?:\/\/[^\s)>\]]+|\[[^\]\n]*\]\([^)\n]*\)/g
const candidate = /(?<![\w/])\/runs\/[0-9a-f][0-9a-f-]{7,63}\b|\b[Tt]urn \d{1,4}\b|(?:localhost|127\.0\.0\.1|0\.0\.0\.0):(\d{2,5})\b|(?<![\w#])#(\d{1,6})\b|\b[0-9a-f]{7,40}\b|[\w@][\w@.-]*(?:\/[\w@.-]+)*(?::\d+(?:[-–]\d+)?)?/g

// matchOne tells where one candidate leads, if anywhere.
function matchOne(raw: string, known: Known): { ref?: Ref; url?: string; text: string } | undefined {
  const port = /^(?:localhost|127\.0\.0\.1|0\.0\.0\.0):(\d{2,5})$/.exec(raw)
  if (port) return known.ports?.includes(Number(port[1])) ? { ref: { kind: "port", port: Number(port[1]) }, text: raw } : undefined
  const run = runPath.exec(raw)
  if (run) return { ref: { kind: "run", id: run[1] }, text: raw }
  const turn = /^[Tt]urn (\d+)$/.exec(raw)
  if (turn) {
    const n = Number(turn[1])
    return known.turns && n >= 1 && n <= known.turns ? { ref: { kind: "turn", turn: n }, text: raw } : undefined
  }
  const issue = /^#(\d+)$/.exec(raw)
  if (issue) return known.repo ? { url: `https://github.com/${known.repo}/issues/${issue[1]}`, text: raw } : undefined
  if (/^[0-9a-f]{7,40}$/.test(raw)) {
    const sha = known.commits?.find((c) => c.startsWith(raw) || raw.startsWith(c))
    if (sha && known.repo) return { url: `https://github.com/${known.repo}/commit/${sha}`, text: raw }
    if (sha) return undefined
  }
  // A path, perhaps with lines; a sentence's full stop or comma is not
  // part of it.
  const text = raw.replace(/[.,;:]+$/, "")
  const m = /^(.*?)(?::(\d+)(?:[-–](\d+))?)?$/.exec(text)
  if (!m) return undefined
  const path = resolvePath(m[1], known.files)
  if (!path) return undefined
  const from = m[2] ? Number(m[2]) : undefined
  return { ref: { kind: "file", path, from, to: m[3] ? Number(m[3]) : from }, text }
}

// findRefs finds the references in plain text.
export function findRefs(text: string, known: Known): Found[] {
  const out: Found[] = []
  const taken: [number, number][] = []
  for (const m of text.matchAll(skip)) taken.push([m.index, m.index + m[0].length])
  for (const m of text.matchAll(candidate)) {
    const start = m.index
    if (taken.some(([a, b]) => start >= a && start < b)) continue
    const hit = matchOne(m[0], known)
    if (hit) out.push({ start, end: start + hit.text.length, text: hit.text, ref: hit.ref, url: hit.url })
  }
  return out
}

// linkifyMarkdown turns the references in markdown into links: in plain
// text, and inline code that is a reference as a whole. Code blocks are
// left as they are.
export function linkifyMarkdown(md: string, known: Known): string {
  let fence: string | undefined
  return md
    .split("\n")
    .map((line) => {
      const f = /^\s*(`{3,}|~{3,})/.exec(line)
      if (f) {
        if (!fence) fence = f[1][0]
        else if (f[1][0] === fence) fence = undefined
        return line
      }
      if (fence) return line
      return line.replace(/(`+)([^`]+?)\1|([^`]+)/g, (whole, ticks: string | undefined, code: string | undefined, plain: string | undefined) => {
        if (ticks && code) {
          const hit = matchOne(code.trim(), known)
          if (!hit || hit.text !== code.trim()) return whole
          return `[${whole}](${hit.url ?? refHref(hit.ref!)})`
        }
        if (!plain) return whole
        let out = ""
        let at = 0
        for (const r of findRefs(plain, known)) {
          out += plain.slice(at, r.start) + `[${r.text}](${r.url ?? refHref(r.ref!)})`
          at = r.end
        }
        return out + plain.slice(at)
      })
    })
    .join("\n")
}

const importExts = ["", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".mts", ".cts", ".json", ".css", ".scss", ".vue", ".svelte"]

// resolveImport finds the file an import names: relative to the file it
// is in, or "@/…" for the source folder, as Vite and TypeScript set it up.
export function resolveImport(from: string, spec: string, files: Set<string>): string | undefined {
  let base: string
  if (spec.startsWith("./") || spec.startsWith("../")) {
    const parts = from.split("/").slice(0, -1)
    for (const p of spec.split("/")) {
      if (p === "..") parts.pop()
      else if (p !== ".") parts.push(p)
    }
    base = parts.join("/")
  } else if (spec.startsWith("@/")) {
    base = `src/${spec.slice(2)}`
  } else return undefined
  for (const ext of importExts) if (files.has(base + ext)) return base + ext
  for (const ext of importExts.slice(1)) if (files.has(`${base}/index${ext}`)) return `${base}/index${ext}`
  return undefined
}

// A Note is a place in the code the user points the agent to: lines of a
// file, with something to say about them or not. key is the file's diff
// when the note was made, to tell when the lines may have changed since.
export interface Note {
  id: string
  path: string
  from: number
  to: number
  // whether the lines are of the file as it is, or removed ones
  side: "new" | "old"
  lang: string
  snippet: string
  text: string
  key: string
}

export function lineLabel(n: Pick<Note, "from" | "to">): string {
  return n.from === n.to ? `${n.from}` : `${n.from}-${n.to}`
}

// formatMessage puts what the user wrote and the notes into one message,
// as markdown the agent reads and the conversation shows with links.
export function formatMessage(text: string, notes: Note[]): string {
  if (notes.length === 0) return text
  const parts = notes.map((n) => {
    const where = `\`${n.path}:${lineLabel(n)}\`${n.side === "old" ? " (removed lines)" : ""}`
    const fence = n.snippet.includes("```") ? "~~~~" : "```"
    return [where, `${fence}${n.lang}`, n.snippet, fence, n.text.trim()].filter(Boolean).join("\n")
  })
  const head = notes.some((n) => n.text.trim()) ? (notes.length === 1 ? "My comment on the code:" : "My comments on the code:") : "These lines:"
  return [text.trim(), `${head}\n\n${parts.join("\n\n")}`].filter(Boolean).join("\n\n")
}

// A Touch is a tool call of the agent that changed a file, in its turn.
export interface Touch {
  turn: number
  key: string
}

// touchesOf tells, for every file the agent changed with its tools, in
// which turns and where in the conversation.
export function touchesOf(items: Item[]): Map<string, Touch[]> {
  const out = new Map<string, Touch[]>()
  let turn = 1
  for (const it of items) {
    if (it.kind === "turn") turn++
    if (it.kind !== "tool") continue
    for (const d of it.tool.diffs ?? []) {
      const path = d.path.replace(workRoot, "").replace(/^\/+/, "")
      const list = out.get(path) ?? []
      if (!list.some((t) => t.turn === turn)) list.push({ turn, key: it.key })
      out.set(path, list)
    }
  }
  return out
}

// A Turn is one exchange of the conversation: where it starts, and the
// first words of the agent's answer, to know it again by.
export interface Turn {
  turn: number
  key: string
  said: string
}

// turnsOf lists the conversation's turns, numbered as touchesOf numbers
// them, each with the start of what the agent answered in it.
export function turnsOf(items: Item[]): Turn[] {
  const out: Turn[] = []
  let turn = 1
  let cur: Turn | undefined
  for (const it of items) {
    if (it.kind === "turn") {
      turn++
      cur = undefined
      continue
    }
    if (!cur && (it.kind === "user" || it.kind === "assistant")) {
      cur = { turn, key: it.key, said: "" }
      out.push(cur)
    }
    if (cur && !cur.said && it.kind === "assistant") cur.said = gist(it.text)
  }
  return out
}

// gist is the start of a text, plain and in one line: its first sentence,
// or its first words.
export function gist(md: string, max = 72): string {
  const plain = md
    .replace(/```[\s\S]*?(```|$)/g, " ")
    .replace(/\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/[`*_#>]+/g, "")
    .replace(/\s+/g, " ")
    .trim()
  const sentence = /^(.+?[.!?:])(\s|$)/.exec(plain)?.[1] ?? plain
  if (sentence.length <= max) return sentence
  const cut = sentence.slice(0, max)
  return `${cut.slice(0, Math.max(cut.lastIndexOf(" "), max - 12)).trimEnd()}…`
}

// splitLinks parts plain text at the markdown links in it, as a person's
// message names other runs: "[Fix the cart](/runs/…)". Other text stays.
export function splitLinks(text: string): ({ text: string } | { text: string; href: string })[] {
  const out: ({ text: string } | { text: string; href: string })[] = []
  let at = 0
  for (const m of text.matchAll(/\[([^\]\n]+)\]\(([^)\s]+)\)/g)) {
    if (m.index > at) out.push({ text: text.slice(at, m.index) })
    out.push({ text: m[1], href: m[2] })
    at = m.index + m[0].length
  }
  if (at < text.length) out.push({ text: text.slice(at) })
  return out
}
