// What the overview says about the server, read off the data the interface
// already has: runs, machines, profiles, credentials and settings. Nothing
// here is counted that the server does not report; what it does not know
// (slots, a queue, who changed a profile) is left out rather than guessed.
// See design/factory-ui-e/SPEC.md, "Overview".

import type {
  AgentKind, Credential, CredentialKindInfo, DomainsView, EgressView, GitView, HostView, ImagesView, Profile,
  Run, Settings, UserView,
} from "./api.ts"
import { plural } from "./hosts.ts"
import { bucket, viewState } from "./states.ts"

const minute = 60_000
const day = 86_400_000
const week = 7 * day

function at(iso?: string): number {
  const t = iso ? Date.parse(iso) : NaN
  return Number.isNaN(t) ? 0 : t
}

function title(run: Pick<Run, "title" | "id">): string {
  return run.title || `Run ${run.id.slice(-6)}`
}

// statusSentence says in one or two sentences what the server is doing:
// "5 runs are active on 3 machines. 2 are waiting for you." A server with
// nothing going on says what rests instead.
export function statusSentence(runs: Pick<Run, "state" | "container" | "host">[]): string {
  if (runs.length === 0) return "Nothing has run here yet. Describe a task below and an agent starts on it."
  const active = runs.filter((r) => bucket(r) === "working")
  const waiting = runs.filter((r) => bucket(r) === "needs-you").length
  const parts: string[] = []
  if (active.length > 0) {
    // Only runs that have a machine count; a run that waits for one has none.
    const machines = new Set(active.map((r) => r.host).filter(Boolean)).size
    parts.push(`${active.length === 1 ? "1 run is" : `${active.length} runs are`} active${machines > 0 ? ` on ${plural(machines, "machine")}` : ""}.`)
  } else {
    parts.push("Nothing is running.")
  }
  if (waiting > 0) {
    // Beside the active runs the number alone reads well; alone it needs its noun.
    parts.push(active.length > 0
      ? `${waiting} ${waiting === 1 ? "is" : "are"} waiting for you.`
      : `${waiting === 1 ? "1 run is" : `${waiting} runs are`} waiting for you.`)
  } else if (active.length > 0) {
    parts.push("Nothing waits for you.")
  } else {
    const states = runs.map(viewState)
    const ready = states.filter((s) => s === "idle").length
    const asleep = states.filter((s) => s === "sleeping").length
    if (ready > 0 && asleep > 0) parts.push(`${ready === 1 ? "1 run is" : `${ready} runs are`} ready, ${asleep} ${asleep === 1 ? "is" : "are"} asleep.`)
    else if (ready > 0) parts.push(`${ready === 1 ? "1 run is" : `${ready} runs are`} ready for the next message.`)
    else if (asleep > 0) parts.push(`${asleep === 1 ? "1 run is" : `${asleep} runs are`} asleep and wake with a message.`)
  }
  return parts.join(" ")
}

// waitingHint is the line beside "Needs you".
export function waitingHint(n: number): string {
  return `${n === 1 ? "1 run is" : `${n} runs are`} paused until you answer`
}

export interface WeekFigures {
  started: number
  prsOpened: number
  prsMerged: number
  failed: number
}

// weekFigures counts what happened in the last seven days. The server keeps
// no time of a merge; a merged pull request counts when it was opened in the
// week or its run last changed in it, which is when the merge was noticed.
export function weekFigures(runs: Run[], now = Date.now()): WeekFigures {
  const inWeek = (iso?: string) => at(iso) > now - week
  const prs = runs.flatMap((r) => (r.repo?.pullRequest ? [{ run: r, pr: r.repo.pullRequest }] : []))
  return {
    started: runs.filter((r) => inWeek(r.created)).length,
    prsOpened: prs.filter((x) => inWeek(x.pr.opened)).length,
    prsMerged: prs.filter((x) => x.pr.state === "merged" && (inWeek(x.pr.opened) || inWeek(x.run.updated))).length,
    failed: runs.filter((r) => r.state === "failed" && inWeek(r.updated)).length,
  }
}

// weekTokens adds up what this server's runs used through every credential
// in the last seven days.
export function weekTokens(credentials: Credential[]): number | undefined {
  const uses = credentials.flatMap((c) => (c.factory ? [c.factory.week] : []))
  if (uses.length === 0) return undefined
  return uses.reduce((n, u) => n + u.tokens.input + u.tokens.cacheWrite + (u.tokens.cacheHour ?? 0) + u.tokens.cacheRead + u.tokens.output, 0)
}

// durationWords says one of the server's durations ("30m", "14d", "never")
// in words: "30 min", "14 days", "never".
export function durationWords(s?: string): string | undefined {
  if (!s) return undefined
  if (s === "never") return "never"
  const units: Record<string, number> = { ms: 1, s: 1000, m: minute, h: 60 * minute, d: day }
  let ms = 0
  let matched = false
  for (const m of s.matchAll(/(\d+(?:\.\d+)?)(ms|s|m|h|d)/g)) {
    ms += Number(m[1]) * units[m[2]]
    matched = true
  }
  if (!matched) return s
  if (ms < minute) return ms === 0 ? "right away" : `${Math.round(ms / 1000)} s`
  if (ms < 60 * minute) return `${Math.round(ms / minute)} min`
  if (ms < day) {
    const h = Math.floor(ms / (60 * minute))
    const m = Math.round((ms % (60 * minute)) / minute)
    return m ? `${h} h ${m} min` : `${h} h`
  }
  return plural(Math.round(ms / day), "day")
}

// resetWords says when a usage window starts over: "resets in 1 h 52 min"
// within a day, "resets Mon 09:00" after that.
export function resetWords(epochSeconds: number | undefined, now = Date.now()): string | undefined {
  if (!epochSeconds) return undefined
  const ms = epochSeconds * 1000 - now
  if (ms <= 0) return "resets now"
  if (ms < day) {
    const m = Math.max(1, Math.ceil(ms / minute))
    return `resets in ${m < 60 ? `${m} min` : `${Math.floor(m / 60)} h${m % 60 ? ` ${m % 60} min` : ""}`}`
  }
  const d = new Date(epochSeconds * 1000)
  const weekday = d.toLocaleDateString("en", { weekday: "short" })
  const time = d.toLocaleTimeString("en", { hour: "2-digit", minute: "2-digit", hourCycle: "h23" })
  return `resets ${weekday} ${time}`
}

// gigabytes says an image or disk size the short way: "4.1 GB", "820 MB".
export function gigabytes(n: number): string {
  if (n >= 2 ** 30) return `${(n / 2 ** 30).toFixed(1)} GB`
  return `${Math.max(1, Math.round(n / 2 ** 20))} MB`
}

function ageWords(iso: string | undefined, now: number): string {
  const s = Math.max(0, (now - at(iso)) / 1000)
  if (s < 3600) return "just now"
  if (s < 86400) return `${Math.floor(s / 3600)} h ago`
  const days = Math.floor(s / 86400)
  return days === 1 ? "yesterday" : `${days} days ago`
}

function dateWords(iso: string): string {
  return new Date(iso).toLocaleDateString("en", { month: "short", day: "numeric" })
}

// ---- Platform: one line per configuration area ------------------------

export function profilesLine(profiles: Profile[]): string {
  if (profiles.length === 0) return "No profile yet"
  const main = profiles.find((p) => p.role === "worker" && p.default)
  return [plural(profiles.length, "profile"), main && `default is ${main.name}`].filter(Boolean).join(" · ")
}

// credentialState says in a word or two whether a credential works.
export function credentialState(c: Credential, now = Date.now()): string {
  const refused = c.lastErrorAt && (!c.lastUsed || c.lastErrorAt >= c.lastUsed) && (c.lastStatus ?? 0) >= 400
  if (refused) return "refused"
  if (c.check && !c.check.ok && (!c.lastUsed || c.check.at > c.lastUsed)) return "check failed"
  if (c.expiresAt) {
    const left = at(c.expiresAt) - now
    if (left <= 0) return "expired"
    if (left < 30 * day) return left < day ? "expires today" : `expires in ${plural(Math.floor(left / day), "day")}`
  }
  if (c.check?.ok || c.lastUsed) return "valid"
  return "not used yet"
}

export function credentialsLine(credentials: Credential[], now = Date.now()): string {
  if (credentials.length === 0) return "None connected, so runs cannot start"
  // What does not work comes first: that is what the line is read for.
  const ranked = credentials
    .map((c) => ({ c, state: credentialState(c, now) }))
    .sort((a, b) => Number(a.state === "valid") - Number(b.state === "valid") || Number(b.c.default) - Number(a.c.default))
  const shown = ranked.slice(0, 2).map((x) => `${x.c.name} ${x.state}`)
  if (ranked.length > 2) shown.push(`${ranked.length - 2} more`)
  return shown.join(" · ")
}

export function gitLine(git: GitView, repositories: number): string {
  const repos = repositories > 0 ? `${plural(repositories, "repository", "repositories")} in use` : undefined
  if (!git.token) return ["Not connected, public repositories only", repos].filter(Boolean).join(" · ")
  return [git.git.login ? `Connected as ${git.git.login}` : "Connected", repos].filter(Boolean).join(" · ")
}

export function networkLine(egress: EgressView): string {
  const reach = egress.policy.open ? "Any public address" : plural(egress.policy.allow.length, "allowed host")
  const denied = egress.totals.denied
  return `${reach} · ${denied > 0 ? `${plural(denied, "request")} blocked since start` : "nothing blocked since start"}`
}

export function imageLine(images: ImagesView, now = Date.now()): string {
  const s = images.server
  if (s.build.running) return `Building now${s.present ? `, ${s.image.name} stays in use until it is done` : ""}`
  if (!s.present) return s.build.error ? "The last build failed" : "Not built yet"
  return [s.image.name, s.image.size ? gigabytes(s.image.size) : undefined, s.image.created && `built ${ageWords(s.image.created, now)}`].filter(Boolean).join(" · ")
}

export function lifetimesLine(settings: Settings): string {
  const sleep = durationWords(settings.idleTimeout)
  const keep = durationWords(settings.keep)
  return [
    sleep && (sleep === "never" ? "Sandboxes stay awake" : sleep === "right away" ? "Sleep right away" : `Sleep after ${sleep}`),
    keep && (keep === "never" ? "work kept for good" : `delete after ${keep}`),
  ].filter(Boolean).join(" · ")
}

export function membersLine(users: UserView[], invites: number): string {
  const admins = users.filter((u) => u.role === "admin").length
  return [plural(users.length, "member"), plural(admins, "admin"), invites > 0 && `${plural(invites, "invite")} open`].filter(Boolean).join(" · ")
}

export function domainsLine(domains: DomainsView, now = Date.now()): string {
  const web = domains.web
  if (!web.domain) return "No domain, reached through an SSH tunnel"
  if (!web.https) return `${web.domain} · plain HTTP`
  const cert = domains.certificates.find((c) => c.for === "interface")
  if (!cert) return `${web.domain} · no certificate yet`
  switch (cert.state) {
    case "valid":
      return `${web.domain} · certificate valid${cert.notAfter && at(cert.notAfter) > now ? ` until ${dateWords(cert.notAfter)}` : ""}`
    case "obtaining":
      return `${web.domain} · getting a certificate`
    case "failed":
      return `${web.domain} · certificate failed, retrying`
    default:
      return `${web.domain} · waiting for a certificate`
  }
}

// ---- Activity ----------------------------------------------------------

export interface ActivityEntry {
  key: string
  time: string
  title: string
  sub: string
  href?: string
}

export interface ActivityInput {
  runs: Run[]
  // the person looking, who is "you" in the lines
  me?: string
  profiles?: Profile[]
  agents?: AgentKind[]
  hosts?: Pick<HostView, "id" | "name" | "created" | "removed" | "removedWhy" | "info">[]
  credentials?: Credential[]
  kinds?: CredentialKindInfo[]
  users?: UserView[]
  images?: ImagesView
}

// Two things closer than this count as one moment: a run that failed right
// as it started, profiles saved together.
const moment = minute

// activity is what happened on the server, newest first: runs that started,
// failed or were cut off, pull requests, and changes to profiles,
// credentials, machines, members and the image. The server keeps no log of
// these; each is read off the time an object records.
export function activity(input: ActivityInput): ActivityEntry[] {
  const { runs, me } = input
  const who = (name?: string) => (name && me && name === me ? "you" : name || undefined)
  const hostName = new Map((input.hosts ?? []).map((h) => [h.id, h.name]))
  const profileName = new Map((input.profiles ?? []).map((p) => [p.id, p.name]))
  const out: ActivityEntry[] = []
  const add = (e: Omit<ActivityEntry, "sub"> & { sub: (string | false | undefined)[] }) => {
    if (!e.time) return
    out.push({ ...e, sub: e.sub.filter(Boolean).join(" · ") })
  }

  for (const r of runs) {
    const href = `/runs/${r.id}`
    const host = r.host ? hostName.get(r.host) : undefined
    const profile = r.profile ? profileName.get(r.profile) : undefined
    const ended = r.state === "failed" || r.state === "interrupted" || r.state === "expired"
    const endedAt = r.state === "expired" ? (r.expiresAt ?? r.updated) : r.updated
    // A run that ended the moment it started says only that it ended.
    if (!ended || at(endedAt) - at(r.created) >= moment) {
      add({
        key: `${r.id}/started`, time: r.created, href, title: `${title(r)} started`,
        sub: [who(r.owner), r.repo?.name ?? "no repository", [profile, host && `on ${host}`].filter(Boolean).join(" ")],
      })
    }
    if (r.state === "failed") {
      add({ key: `${r.id}/failed`, time: r.updated, href, title: `${title(r)} failed`, sub: [who(r.owner), `the last turn failed${host ? ` on ${host}` : ""}`] })
    } else if (r.state === "interrupted") {
      add({ key: `${r.id}/interrupted`, time: r.updated, href, title: `${title(r)} was interrupted`, sub: [who(r.owner), "the sandbox stopped in the middle of a turn"] })
    } else if (r.state === "expired") {
      add({ key: `${r.id}/expired`, time: endedAt, href, title: `${title(r)} expired`, sub: [who(r.owner), r.expiredWhy ?? "sandbox and work state removed"] })
    }
    const pr = r.repo?.pullRequest
    if (pr) {
      add({ key: `${r.id}/pr`, time: pr.opened, href, title: `Pull request #${pr.number} opened`, sub: [who(pr.by ?? r.owner), title(r), r.repo?.name] })
      // The server notices a merge or a close when it looks the pull request
      // up again and saves the run: its last change is the best time known.
      if (pr.state !== "open" && at(r.updated) > at(pr.opened)) {
        add({ key: `${r.id}/pr-${pr.state}`, time: r.updated, href, title: `Pull request #${pr.number} ${pr.state}`, sub: [who(r.owner), title(r)] })
      }
    }
  }

  // Several things of one kind in the same moment, such as the built-in
  // profiles on the first start or people invited together, are one line
  // rather than a column of the same words.
  const once = <T>(items: T[], time: (t: T) => string, one: (t: T) => void, many: (group: T[]) => void) => {
    const sorted = items.filter((t) => at(time(t)) > 0).sort((a, b) => at(time(b)) - at(time(a)))
    for (let i = 0; i < sorted.length;) {
      let j = i + 1
      while (j < sorted.length && at(time(sorted[i])) - at(time(sorted[j])) < moment) j++
      if (j - i === 1) one(sorted[i])
      else many(sorted.slice(i, j))
      i = j
    }
  }
  const names = (list: { name: string }[]) => list.map((x) => x.name).join(", ")

  const agentName = new Map((input.agents ?? []).map((a) => [a.id, a.name]))
  const changed = (p: Profile) => at(p.updated) - at(p.created) >= moment
  once(input.profiles ?? [], (p) => p.updated, (p) => add({
    key: `profile/${p.id}`, time: p.updated, href: `/settings/profiles/${p.id}`, title: `Profile ${p.name} ${changed(p) ? "changed" : "added"}`,
    sub: [agentName.get(p.agent) ?? p.agent, p.config?.model, p.role === "advisor" ? "advisor" : p.default && "default for new runs"],
  }), (group) => add({
    key: `profiles/${group[0].id}`, time: group[0].updated, href: "/settings/profiles",
    title: `${group.length} profiles ${group.some(changed) ? "changed" : "added"}`, sub: [names(group)],
  }))

  const kindLabel = new Map((input.kinds ?? []).map((k) => [k.kind, k.label]))
  once(input.credentials ?? [], (c) => c.created, (c) => add({
    key: `credential/${c.id}`, time: c.created, href: "/settings/credentials", title: `Credential ${c.name} added`,
    sub: [kindLabel.get(c.kind) ?? c.kind, c.ownerName && `belongs to ${c.ownerName}`],
  }), (group) => add({ key: `credentials/${group[0].id}`, time: group[0].created, href: "/settings/credentials", title: `${group.length} credentials added`, sub: [names(group)] }))

  const hosts = input.hosts ?? []
  once(hosts, (h) => h.created, (h) => add({
    key: `host/${h.id}`, time: h.created, href: `/settings/hosts/${h.id}`, title: `Machine ${h.name} added`,
    sub: [h.info && `${plural(h.info.cpus, "core")} · ${gigabytes(h.info.memTotal)} memory`],
  }), (group) => add({ key: `hosts/${group[0].id}`, time: group[0].created, href: "/settings/hosts", title: `${group.length} machines added`, sub: [names(group)] }))
  for (const h of hosts) {
    if (h.removed) add({ key: `host/${h.id}/removed`, time: h.removed, href: "/settings/hosts", title: `Machine ${h.name} removed`, sub: [h.removedWhy] })
  }

  once(input.users ?? [], (u) => u.created, (u) => add({
    key: `user/${u.id}`, time: u.created, href: "/settings/people", title: `Member ${u.name} added`, sub: [u.role === "admin" ? "admin" : "member"],
  }), (group) => add({ key: `users/${group[0].id}`, time: group[0].created, href: "/settings/people", title: `${group.length} members added`, sub: [names(group)] }))

  const image = input.images?.server
  if (image?.present && image.image.created) {
    add({ key: "image", time: image.image.created, href: "/settings/image", title: "Sandbox image built", sub: [image.image.name, image.image.size ? gigabytes(image.image.size) : undefined] })
  }

  return out.sort((a, b) => at(b.time) - at(a.time))
}

// repositoriesInUse counts the repositories runs work in.
export function repositoriesInUse(runs: Run[]): number {
  return new Set(runs.flatMap((r) => (r.repo ? [r.repo.name] : []))).size
}
