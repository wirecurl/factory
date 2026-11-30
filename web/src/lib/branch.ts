// Where a run's branch stands, in one line: what is not committed, how far
// it is ahead of its base, and whether GitHub has it.

import type { GitStatus } from "./api.ts"

function plural(n: number, one: string, many = `${one}s`): string {
  return `${n} ${n === 1 ? one : many}`
}

// branchSummary says where a branch stands, most pressing first.
export function branchSummary(st: Pick<GitStatus, "ahead" | "behind" | "pushed" | "unpushed" | "changeCount" | "commits">): string {
  const parts: string[] = []
  if (st.changeCount > 0) parts.push(`${plural(st.changeCount, "uncommitted file")}`)
  if (st.commits.length === 0) {
    parts.push("no commits yet")
  } else {
    parts.push(`${plural(st.ahead, "commit")} ahead`)
    if (!st.pushed) parts.push("not pushed yet")
    else if (st.unpushed > 0) parts.push(`${st.unpushed} not pushed`)
    else parts.push("pushed")
  }
  if (st.behind > 0) parts.push(`${st.behind} behind`)
  return parts.join(" · ")
}

// needsPush says whether there are commits GitHub does not have.
export function needsPush(st: Pick<GitStatus, "pushed" | "unpushed" | "commits">): boolean {
  return st.commits.length > 0 && (st.unpushed > 0 || !st.pushed)
}
