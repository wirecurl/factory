import assert from "node:assert/strict"
import { test } from "node:test"

import type { FileStat } from "./api.ts"
import { changeTree, inOrder, parsePatch, patchKey, pathTree, splitPatch, totals } from "./patch.ts"

const stat = (path: string, additions = 1, deletions = 0, status: FileStat["status"] = "modified"): FileStat => ({ path, status, additions, deletions })

const patch = `diff --git a/src/a.ts b/src/a.ts
index 1..2 100644
--- a/src/a.ts
+++ b/src/a.ts
@@ -12,4 +12,5 @@ export function a() {
 one
-two
+deux
+trois
 four
@@ -30,2 +31,2 @@
 thirty
-gone
+here
diff --git a/b.md b/b.md
new file mode 100644
--- /dev/null
+++ b/b.md
@@ -0,0 +1 @@
+hello
`

test("splitPatch keys each file's part by its new path", () => {
  const parts = splitPatch(patch)
  assert.deepEqual([...parts.keys()], ["src/a.ts", "b.md"])
  assert.match(parts.get("b.md")!, /^\+hello$/m)
})

test("parsePatch numbers both sides and says what it leaves out", () => {
  const lines = parsePatch(splitPatch(patch).get("src/a.ts")!)
  assert.deepEqual(lines[0], { type: "…", text: "11 unchanged lines" })
  assert.deepEqual(lines[1], { type: " ", text: "one", no: 12, old: 12 })
  assert.deepEqual(lines[2], { type: "-", text: "two", no: 13 })
  assert.deepEqual(lines[3], { type: "+", text: "deux", no: 13 })
  assert.deepEqual(lines[5], { type: " ", text: "four", no: 15, old: 14 })
  assert.deepEqual(lines[6], { type: "…", text: "15 unchanged lines" })
  assert.deepEqual(lines[7], { type: " ", text: "thirty", no: 31, old: 30 })
})

test("parsePatch reads a new file without a gap before it", () => {
  assert.deepEqual(parsePatch(splitPatch(patch).get("b.md")!), [{ type: "+", text: "hello", no: 1 }])
})

test("totals adds up the files", () => {
  assert.deepEqual(totals([stat("a", 3, 1), stat("b", 2, 5)]), { files: 2, add: 5, del: 6 })
})

test("changeTree puts folders first, merges single folders and sinks generated files", () => {
  const tree = changeTree([
    stat("pnpm-lock.yaml"),
    stat("README.md"),
    stat("prisma/schema.prisma"),
    stat("prisma/migrations/20261121_add/migration.sql", 2, 0, "added"),
    stat("src/api/webhook.ts"),
    stat("src/api/charge.ts", 0, 8, "deleted"),
  ])
  assert.deepEqual(tree.map((n) => n.name), ["prisma", "src/api", "README.md", "pnpm-lock.yaml"])
  assert.deepEqual(tree[0].children.map((n) => n.name), ["migrations/20261121_add", "schema.prisma"])
  assert.deepEqual(inOrder(tree).map((f) => f.path), [
    "prisma/migrations/20261121_add/migration.sql",
    "prisma/schema.prisma",
    "src/api/charge.ts",
    "src/api/webhook.ts",
    "README.md",
    "pnpm-lock.yaml",
  ])
})

test("pathTree keeps every entry, marks the folders that hold changes, and merges only lone folders", () => {
  const tree = pathTree([
    { path: "src", dir: true },
    { path: "src/a.ts", file: stat("src/a.ts") },
    { path: "src/b.ts" },
    { path: "docs", dir: true },
    { path: "docs/guide", dir: true },
    { path: "docs/guide/intro.md" },
    { path: "vendor", dir: true, skipped: true },
    { path: "README.md" },
  ])
  assert.deepEqual(tree.map((n) => [n.name, n.holds]), [["docs/guide", false], ["src", true], ["vendor", false], ["README.md", false]])
  assert.deepEqual(tree[1].children.map((n) => n.name), ["a.ts", "b.ts"])
  assert.equal(tree[2].skipped, true)
  assert.deepEqual(inOrder(tree).map((f) => f.path), ["src/a.ts"])
})

test("patchKey changes when the file's diff does", () => {
  assert.equal(patchKey("a", "x"), patchKey("a", "x"))
  assert.notEqual(patchKey("a", "x"), patchKey("a", "y"))
  assert.notEqual(patchKey("a", "x"), patchKey("b", "x"))
})
