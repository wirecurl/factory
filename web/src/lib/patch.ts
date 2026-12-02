// Reading a run's changes: the unified diff the server sends, cut per file
// and into lines, and the changed files as a tree of folders.

import type { FileStat } from "./api.ts"
import { isGenerated } from "./generated.ts"

export interface DiffLine {
  type: " " | "+" | "-" | "…"
  text: string
  no?: number // the line number on the side the line belongs to: new for context and additions, old for removals
  old?: number // for context lines, the number the line had before
}

// parsePatch reads one file's part of a unified diff.
export function parsePatch(patch: string): DiffLine[] {
  const out: DiffLine[] = []
  let oldNo = 0
  let newNo = 0
  let started = false
  for (const line of patch.split("\n")) {
    const h = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/.exec(line)
    if (h) {
      const next = Number(h[2])
      const gap = started ? next - newNo : next - 1
      if (gap > 0) out.push({ type: "…", text: `${gap} unchanged ${gap === 1 ? "line" : "lines"}` })
      oldNo = Number(h[1])
      newNo = next
      started = true
      continue
    }
    if (!started || line.startsWith("\\")) continue
    if (line.startsWith("+")) out.push({ type: "+", text: line.slice(1), no: newNo++ })
    else if (line.startsWith("-")) out.push({ type: "-", text: line.slice(1), no: oldNo++ })
    else if (line.startsWith(" ") || line === "") out.push({ type: " ", text: line.slice(1), no: newNo++, old: oldNo++ })
  }
  // A trailing empty context line comes from the final newline.
  while (out.length && out[out.length - 1].type === " " && out[out.length - 1].text === "") out.pop()
  return out
}

// splitPatch cuts a unified diff of several files into one part per file,
// keyed by the new path.
export function splitPatch(patch: string): Map<string, string> {
  const parts = new Map<string, string>()
  const chunks = patch.split(/^(?=diff --git )/m).filter((c) => c.startsWith("diff --git "))
  for (const chunk of chunks) {
    const plus = chunk.match(/^\+\+\+ b\/(.*)$/m)
    const renamed = chunk.match(/^rename to (.*)$/m)
    const header = chunk.match(/^diff --git a\/(.*?) b\/(.*)$/m)
    const path = plus?.[1] ?? renamed?.[1] ?? header?.[2]
    if (path) parts.set(path, chunk)
  }
  return parts
}

export const statusWord: Record<FileStat["status"], string> = {
  added: "new",
  modified: "changed",
  deleted: "deleted",
  renamed: "renamed",
}

export interface ChangeTotals {
  files: number
  add: number
  del: number
}

export function totals(files: FileStat[]): ChangeTotals {
  return files.reduce((t, f) => ({ files: t.files + 1, add: t.add + f.additions, del: t.del + f.deletions }), { files: 0, add: 0, del: 0 })
}

// A TreeItem is one entry of a work tree: a folder, or a file with what the
// run changed in it, if anything.
export interface TreeItem {
  path: string
  dir?: boolean
  file?: FileStat
  link?: boolean
  skipped?: boolean // a folder whose content is not listed
}

// A PathNode is a folder or a file of a tree. A folder that holds a single
// folder and nothing else is merged with it, so
// "prisma/migrations/20261121_add_payment_intent_id" is one row. holds
// says whether there are changed files in it.
export interface PathNode {
  name: string
  path: string
  dir: boolean
  file?: FileStat
  link?: boolean
  skipped?: boolean
  holds: boolean
  children: PathNode[]
}

// pathTree arranges a tree's entries by folder: folders first, then files,
// each by name; generated files after the files a person wrote. Folders
// that are only implied by a path are made.
export function pathTree(items: TreeItem[]): PathNode[] {
  const root: PathNode = { name: "", path: "", dir: true, holds: false, children: [] }
  const dirs = new Map<string, PathNode>([["", root]])
  const folder = (path: string): PathNode => {
    const known = dirs.get(path)
    if (known) return known
    const slash = path.lastIndexOf("/")
    const node: PathNode = { name: path.slice(slash + 1), path, dir: true, holds: false, children: [] }
    folder(slash < 0 ? "" : path.slice(0, slash)).children.push(node)
    dirs.set(path, node)
    return node
  }
  for (const it of items) {
    if (it.dir) {
      const node = folder(it.path)
      node.skipped = it.skipped
      continue
    }
    const slash = it.path.lastIndexOf("/")
    folder(slash < 0 ? "" : it.path.slice(0, slash)).children.push({
      name: it.path.slice(slash + 1), path: it.path, dir: false, file: it.file, link: it.link, holds: false, children: [],
    })
  }
  const finish = (n: PathNode): PathNode => {
    let m = n
    while (m.dir && !m.skipped && m.children.length === 1 && m.children[0].dir && !m.children[0].skipped) {
      const only = m.children[0]
      m = { ...only, name: `${m.name}/${only.name}` }
    }
    const children = m.children
      .map(finish)
      .sort(
        (a, b) =>
          Number(!a.dir) - Number(!b.dir) ||
          Number(!a.dir && isGenerated(a.path)) - Number(!b.dir && isGenerated(b.path)) ||
          a.name.localeCompare(b.name),
      )
    return { ...m, children, holds: children.some((c) => (c.dir ? c.holds : !!c.file)) }
  }
  return finish(root).children
}

// changeTree arranges only the changed files by folder.
export function changeTree(files: FileStat[]): PathNode[] {
  return pathTree(files.map((f) => ({ path: f.path, file: f })))
}

// inOrder lists the files of a tree as they are shown, top to bottom.
export function inOrder(nodes: PathNode[]): FileStat[] {
  return nodes.flatMap((n) => (n.dir ? inOrder(n.children) : n.file ? [n.file] : []))
}

// patchKey names a file's diff as it is now: marking a file as viewed
// holds until the agent changes the file again.
export function patchKey(path: string, patch: string | undefined): string {
  let h = 5381
  const s = patch ?? ""
  for (let i = 0; i < s.length; i++) h = ((h << 5) + h + s.charCodeAt(i)) | 0
  return `${path}:${(h >>> 0).toString(36)}`
}
