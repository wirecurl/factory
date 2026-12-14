import assert from "node:assert/strict"
import { test } from "node:test"

import type { Credential, Profile, Run } from "./api.ts"
import {
  activity, credentialsLine, durationWords, lifetimesLine, profilesLine, resetWords, statusSentence, weekFigures, weekTokens,
} from "./overview.ts"

const now = Date.parse("2026-11-30T12:00:00Z")
const ago = (min: number) => new Date(now - min * 60000).toISOString()

let n = 0
function run(o: Partial<Run>): Run {
  n++
  return { id: `run-${n}`, owner: "ada", image: "", runtime: "runc", state: "idle", turns: 1, keep: "14d", created: ago(60), updated: ago(10), ...o }
}

test("the status sentence counts active runs, their machines and who waits", () => {
  const runs = [
    run({ state: "running", container: "c", host: "h1" }),
    run({ state: "running", container: "c", host: "h2" }),
    run({ state: "running", host: "h2" }),
    run({ state: "waiting", container: "c", host: "h1" }),
    run({ state: "waiting", container: "c", host: "h3" }),
    run({ container: "c" }),
  ]
  assert.equal(statusSentence(runs), "3 runs are active on 2 machines. 2 are waiting for you.")
  assert.equal(statusSentence(runs.slice(0, 1)), "1 run is active on 1 machine. Nothing waits for you.")
  assert.equal(statusSentence(runs.slice(3, 4)), "Nothing is running. 1 run is waiting for you.")
})

test("a quiet server says what rests", () => {
  const ready = run({ container: "c" })
  const asleep = Array.from({ length: 13 }, () => run({}))
  assert.equal(statusSentence([ready, ...asleep]), "Nothing is running. 1 run is ready, 13 are asleep.")
  assert.equal(statusSentence(asleep), "Nothing is running. 13 runs are asleep and wake with a message.")
  assert.equal(statusSentence([run({ state: "failed" })]), "Nothing is running.")
  assert.match(statusSentence([]), /^Nothing has run here yet/)
})

test("the week counts runs, pull requests and failures of the last seven days", () => {
  const pr = (opened: number, state: "open" | "merged") => ({ name: "k/s", branch: "b", pullRequest: { number: 1, url: "", title: "", state, opened: ago(opened) } })
  const runs = [
    run({ created: ago(60) }),
    run({ created: ago(8 * 1440), updated: ago(1440), repo: pr(9 * 1440, "merged") }),
    run({ created: ago(2 * 1440), repo: pr(1440, "open") }),
    run({ created: ago(3 * 1440), repo: pr(2 * 1440, "merged") }),
    run({ created: ago(20 * 1440), updated: ago(20 * 1440), repo: pr(20 * 1440, "merged") }),
    run({ state: "failed", created: ago(30), updated: ago(20) }),
    run({ state: "failed", created: ago(10 * 1440), updated: ago(10 * 1440) }),
  ]
  assert.deepEqual(weekFigures(runs, now), { started: 4, prsOpened: 2, prsMerged: 2, failed: 1 })
})

test("tokens of the week add up every credential, and are unknown without one", () => {
  const meter = (t: number) => ({ requests: 1, cost: 0, tokens: { input: t, cacheWrite: 0, cacheRead: t, output: 0 } })
  const cred = (t: number) => ({ factory: { five: meter(0), week: meter(t) } }) as Credential
  assert.equal(weekTokens([cred(1000), cred(500)]), 3000)
  assert.equal(weekTokens([]), undefined)
})

test("durations and resets read as words", () => {
  assert.equal(durationWords("30m"), "30 min")
  assert.equal(durationWords("14d"), "14 days")
  assert.equal(durationWords("1h30m"), "1 h 30 min")
  assert.equal(durationWords("never"), "never")
  assert.equal(durationWords("0s"), "right away")
  assert.equal(lifetimesLine({ idleTimeout: "30m", keep: "14d", maxLifetime: "", maxTurnRuntime: "", standingEvents: "30d", compactAt: 0, handOverAt: 0 }), "Sleep after 30 min · delete after 14 days")
  assert.equal(resetWords(now / 1000 + 6720, now), "resets in 1 h 52 min")
  assert.equal(resetWords(now / 1000 + 600, now), "resets in 10 min")
  assert.match(resetWords(now / 1000 + 3 * 86400, now) ?? "", /^resets [A-Z][a-z]{2} \d\d:\d\d$/)
  assert.equal(resetWords(undefined, now), undefined)
})

test("the credentials line puts what does not work first", () => {
  const c = (o: Partial<Credential>) => ({ id: "c", name: "Key", kind: "anthropic-api-key", provider: "", hint: "", default: false, created: ago(1), requests: 0, ...o }) as Credential
  const max = c({ name: "Claude Max", default: true, check: { at: ago(5), ok: true, message: "" } })
  const key = c({ name: "Team key", expiresAt: new Date(now + 12.5 * 86400000).toISOString(), check: { at: ago(5), ok: true, message: "" } })
  assert.equal(credentialsLine([max, key], now), "Team key expires in 12 days · Claude Max valid")
  assert.equal(credentialsLine([], now), "None connected, so runs cannot start")
})

test("activity lists what happened, newest first, without repeating itself", () => {
  const profile = (id: string, name: string, created: number, updated: number, o: Partial<Profile> = {}) =>
    ({ id, name, role: "worker", agent: "claude", default: false, created: ago(created), updated: ago(updated), ...o }) as Profile
  const runs = [
    run({ id: "a", title: "Dark mode", owner: "ada", created: ago(1), updated: ago(1), host: "h1", profile: "p1", repo: { name: "k/store", branch: "b" } }),
    run({ id: "b", title: "Regenerate client", owner: "bo", state: "failed", created: ago(300), updated: ago(180) }),
    run({ id: "c", title: "Instant failure", state: "failed", created: ago(400), updated: ago(400) }),
  ]
  const list = activity({
    runs, me: "ada", agents: [{ id: "claude", name: "Claude Code", provider: "anthropic" }],
    hosts: [{ id: "h1", name: "fsn1-01", created: ago(9000) }],
    profiles: [profile("p1", "Opus", 9000, 100, { default: true }), profile("p2", "Sonnet", 2000, 2000), profile("p3", "Codex", 2000, 2000)],
  })
  assert.deepEqual(list.map((e) => e.title), [
    "Dark mode started",
    "Profile Opus changed",
    "Regenerate client failed",
    "Regenerate client started",
    "Instant failure failed",
    "2 profiles added",
    "Machine fsn1-01 added",
  ])
  assert.equal(list[0].sub, "you · k/store · Opus on fsn1-01")
  assert.equal(list[1].sub, "Claude Code · default for new runs")
  assert.equal(list[5].sub, "Sonnet, Codex")
})

test("people and machines added together are one line", () => {
  const user = (id: string, name: string, min: number) => ({ id, name, role: "member" as const, created: ago(min), passkeys: [] })
  const list = activity({ runs: [], users: [user("u1", "ada", 5000), user("u2", "bo", 100), user("u3", "cy", 100.5)] })
  assert.deepEqual(list.map((e) => `${e.title} | ${e.sub}`), ["2 members added | bo, cy", "Member ada added | member"])
})

test("profiles say how many there are and which one new runs use", () => {
  const p = (name: string, d = false) => ({ id: name, name, role: "worker", agent: "claude", default: d, created: "", updated: "" }) as Profile
  assert.equal(profilesLine([p("Opus", true), p("Sonnet")]), "2 profiles · default is Opus")
  assert.equal(profilesLine([]), "No profile yet")
})
