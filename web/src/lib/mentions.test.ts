import assert from "node:assert/strict"
import { test } from "node:test"

import { type Chosen, expandMentions, insertMention, matchMentions, mentionAt, mentionSpans, runMentions, tokenFor } from "./mentions.ts"

const all = runMentions({
  changed: ["src/checkout/PaymentForm.tsx"],
  files: ["src/checkout/PaymentForm.tsx", "src/checkout/wallets.ts", "README.md"],
  turns: [{ turn: 1, said: "I moved the form." }, { turn: 2, said: "" }],
  commits: [{ sha: "a1b2c3d4e5f6", subject: "Keep Apple Pay" }],
  ports: [{ port: 5173, command: "vite" }],
})

test("mentionAt finds the @ before the caret, not one inside a word", () => {
  assert.deepEqual(mentionAt("see @Pay", 8), { start: 4, query: "Pay" })
  assert.deepEqual(mentionAt("@", 1), { start: 0, query: "" })
  assert.deepEqual(mentionAt("see @Pay and more", 8), { start: 4, query: "Pay" })
  assert.equal(mentionAt("mail me@example.com", 19), undefined)
  assert.equal(mentionAt("see @Pay now", 12), undefined)
})

test("runMentions puts changed files first, then turns from the latest, commits, ports and the other files", () => {
  assert.deepEqual(
    all.map((m) => [m.kind, m.label, m.insert]),
    [
      ["file", "PaymentForm.tsx", "src/checkout/PaymentForm.tsx"],
      ["turn", "Turn 2", "turn 2"],
      ["turn", "Turn 1", 'turn 1 ("I moved the form.")'],
      ["commit", "a1b2c3d", "a1b2c3d"],
      ["port", "localhost:5173", "localhost:5173"],
      ["file", "README.md", "README.md"],
      ["file", "wallets.ts", "src/checkout/wallets.ts"],
    ],
  )
  assert.deepEqual([...new Set(all.map((m) => m.group))], ["Changed files", "Conversation", "Commits", "Preview", "Files"])
  assert.equal(all[0].detail, "src/checkout")
})

test("matchMentions ranks names that start with the query first, and keeps lines after a file", () => {
  assert.deepEqual(matchMentions(all, "wal").map((m) => m.label), ["wallets.ts"])
  assert.deepEqual(matchMentions(all, "apple").map((m) => m.label), ["a1b2c3d"])
  assert.deepEqual(matchMentions(all, "turn").map((m) => m.label), ["Turn 2", "Turn 1"])
  assert.deepEqual(matchMentions(all, "checkout").map((m) => m.label), ["PaymentForm.tsx", "wallets.ts"])
  assert.deepEqual(matchMentions(all, "pay:21-24").map((m) => m.insert), ["src/checkout/PaymentForm.tsx:21-24"])
  assert.deepEqual(matchMentions(all, "pay:21-").map((m) => m.insert), ["src/checkout/PaymentForm.tsx:21"])
  assert.equal(matchMentions(all, "").length, all.length)
})

test("tokenFor names a mention by its label, with lines, and by its path where the name is taken", () => {
  const wallets = all[6]
  assert.equal(tokenFor(wallets, []), "@wallets.ts")
  assert.equal(tokenFor({ ...wallets, insert: "src/checkout/wallets.ts:6-7" }, []), "@wallets.ts:6-7")
  assert.equal(tokenFor(wallets, [{ token: "@wallets.ts", kind: "file", insert: "lib/wallets.ts" }]), "@src/checkout/wallets.ts")
  assert.equal(tokenFor(all[1], []), "@Turn 2")
})

test("insertMention replaces the @ and its query and leaves one space", () => {
  const at = mentionAt("look at @wal please", 12)!
  assert.deepEqual(insertMention("look at @wal please", at, "@wallets.ts"), { text: "look at @wallets.ts please", caret: 20 })
  assert.deepEqual(insertMention("@wal", mentionAt("@wal", 4)!, "@wallets.ts"), { text: "@wallets.ts ", caret: 12 })
})

const chosen: Chosen[] = [
  { token: "@wallets.ts", kind: "file", insert: "src/checkout/wallets.ts" },
  { token: "@wallets.ts:6-7", kind: "file", insert: "src/checkout/wallets.ts:6-7" },
  { token: "@Turn 2", kind: "turn", insert: 'turn 2 ("Good catch.")' },
]

test("mentionSpans finds whole tokens only, the longest first", () => {
  assert.deepEqual(mentionSpans("See @wallets.ts:6-7, as in @Turn 2. Not me@wallets.ts or @wallets.tsx", chosen), [
    { text: "See " },
    { text: "@wallets.ts:6-7", chosen: chosen[1] },
    { text: ", as in " },
    { text: "@Turn 2", chosen: chosen[2] },
    { text: ". Not me@wallets.ts or @wallets.tsx" },
  ])
})

test("expandMentions writes what the tokens name", () => {
  assert.equal(expandMentions("Compare @wallets.ts with @Turn 2.", chosen), 'Compare src/checkout/wallets.ts with turn 2 ("Good catch.").')
})

test("runs and issues are offered, and what GitHub found stays though its name does not show why", () => {
  const list = runMentions({
    changed: [], files: [], turns: [], commits: [], ports: [],
    runs: [{ id: "0a1b2c3d-1111", title: "Fix [the] cart", state: "Ready", repo: "octo/shop", branch: "factory/cart", pull: 7 }],
    issues: [{ number: 12, title: "Cart total is wrong" }, { number: 7, title: "Fix the cart", pull: true }],
  })
  assert.deepEqual(list.map((m) => [m.kind, m.label, m.group]), [
    ["issue", "#12", "Issues and pull requests"],
    ["pull", "#7", "Issues and pull requests"],
    ["run", "Fix the cart", "Runs"],
  ])
  assert.equal(list[0].insert, "#12 (Cart total is wrong)")
  assert.equal(list[2].insert, "[Fix the cart](/runs/0a1b2c3d-1111) (another run: octo/shop, branch factory/cart, pull request #7)")
  assert.equal(tokenFor(list[0], []), "@#12")
  // GitHub found #12 for "safari" in its text; a run must match by itself.
  assert.deepEqual(matchMentions(list, "safari").map((m) => m.label), ["#12", "#7"])
  assert.deepEqual(matchMentions(list, "cart").map((m) => m.label), ["Fix the cart", "#12", "#7"])
})
