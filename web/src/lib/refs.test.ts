import assert from "node:assert/strict"
import { test } from "node:test"

import type { Item } from "./run-view.ts"
import { findRefs, formatMessage, gist, linkifyMarkdown, parseRefHref, refHref, resolveImport, resolvePath, splitLinks, touchesOf, turnsOf, type Known, type Note } from "./refs.ts"

const files = new Set(["src/checkout/PaymentForm.tsx", "src/checkout/wallets.ts", "src/api/index.ts", "src/lib/utils.ts", "README.md", "docs/README.md"])
const known: Known = { files, repo: "kestrel/storefront", commits: ["a1b2c3d4e5f6"], ports: [5173] }

test("resolvePath takes a path, a path under /work, or a name only one file has", () => {
  assert.equal(resolvePath("src/checkout/PaymentForm.tsx", files), "src/checkout/PaymentForm.tsx")
  assert.equal(resolvePath("/work/src/checkout/wallets.ts", files), "src/checkout/wallets.ts")
  assert.equal(resolvePath("PaymentForm.tsx", files), "src/checkout/PaymentForm.tsx")
  assert.equal(resolvePath("checkout/wallets.ts", files), "src/checkout/wallets.ts")
  assert.equal(resolvePath("README.md", files), "README.md")
  assert.equal(resolvePath("e.g.", files), undefined)
  assert.equal(resolvePath("the", files), undefined)
})

test("refs make links inside the app and read them back", () => {
  const ref = { kind: "file" as const, path: "src/a b.ts", from: 3, to: 7 }
  assert.deepEqual(parseRefHref(refHref(ref)), ref)
  assert.deepEqual(parseRefHref(refHref({ kind: "port", port: 3000 })), { kind: "port", port: 3000 })
  assert.equal(parseRefHref("https://example.com"), undefined)
})

test("findRefs finds paths with lines, commits, pull requests and ports, and nothing else", () => {
  const text = "In PaymentForm.tsx:21-24 and wallets.ts, see #482, a1b2c3d, http://localhost:5173 or localhost:5173. Also e.g. foo.bar and https://x.io/a.ts."
  const found = findRefs(text, known).map((f) => [f.text, f.ref ?? f.url])
  assert.deepEqual(found, [
    ["PaymentForm.tsx:21-24", { kind: "file", path: "src/checkout/PaymentForm.tsx", from: 21, to: 24 }],
    ["wallets.ts", { kind: "file", path: "src/checkout/wallets.ts", from: undefined, to: undefined }],
    ["#482", "https://github.com/kestrel/storefront/issues/482"],
    ["a1b2c3d", "https://github.com/kestrel/storefront/commit/a1b2c3d4e5f6"],
    ["localhost:5173", { kind: "port", port: 5173 }],
  ])
})

test("linkifyMarkdown links text and whole inline code, and leaves code blocks and links alone", () => {
  const md = [
    "The form is in `src/checkout/PaymentForm.tsx`; `npm test` passed.",
    "```ts",
    "import x from 'PaymentForm.tsx'",
    "```",
    "See [the docs](https://x.io) and #482.",
  ].join("\n")
  assert.equal(
    linkifyMarkdown(md, known),
    [
      "The form is in [`src/checkout/PaymentForm.tsx`](#fx-file=src%2Fcheckout%2FPaymentForm.tsx); `npm test` passed.",
      "```ts",
      "import x from 'PaymentForm.tsx'",
      "```",
      "See [the docs](https://x.io) and [#482](https://github.com/kestrel/storefront/issues/482).",
    ].join("\n"),
  )
})

test("resolveImport follows relative imports and the source alias to a file of the tree", () => {
  assert.equal(resolveImport("src/checkout/PaymentForm.tsx", "./wallets", files), "src/checkout/wallets.ts")
  assert.equal(resolveImport("src/checkout/PaymentForm.tsx", "../api", files), "src/api/index.ts")
  assert.equal(resolveImport("src/checkout/PaymentForm.tsx", "@/lib/utils", files), "src/lib/utils.ts")
  assert.equal(resolveImport("src/checkout/PaymentForm.tsx", "react", files), undefined)
  assert.equal(resolveImport("src/checkout/PaymentForm.tsx", "./missing", files), undefined)
})

test("formatMessage adds the notes to what the user wrote", () => {
  const note = (over: Partial<Note>): Note => ({ id: "1", path: "src/a.ts", from: 3, to: 4, side: "new", lang: "ts", snippet: "a()\nb()", text: "", key: "k", ...over })
  assert.equal(formatMessage("Hi", []), "Hi")
  assert.equal(
    formatMessage("Please fix these.", [note({ text: "Use the helper." }), note({ from: 9, to: 9, side: "old", snippet: "c()" })]),
    "Please fix these.\n\nMy comments on the code:\n\n`src/a.ts:3-4`\n```ts\na()\nb()\n```\nUse the helper.\n\n`src/a.ts:9` (removed lines)\n```ts\nc()\n```",
  )
  assert.equal(formatMessage("", [note({})]), "These lines:\n\n`src/a.ts:3-4`\n```ts\na()\nb()\n```")
})

test("touchesOf tells in which turns the agent changed a file", () => {
  const tool = (key: string, path: string): Item => ({ kind: "tool", key, tool: { id: key, diffs: [{ path, oldText: "", newText: "x" }] }, started: "", last: "" })
  const end = (key: string): Item => ({ kind: "turn", key, outcome: "done", time: "" })
  const t = touchesOf([tool("t1", "/work/src/a.ts"), tool("t2", "/work/src/a.ts"), end("e1"), tool("t3", "src/b.ts"), end("e2"), tool("t4", "/work/src/a.ts")])
  assert.deepEqual(t.get("src/a.ts"), [{ turn: 1, key: "t1" }, { turn: 3, key: "t4" }])
  assert.deepEqual(t.get("src/b.ts"), [{ turn: 2, key: "t3" }])
})

test("turns are linked while the conversation has them", () => {
  const k: Known = { ...known, turns: 3 }
  assert.deepEqual(findRefs("As in turn 2 and Turn 3, not turn 4.", k).map((f) => [f.text, f.ref]), [
    ["turn 2", { kind: "turn", turn: 2 }],
    ["Turn 3", { kind: "turn", turn: 3 }],
  ])
  assert.deepEqual(parseRefHref(refHref({ kind: "turn", turn: 2 })), { kind: "turn", turn: 2 })
  assert.deepEqual(findRefs("turn 2", known), [])
})

test("turnsOf numbers the turns and keeps the start of each answer", () => {
  const user = (key: string): Item => ({ kind: "user", key, text: "hi", time: "" })
  const said = (key: string, text: string): Item => ({ kind: "assistant", key, text })
  const end = (key: string): Item => ({ kind: "turn", key, outcome: "done", time: "" })
  assert.deepEqual(turnsOf([user("u1"), said("a1", "Done. I **moved** the [form](x). More."), end("e1"), user("u2"), end("e2")]), [
    { turn: 1, key: "u1", said: "Done." },
    { turn: 2, key: "u2", said: "" },
  ])
  assert.equal(gist("A very long first sentence that goes on and on well past the limit of what fits in one line"), "A very long first sentence that goes on and on well past the limit of…")
})

test("other runs are linked by their address, and markdown links are parted from the text", () => {
  const id = "0a1b2c3d-1111-2222-3333-444455556666"
  assert.deepEqual(parseRefHref(`/runs/${id}`), { kind: "run", id })
  assert.equal(refHref({ kind: "run", id }), `/runs/${id}`)
  assert.deepEqual(findRefs(`see /runs/${id} or https://x.io/runs/${id}`, known).map((f) => f.ref), [{ kind: "run", id }])
  assert.deepEqual(splitLinks(`Like [Fix the cart](/runs/${id}) (another run), and [x](https://x.io).`), [
    { text: "Like " },
    { text: "Fix the cart", href: `/runs/${id}` },
    { text: " (another run), and " },
    { text: "x", href: "https://x.io" },
    { text: "." },
  ])
})
