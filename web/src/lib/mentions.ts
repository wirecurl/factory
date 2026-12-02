// Mentions are what "@" offers in a run's composer: the run's files, its
// earlier turns, its commits and the ports of its preview. A chosen one is
// written into the message as the agent reads it best, and as the
// conversation then shows it as a link: a path, "turn 3" with the start of
// its answer, a short hash, localhost and a port.

export type MentionKind = "file" | "turn" | "commit" | "port" | "run" | "issue" | "pull"

export interface Mention {
  kind: MentionKind
  // what the list shows, and what is matched first
  label: string
  // a second, muted part: a folder, the start of an answer, a subject
  detail?: string
  // what goes into the message
  insert: string
  // the part of the list it stands in with nothing typed
  group: string
  // found by a search elsewhere, such as GitHub's: it fits the query even
  // where its name does not show why
  found?: boolean
}

// mentionAt finds the "@" being typed before the caret: where it starts
// and what follows it. An "@" inside a word, such as an e-mail address,
// is not one.
export function mentionAt(text: string, caret: number): { start: number; query: string } | undefined {
  const m = /(^|\s)@([^\s@]*)$/.exec(text.slice(0, caret))
  if (!m) return undefined
  return { start: caret - m[2].length - 1, query: m[2] }
}

// Lines asked for after a file, as in "@PaymentForm.tsx:21-24".
const linesPart = /:(\d+(?:-\d*)?)?$/

function tier(m: Mention, q: string): number {
  const label = m.label.toLowerCase()
  if (label.startsWith(q)) return 0
  if (label.split(/[-_./\s]+/).some((w) => w.startsWith(q))) return 1
  if (label.includes(q)) return 2
  if (m.kind === "file" && m.insert.toLowerCase().includes(q)) return 3
  if (m.detail?.toLowerCase().includes(q)) return 4
  if (m.found) return 5
  return -1
}

// matchMentions lists what fits the query, best first, as many as a list
// shows. Lines after a file's name stay with the files it offers.
export function matchMentions(all: Mention[], query: string, limit = 40): Mention[] {
  const lines = linesPart.exec(query)
  const q = (lines ? query.slice(0, lines.index) : query).trim().toLowerCase()
  const pool = lines ? all.filter((m) => m.kind === "file") : all
  const found =
    q === ""
      ? pool
      : pool
          .map((m, i) => ({ m, i, t: tier(m, q) }))
          .filter((x) => x.t >= 0)
          .sort((a, b) => a.t - b.t || a.i - b.i)
          .map((x) => x.m)
  const span = lines?.[1]?.replace(/-$/, "")
  return found.slice(0, limit).map((m) => (span ? { ...m, insert: `${m.insert}:${span}` } : m))
}

// A Chosen mention stands in the text as a token: "@" and its name, drawn
// as a pill. The message the agent gets holds what it names in full.
export interface Chosen {
  token: string
  kind: MentionKind
  insert: string
}

// tokenFor names a mention in the text: its label, with lines asked for
// after a file; a name another chosen mention already has gets its folder.
export function tokenFor(m: Mention, chosen: Chosen[]): string {
  const lines = m.kind === "file" ? /:(\d+(?:-\d+)?)$/.exec(m.insert)?.[0] ?? "" : ""
  const path = lines ? m.insert.slice(0, -lines.length) : m.insert
  const token = `@${m.label}${lines}`
  const other = chosen.find((c) => c.token === token && c.insert !== m.insert)
  return other ? `@${path}${lines}` : token
}

// insertMention puts a mention's token in place of the "@" and what was
// typed after it, with a space after it, and tells where the caret goes.
export function insertMention(text: string, at: { start: number; query: string }, token: string): { text: string; caret: number } {
  const end = at.start + 1 + at.query.length
  const rest = text.slice(end)
  const put = token + (rest.startsWith(" ") ? "" : " ")
  return { text: text.slice(0, at.start) + put + rest, caret: at.start + put.length + (rest.startsWith(" ") ? 1 : 0) }
}

// A token ends where a word would: not before a letter, digit or more of
// a path.
const tokenEnd = /^(?:$|[^\w./:-]|[.:](?:$|\s))/

// mentionSpans cuts text into plain parts and the tokens of chosen
// mentions, in order.
export function mentionSpans(text: string, chosen: Chosen[]): ({ text: string } | { text: string; chosen: Chosen })[] {
  const out: ({ text: string } | { text: string; chosen: Chosen })[] = []
  const byLength = [...chosen].sort((a, b) => b.token.length - a.token.length)
  let plain = ""
  for (let i = 0; i < text.length; ) {
    const before = i === 0 ? " " : text[i - 1]
    const hit = text[i] === "@" && /\s|[([{"']/.test(before) ? byLength.find((c) => text.startsWith(c.token, i) && tokenEnd.test(text.slice(i + c.token.length))) : undefined
    if (hit) {
      if (plain) out.push({ text: plain })
      plain = ""
      out.push({ text: hit.token, chosen: hit })
      i += hit.token.length
    } else {
      plain += text[i]
      i++
    }
  }
  if (plain) out.push({ text: plain })
  return out
}

// expandMentions writes what the chosen mentions name in place of their
// tokens, for the agent.
export function expandMentions(text: string, chosen: Chosen[]): string {
  return mentionSpans(text, chosen)
    .map((s) => ("chosen" in s ? s.chosen.insert : s.text))
    .join("")
}

// What a run offers to mention, in the order the list shows it with
// nothing typed: changed files, earlier turns, the branch's commits, the
// preview's ports, then the other files.
export function runMentions(r: {
  changed: string[]
  files: Iterable<string>
  turns: { turn: number; said: string }[]
  commits: { sha: string; subject: string }[]
  ports: { port: number; command?: string }[]
  // other runs, and the issues and pull requests of the run's repository
  runs?: OtherRun[]
  issues?: { number: number; title: string; pull?: boolean }[]
}): Mention[] {
  const file = (path: string, changed: boolean): Mention => {
    const at = path.lastIndexOf("/")
    return { kind: "file", label: path.slice(at + 1), detail: at < 0 ? undefined : path.slice(0, at), insert: path, group: changed ? "Changed files" : "Files" }
  }
  const changed = new Set(r.changed)
  const rest = [...r.files].filter((f) => !changed.has(f)).sort()
  return [
    ...r.changed.map((f) => file(f, true)),
    ...[...r.turns].reverse().map((t): Mention => ({ kind: "turn", label: `Turn ${t.turn}`, detail: t.said || undefined, insert: t.said ? `turn ${t.turn} ("${t.said}")` : `turn ${t.turn}`, group: "Conversation" })),
    ...(r.issues ?? []).map((i): Mention => ({
      kind: i.pull ? "pull" : "issue",
      label: `#${i.number}`,
      detail: i.title,
      insert: `#${i.number} (${i.title})`,
      group: "Issues and pull requests",
      found: true,
    })),
    ...(r.runs ?? []).map(runMention),
    ...r.commits.map((c): Mention => ({ kind: "commit", label: c.sha.slice(0, 7), detail: c.subject, insert: c.sha.slice(0, 7), group: "Commits" })),
    ...r.ports.map((p): Mention => ({ kind: "port", label: `localhost:${p.port}`, detail: p.command, insert: `localhost:${p.port}`, group: "Preview" })),
    ...rest.map((f) => file(f, false)),
  ]
}

// OtherRun is what "@" needs of another run.
export interface OtherRun {
  id: string
  title: string
  state: string
  repo?: string
  branch?: string
  pull?: number
}

// runMention names another run: a link to it, which the conversation shows
// with its title, and where its work is, so the agent can fetch it.
function runMention(o: OtherRun): Mention {
  const title = o.title.replace(/[[\]]/g, "").trim() || "a run"
  const where = [o.repo, o.branch && `branch ${o.branch}`, o.pull && `pull request #${o.pull}`].filter(Boolean).join(", ")
  return {
    kind: "run",
    label: title,
    detail: [o.repo, o.state].filter(Boolean).join(" · ") || undefined,
    insert: `[${title}](/runs/${o.id})${where ? ` (another run: ${where})` : ""}`,
    group: "Runs",
  }
}
