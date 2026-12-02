import assert from "node:assert/strict"
import { test } from "node:test"

import type { RunLink } from "./api.ts"
import { groupLinks, howWords } from "./links.ts"

test("groupLinks makes one line of each thing, and howWords says every way it is linked", () => {
  const issue = { kind: "issue" as const, repo: "octo/shop", number: 12 }
  const links: RunLink[] = [
    { ref: issue, how: "source" },
    { ref: { kind: "run", run: "b" }, how: "mentioned" },
    { ref: issue, how: "mentions" },
    { ref: { kind: "run", run: "b" }, how: "shares", via: issue },
    { ref: { kind: "run", run: "c" }, how: "shares", via: { kind: "issue", repo: "octo/api", number: 3 } },
  ]
  const { issues, runs } = groupLinks(links)
  assert.deepEqual(issues.map((g) => g.key), ["issue:octo/shop#12"])
  assert.deepEqual(runs.map((g) => g.key), ["run:b", "run:c"])
  assert.equal(howWords(issues[0], "octo/shop"), "this run came from it, named here")
  assert.equal(howWords(runs[0], "octo/shop"), "names this run, also on #12")
  assert.equal(howWords(runs[1], "octo/shop"), "also on octo/api#3")
})
