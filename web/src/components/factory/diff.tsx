import { DiffModeEnum, DiffView } from "@git-diff-view/react"
import "@git-diff-view/react/styles/diff-view-pure.css"
import { generateDiffFile } from "@git-diff-view/file"
import { useTheme } from "next-themes"
import { useMemo } from "react"

import { languageOf } from "./format"

// TextDiff shows the change of one file from its old to its new text, as a
// tool reports it.
export function TextDiff({ path, oldText, newText }: { path: string; oldText: string | null; newText: string }) {
  const { resolvedTheme } = useTheme()
  const file = useMemo(() => {
    const lang = languageOf(path)
    const f = generateDiffFile(path, oldText ?? "", path, newText, lang, lang)
    f.initTheme(resolvedTheme === "dark" ? "dark" : "light")
    f.init()
    f.buildUnifiedDiffLines()
    return f
  }, [path, oldText, newText, resolvedTheme])
  return (
    <div className="overflow-hidden rounded-md border text-xs">
      <DiffView
        diffFile={file}
        diffViewMode={DiffModeEnum.Unified}
        diffViewTheme={resolvedTheme === "dark" ? "dark" : "light"}
        diffViewHighlight
        diffViewWrap
        diffViewFontSize={12}
      />
    </div>
  )
}

// PatchDiff shows one file's part of a unified diff.
export function PatchDiff({ path, oldPath, patch }: { path: string; oldPath?: string; patch: string }) {
  const { resolvedTheme } = useTheme()
  const lang = languageOf(path)
  return (
    <DiffView
      data={{
        oldFile: { fileName: oldPath ?? path, fileLang: lang },
        newFile: { fileName: path, fileLang: lang },
        hunks: [patch],
      }}
      diffViewMode={DiffModeEnum.Unified}
      diffViewTheme={resolvedTheme === "dark" ? "dark" : "light"}
      diffViewHighlight
      diffViewWrap
      diffViewFontSize={12}
    />
  )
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
