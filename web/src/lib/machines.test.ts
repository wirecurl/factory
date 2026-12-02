import assert from "node:assert/strict"
import { test } from "node:test"

import type { HostView, Run } from "./api.ts"
import { ago, behind, duration, fleetLine, gb, gbOf, problem, runsOn, sleepAfter, specs, standing } from "./machines.ts"

const GiB = 2 ** 30
const now = Date.parse("2026-11-30T12:00:00Z")
const before = (seconds: number) => new Date(now - seconds * 1000).toISOString()

const conn = (kind: "control" | "data" | "egress") => ({ kind, remote: "", since: before(900), tlsVersion: "", cipher: "", certSerial: "", certExpires: "", hostVersion: "", rttMillis: 1, lastPing: "", pingFailures: 0, bytesIn: 0, bytesOut: 0, streamsActive: 0, maxStreams: 0 })

function host(over: Partial<HostView> = {}, sandboxes = 2): HostView {
  return {
    id: "h1", name: "fsn1-01", created: before(9000), certSerial: "", certFingerprint: "", certExpires: "",
    connected: true, conns: [conn("control"), conn("data"), conn("egress")], sync: { state: "live", since: before(900), runs: 0, events: 0 }, runs: 0,
    info: { name: "fsn1-01", version: "v0.9.2", os: "linux", arch: "amd64", cpus: 16, memTotal: 64 * GiB, memFree: 19 * GiB, diskTotal: 512 * GiB, diskFree: 215 * GiB, load1: 9.9, docker: "27", runtime: "runc", image: "i", imageReady: true, sandboxes, runs: 0, started: "", time: "" },
    infoAt: before(4),
    ...over,
  }
}

function run(over: Partial<Run>): Run {
  return { id: "r", owner: "a", image: "", runtime: "", state: "idle", turns: 1, keep: "7d", created: before(600), updated: before(60), host: "h1", ...over }
}

test("sizes are said in GB", () => {
  assert.equal(gb(64 * GiB), "64 GB")
  assert.equal(gb(4.1 * GiB), "4.1 GB")
  assert.equal(gb(8 * GiB), "8 GB")
  assert.equal(gbOf(45 * GiB, 64 * GiB), "45 of 64 GB")
  assert.equal(specs(host().info!), "16 cores · 64 GB RAM · 512 GB disk · linux/amd64")
})

test("durations are said in words", () => {
  assert.equal(duration("15m"), "15 min")
  assert.equal(duration("1h30m"), "1 h 30 min")
  assert.equal(duration("7d"), "7 days")
  assert.equal(duration("1d"), "1 day")
  assert.equal(sleepAfter("30m"), "After 30 min")
  assert.equal(sleepAfter("0s"), "Right away")
  assert.equal(sleepAfter("never"), "Never")
})

test("ago counts seconds while recent", () => {
  assert.equal(ago(before(4), now), "4 s ago")
  assert.equal(ago(before(300), now), "5 min ago")
  assert.equal(ago(before(3 * 3600), now), "3 h ago")
  assert.equal(ago(undefined, now), undefined)
  assert.equal(ago("0001-01-01T00:00:00Z", now), undefined)
})

test("a machine is behind only on another version than the server", () => {
  assert.equal(behind(host(), "v0.9.2"), false)
  assert.equal(behind(host(), "0.9.2"), false)
  assert.equal(behind(host(), "v0.9.3"), true)
  assert.equal(behind(host({ local: true }), "v0.9.3"), false)
  assert.equal(behind(host(), undefined), false)
})

test("standing and problem say how a machine is", () => {
  assert.equal(standing(host()), "online")
  assert.equal(standing(host({ connected: false, conns: [] })), "offline")
  assert.equal(standing(host({ removed: before(60) })), "revoked")
  const oneMissing = host({ conns: [conn("control"), conn("data")] })
  assert.equal(standing(oneMissing), "attention")
  assert.equal(problem(oneMissing), "Egress connection is missing")
  assert.equal(problem(host({ conns: [conn("control")] })), "Data and egress connections are missing")
  assert.equal(problem(host()), undefined)
})

test("runs on a machine: awake by urgency, the rest asleep", () => {
  const runs = [
    run({ id: "ready", container: "c", updated: before(10) }),
    run({ id: "asks", state: "waiting", container: "c", updated: before(100) }),
    run({ id: "starting", state: "running" }),
    run({ id: "asleep" }),
    run({ id: "failed", state: "failed" }),
    run({ id: "gone", state: "expired" }),
    run({ id: "elsewhere", host: "h2", container: "c" }),
  ]
  const { awake, asleep } = runsOn(runs, "h1")
  assert.deepEqual(awake.map((r) => r.id), ["asks", "starting", "ready"])
  assert.equal(asleep, 2)
})

test("the fleet line counts what is awake and names what is offline", () => {
  assert.equal(fleetLine([]), "No machine has joined yet.")
  assert.equal(fleetLine([host({}, 0)]), "No sandbox is awake right now.")
  assert.equal(fleetLine([host({}, 1)]), "1 sandbox is awake.")
  assert.equal(fleetLine([host({}, 1), host({ id: "h2" }, 0)]), "1 sandbox is awake on 1 machine.")
  const off = host({ id: "h3", name: "hel1-01", connected: false, conns: [] }, 5)
  assert.equal(fleetLine([host({}, 3), host({ id: "h2" }, 4), off]), "7 sandboxes are awake on 2 machines. hel1-01 is offline.")
  assert.equal(fleetLine([host({}, 3), off, { ...off, id: "h4" }]), "3 sandboxes are awake on 1 machine. 2 machines are offline.")
})
