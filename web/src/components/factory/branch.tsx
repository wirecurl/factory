import { useCallback, useEffect, useState } from "react"
import { toast } from "sonner"
import { Link } from "wouter"
import {
  ArrowSquareOutIcon, ChatCircleTextIcon, CheckIcon, GitBranchIcon, GitCommitIcon, GitMergeIcon, GitPullRequestIcon,
} from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Switch } from "@/components/ui/switch"
import { Textarea } from "@/components/ui/textarea"
import { api, savedURL, type PullRequest, type RunGit, type RunRepo } from "@/lib/api"
import { branchSummary, needsPush } from "@/lib/branch"
import { cn } from "@/lib/utils"

import { Empty, SectionLabel } from "./bits"
import { ago } from "./format"

const codeWord: Record<string, string> = { M: "changed", A: "new", D: "deleted", R: "renamed", "?": "new", C: "copied", U: "conflict" }

function changeWord(code: string): string {
  const c = code.trim()[0] ?? "M"
  return codeWord[c] ?? "changed"
}

// PullRequestChip names a pull request and its state, linking to it.
export function PullRequestChip({ pr, className }: { pr: PullRequest; className?: string }) {
  const Icon = pr.state === "merged" ? GitMergeIcon : GitPullRequestIcon
  const word = pr.state === "merged" ? "merged" : pr.state === "closed" ? "closed" : pr.draft ? "draft" : "open"
  return (
    <a
      href={pr.url}
      target="_blank"
      rel="noreferrer"
      title={pr.title}
      className={cn(
        "inline-flex h-7 shrink-0 items-center gap-1.5 rounded-md px-2.5 font-medium text-sm shadow-[inset_0_0_0_1px_var(--input)] transition-colors duration-(--duration-quick)",
        pr.state === "open" ? "text-foreground" : "text-muted-foreground",
        "hover:bg-secondary hover:text-foreground",
        className,
      )}
    >
      <Icon weight="bold" className="size-3.5" />#{pr.number} {word}
    </a>
  )
}

// RepoLine names the run's repository and branch in a line of text,
// linking to the branch.
export function RepoLine({ repo }: { repo: RunRepo }) {
  return (
    <a
      href={`https://github.com/${repo.name}/tree/${repo.branch}`}
      target="_blank"
      rel="noreferrer"
      title={`${repo.name} · branch ${repo.branch}${repo.base ? ` from ${repo.base}` : ""}`}
      className="inline-flex min-w-0 items-center gap-1.5 transition-colors duration-(--duration-quick) hover:text-foreground"
    >
      <span className="shrink-0">{repo.name}</span>
      <GitBranchIcon weight="bold" className="size-3.5 shrink-0" />
      <span className="mono truncate text-[12px]">{repo.branch}</span>
    </a>
  )
}

export function OpenPullDialog({ run, title, open, onOpenChange, onDone }: {
  run: string
  title: string
  open: boolean
  onOpenChange: (o: boolean) => void
  onDone: (pr: PullRequest) => void
}) {
  const [t, setT] = useState(title)
  const [body, setBody] = useState("")
  const [draft, setDraft] = useState(true)
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    if (open) setT(title)
  }, [open, title])
  useEffect(() => {
    api.git().then((g) => setDraft(!g.git.ready), () => {})
  }, [])
  const submit = () => {
    setBusy(true)
    api.openPull(run, { title: t.trim() || undefined, body: body.trim() || undefined, draft }).then(
      (pr) => { onDone(pr); onOpenChange(false); toast.success(`Pull request #${pr.number} is open.`) },
      (e) => toast.error(e.message),
    ).finally(() => setBusy(false))
  }
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>Open a pull request</DialogTitle>
          <DialogDescription>Factory pushes the branch first. Uncommitted changes are not part of it.</DialogDescription>
        </DialogHeader>
        <form className="flex flex-col gap-3" onSubmit={(e) => { e.preventDefault(); submit() }}>
          <label className="flex flex-col gap-1.5 text-sm">
            <span className="font-medium">Title</span>
            <Input value={t} onChange={(e) => setT(e.target.value)} placeholder="The run's title" />
          </label>
          <label className="flex flex-col gap-1.5 text-sm">
            <span className="font-medium">Description</span>
            <Textarea value={body} onChange={(e) => setBody(e.target.value)} rows={6} placeholder="Left empty: the agent's last summary, with a link back to this run." />
          </label>
          <label className="flex items-center justify-between gap-3 text-sm">
            <span>Open as a draft</span>
            <Switch checked={draft} onCheckedChange={setDraft} aria-label="Open as a draft" />
          </label>
          <DialogFooter>
            <Button type="button" variant="ghost" onClick={() => onOpenChange(false)}>Cancel</Button>
            <Button type="submit" disabled={busy}>{busy ? "Pushing and opening…" : "Open pull request"}</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

// useBranch follows where a run's branch stands, and carries out what is
// done with it. The line under the workspace's tabs and the branch's own
// view share one of these.
export function useBranch(run: string, version: number, enabled: boolean) {
  const [git, setGit] = useState<RunGit>()
  const [error, setError] = useState<string>()
  const [tick, setTick] = useState(0)
  const [working, setWorking] = useState<string>()
  useEffect(() => {
    if (!enabled) return
    let alive = true
    api.runGit(run).then((g) => alive && (setGit(g), setError(undefined)), (e) => alive && setError(e.message))
    return () => { alive = false }
  }, [run, version, tick, enabled])
  const reload = useCallback(() => setTick((t) => t + 1), [])
  const act = (what: string, p: Promise<unknown>, ok: (r: any) => string | undefined) => {
    setWorking(what)
    p.then((r) => { const m = ok(r); if (m) toast.success(m); reload() }, (e) => { toast.error(e.message); reload() }).finally(() => setWorking(undefined))
  }
  const push = () => act("push", api.gitPush(run), (r) => (r.nothing ? "Already up to date." : "Pushed to GitHub."))
  return { git, error, working, reload, act, push }
}

export type BranchState = ReturnType<typeof useBranch>

const blockedWhy = "The agent is working; wait for it, or stop it first."

// GitLine is the branch in one line, always there under the workspace's
// tabs: where the branch goes, where it stands, and the two steps that hand
// the work over. The line opens the branch's own view.
export function GitLine({ repo, b, busy, active, onDetails, onOpenPull }: {
  repo: RunRepo
  b: BranchState
  busy: boolean
  active: boolean
  onDetails: () => void
  onOpenPull: () => void
}) {
  const git = b.git
  const st = git?.status
  const pr = git?.repo?.pullRequest ?? repo.pullRequest
  const openPr = pr?.state === "open" ? pr : undefined
  const blocked = busy ? blockedWhy : undefined
  return (
    <div className="flex h-10 shrink-0 items-center gap-2 border-b pr-2 pl-1.5 text-sm">
      <button
        type="button"
        onClick={onDetails}
        aria-pressed={active}
        title="Commits, uncommitted changes and what was kept"
        className={cn(
          "flex h-7 min-w-0 flex-1 cursor-pointer items-center gap-2 rounded-md px-1.5 text-left text-muted-foreground transition-colors duration-(--duration-quick) hover:bg-secondary hover:text-foreground",
          active && "bg-secondary text-foreground",
        )}
      >
        <GitBranchIcon weight="bold" className="size-3.5 shrink-0" />
        <span className="mono max-w-[45%] min-w-0 shrink-0 truncate text-foreground">{repo.branch}</span>
        {repo.base && <span className="shrink-0 max-sm:hidden">→ {repo.base}</span>}
        <span className="min-w-0 flex-1 truncate">
          {b.error ? "not available" : st ? `· ${branchSummary(st)}` : git?.error ? `· ${git.error}` : ""}
        </span>
      </button>
      {git?.canPush && st && needsPush(st) && (
        <Button variant="outline" size="sm" disabled={!!b.working || !!blocked} title={blocked} onClick={b.push}>
          {b.working === "push" ? "Pushing…" : "Push"}
        </Button>
      )}
      {git?.canPush && (openPr ? (
        <Button asChild variant="secondary" size="sm">
          <a href={openPr.url} target="_blank" rel="noreferrer"><GitPullRequestIcon weight="bold" />#{openPr.number}</a>
        </Button>
      ) : (
        <Button size="sm" onClick={onOpenPull} disabled={!!b.working || !!blocked || !st || st.commits.length === 0}
          title={blocked ?? (st && st.commits.length === 0 ? "Commit something first" : undefined)}>
          Open pull request
        </Button>
      ))}
    </div>
  )
}

// Branch is the branch's own view in the workspace: its commits and
// uncommitted changes, committing them, and what was kept when the work
// state went. Pushing and the pull request are in the line above it.
export function Branch({ run, b, busy, owner }: { run: string; b: BranchState; busy: boolean; owner: string }) {
  const [message, setMessage] = useState("")
  const { git, error, working, act } = b

  if (error) return <Empty title="The branch is not available">{error}</Empty>
  if (!git) return <Empty title="Loading the branch" />
  const repo = git.repo
  if (!repo) {
    return (
      <Empty title="No repository">
        This run works in an empty directory. Pick a repository when you start a run to work on a branch and open a pull request.
      </Empty>
    )
  }
  const st = git.status
  const dirty = st?.changeCount ?? 0
  const blocked = busy ? blockedWhy : undefined

  return (
    <div className="flex flex-col gap-5 px-4 pt-4 pb-5">
      <div className="flex flex-col gap-3">
        <div className="flex min-w-0 items-start gap-2.5">
          <GitBranchIcon weight="bold" className="mt-0.5 size-4.5 shrink-0" />
          <div className="flex min-w-0 flex-1 flex-col gap-0.5">
            <span className="mono truncate font-medium text-sm">{repo.branch}</span>
            <span className="text-muted-foreground text-xs">
              {repo.name}{repo.base ? ` · from ${repo.base}` : ""}
              {st && ` · ${st.ahead} ${st.ahead === 1 ? "commit" : "commits"} ahead`}
              {st && st.behind > 0 && `, ${st.behind} behind`}
            </span>
          </div>
          <a href={git.branchUrl} target="_blank" rel="noreferrer" className="shrink-0 text-muted-foreground hover:text-foreground" aria-label="The branch on GitHub" title="The branch on GitHub">
            <ArrowSquareOutIcon weight="bold" className="size-4" />
          </a>
        </div>
        {st && (
          <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5 text-sm">
            <span className={cn(dirty ? "font-medium text-foreground" : "text-muted-foreground")}>
              {dirty ? `${dirty} uncommitted ${dirty === 1 ? "file" : "files"}` : "Nothing uncommitted"}
            </span>
            <span className={cn("inline-flex items-center gap-1", st.unpushed ? "font-medium text-foreground" : "text-muted-foreground")}>
              {!st.pushed ? (st.commits.length ? "Not on GitHub yet" : "No commits yet") : st.unpushed ? `${st.unpushed} not pushed` : <><CheckIcon weight="bold" className="size-3" />On GitHub</>}
            </span>
          </div>
        )}
        {git.error && <p className="text-muted-foreground text-sm">{git.error}</p>}
        {git.saved && (
          <div className="flex flex-col gap-2 rounded-sm bg-muted p-3 text-sm">
            <span className="font-medium">
              Kept before removal: {[git.saved.commits && `${git.saved.commits} unpushed ${git.saved.commits === 1 ? "commit" : "commits"}`, git.saved.files && `${git.saved.files} uncommitted ${git.saved.files === 1 ? "file" : "files"}`].filter(Boolean).join(" and ")}
            </span>
            <div className="flex flex-wrap gap-2">
              {git.saved.bundle && <Button asChild variant="secondary" size="sm"><a href={savedURL(run, git.saved.bundle)} download>Download the commits</a></Button>}
              {git.saved.patch && <Button asChild variant="secondary" size="sm"><a href={savedURL(run, git.saved.patch)} download>Download the changes</a></Button>}
            </div>
            <span className="text-muted-foreground text-xs">
              In a clone: <span className="mono">git fetch {run}-work.bundle {git.saved.branch}:{git.saved.branch}</span>, then <span className="mono">git apply {run}-uncommitted.patch</span>.
            </span>
          </div>
        )}
        {!git.canPush && (
          <p className="text-muted-foreground text-sm">
            Pushing and pull requests need a GitHub token. <Link href="/settings/git" className="underline underline-offset-2">Connect GitHub</Link>
          </p>
        )}
      </div>

      {st && dirty > 0 && (
        <section className="flex flex-col gap-2">
          <SectionLabel>Uncommitted</SectionLabel>
          <div className="flex flex-col gap-0.5">
            {st.changes.map((c) => (
              <div key={c.path} className="flex h-7 items-center gap-2.5 px-1 text-sm">
                <span className="mono min-w-0 flex-1 truncate">{c.path}</span>
                <span className="shrink-0 text-muted-foreground text-xs">{changeWord(c.code)}</span>
              </div>
            ))}
            {st.changeCount > st.changes.length && <span className="px-1 text-muted-foreground text-xs">and {st.changeCount - st.changes.length} more</span>}
          </div>
          {(
            <form className="flex gap-2" onSubmit={(e) => { e.preventDefault(); act("commit", api.gitCommit(run, message), (r) => { setMessage(""); return r.nothing ? "Nothing to commit." : "Committed." }) }}>
              <Input value={message} onChange={(e) => setMessage(e.target.value)} placeholder="Commit message" aria-label="Commit message" disabled={!!blocked} />
              <Button type="submit" variant="secondary" disabled={!message.trim() || !!working || !!blocked} title={blocked}>
                <GitCommitIcon weight="bold" />{working === "commit" ? "Committing…" : "Commit all"}
              </Button>
            </form>
          )}
          <Button variant="ghost" className="-ml-2 self-start" disabled={busy} title={blocked}
            onClick={() => act("ask", api.send(run, "Commit your work with clear commit messages and push the branch.", owner), () => "Asked the agent to commit and push.")}>
            <ChatCircleTextIcon weight="bold" />Ask the agent to commit
          </Button>
        </section>
      )}

      {st && (
        <section className="flex flex-col gap-2">
          <SectionLabel>Commits on the branch</SectionLabel>
          {st.commits.length === 0 ? (
            <p className="text-muted-foreground text-sm">None yet. The agent commits as it works, or commit its changes above.</p>
          ) : (
            <div className="flex flex-col">
              {st.commits.map((c, i) => {
                // The newest commits may not be on GitHub yet.
                const online = st.pushed && i >= st.unpushed
                const row = (
                  <>
                    <GitCommitIcon weight="bold" className={cn("size-4 shrink-0", online ? "text-muted-foreground" : "text-signal-text")} />
                    <span className="min-w-0 flex-1 truncate text-sm">{c.subject}</span>
                    <span className="mono shrink-0 text-muted-foreground text-xs">{c.sha.slice(0, 7)}</span>
                    <span className="shrink-0 text-muted-foreground text-xs">{ago(c.time)}</span>
                  </>
                )
                const cls = "-mx-1 flex min-w-0 items-center gap-2.5 rounded-md px-2 py-1.5"
                return online ? (
                  <a key={c.sha} href={`https://github.com/${repo.name}/commit/${c.sha}`} target="_blank" rel="noreferrer"
                    className={cn(cls, "transition-colors duration-(--duration-quick) hover:bg-sidebar-accent")}>{row}</a>
                ) : (
                  <div key={c.sha} className={cls} title="Not pushed yet">{row}</div>
                )
              })}
            </div>
          )}
        </section>
      )}
    </div>
  )
}
