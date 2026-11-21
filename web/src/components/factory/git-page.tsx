import { useEffect, useState } from "react"
import { toast } from "sonner"
import { ArrowSquareOutIcon, CheckCircleIcon, GithubLogoIcon, LockSimpleIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Switch } from "@/components/ui/switch"
import { useAuth } from "@/hooks/use-auth"
import { usePolled } from "@/hooks/use-run"
import { api, type GitView } from "@/lib/api"

import { ListCard, Page, PageHeader, Row, RowText, SectionLabel } from "./bits"
import { ago } from "./format"
import { BackToSettings } from "./settings-page"

interface Draft {
  authorName: string
  authorEmail: string
  branchPrefix: string
  anyBranch: boolean
  ready: boolean
}

function draftOf(v: GitView): Draft {
  return {
    authorName: v.git.authorName ?? "",
    authorEmail: v.git.authorEmail ?? "",
    branchPrefix: v.git.branchPrefix ?? "",
    anyBranch: !!v.git.anyBranch,
    ready: !!v.git.ready,
  }
}

// The token page with the permissions a fine-grained token needs.
const newTokenURL = "https://github.com/settings/personal-access-tokens/new"

// GitPage connects GitHub: the token stays on the server, runs clone and
// push through it, and pull requests are opened with it.
export function GitPage() {
  const { user } = useAuth()
  const admin = user?.role === "admin"
  const { data, refresh } = usePolled(api.git, 10000)
  const [draft, setDraft] = useState<Draft>()
  const [token, setToken] = useState("")
  const [saving, setSaving] = useState(false)
  useEffect(() => {
    if (data && !draft) setDraft(draftOf(data))
  }, [data, draft])
  const changed = !!data && !!draft && JSON.stringify(draft) !== JSON.stringify(draftOf(data))
  const save = (extra: { token?: string; removeToken?: boolean } = {}) => {
    if (!draft) return
    setSaving(true)
    api.saveGit({ ...draft, ...extra }).then(
      (v) => {
        setDraft(draftOf(v))
        setToken("")
        refresh()
        toast.success(extra.token ? `Connected as ${v.git.login}.` : extra.removeToken ? "Disconnected." : "Saved.")
      },
      (e) => toast.error(e.message),
    ).finally(() => setSaving(false))
  }

  return (
    <Page>
      <PageHeader
        back={<BackToSettings />}
        title="Git and GitHub"
        sub="Runs can work in a GitHub repository: each on a branch of its own, with a pull request at the end. The token stays on this server; agents never see it."
        action={admin && draft && <Button size="lg" onClick={() => save()} disabled={!changed || saving}>{saving ? "Saving…" : "Save"}</Button>}
      />

      {data && draft && (
        <>
          <section className="flex flex-col gap-2.5">
            <SectionLabel className="px-1">GitHub</SectionLabel>
            <ListCard>
              {data.token ? (
                <Row className="flex-wrap">
                  <GithubLogoIcon weight="fill" className="size-6 shrink-0" />
                  <RowText
                    title={<span className="inline-flex items-center gap-1.5">Connected as {data.git.login} <CheckCircleIcon weight="fill" className="size-4 text-state-running" /></span>}
                    sub={`Token ending in …${data.token.hint} · added ${ago(data.token.created)}${data.token.lastUsed ? ` · used ${ago(data.token.lastUsed)}` : ""}`}
                  />
                  {admin && (
                    <Button variant="ghost" onClick={() => save({ removeToken: true })} disabled={saving}>Disconnect</Button>
                  )}
                </Row>
              ) : (
                <div className="flex flex-col gap-3 px-4 py-3.5">
                  <RowText
                    title="Not connected"
                    sub={<span className="whitespace-normal">Without a token, runs can clone public repositories but cannot push or open pull requests.</span>}
                  />
                  {admin && (
                    <form className="flex flex-wrap gap-2" onSubmit={(e) => { e.preventDefault(); save({ token }) }}>
                      <Input
                        type="password"
                        autoComplete="off"
                        className="mono min-w-72 flex-1"
                        placeholder="github_pat_…"
                        aria-label="GitHub token"
                        value={token}
                        onChange={(e) => setToken(e.target.value)}
                      />
                      <Button type="submit" disabled={!token.trim() || saving}>{saving ? "Checking…" : "Connect"}</Button>
                    </form>
                  )}
                </div>
              )}
              <Row className="flex-wrap">
                <RowText
                  strong={false}
                  title="Which token"
                  sub={
                    <span className="whitespace-normal">
                      A fine-grained personal access token for the repositories runs may work in, with <b>Contents</b> and <b>Pull requests</b> set to read and write. Factory checks it with GitHub before keeping it.
                    </span>
                  }
                />
                <Button variant="secondary" asChild>
                  <a href={newTokenURL} target="_blank" rel="noreferrer">Make one on GitHub <ArrowSquareOutIcon weight="bold" /></a>
                </Button>
              </Row>
            </ListCard>
          </section>

          <section className="flex flex-col gap-2.5">
            <SectionLabel className="px-1">Branches and commits</SectionLabel>
            <ListCard>
              <Row className="flex-wrap">
                <RowText className="basis-64" title={<label htmlFor="prefix">Branch names</label>} sub={<span className="whitespace-normal">Every run gets its own branch: this, then the run's id, e.g. <span className="mono">{data.branch}</span>.</span>} />
                <Input id="prefix" className="mono w-56" placeholder="factory/" disabled={!admin} value={draft.branchPrefix} onChange={(e) => setDraft({ ...draft, branchPrefix: e.target.value })} />
              </Row>
              <Row className="flex-wrap">
                <RowText
                  className="basis-64"
                  title="Commits are by"
                  sub={<span className="whitespace-normal">Now <b>{data.author.name}</b> &lt;{data.author.email}&gt;. Left empty: the token's GitHub account with its no-reply address.</span>}
                />
                <div className="flex flex-wrap gap-2">
                  <Input className="w-44" placeholder="Name" aria-label="Commit name" disabled={!admin} value={draft.authorName} onChange={(e) => setDraft({ ...draft, authorName: e.target.value })} />
                  <Input className="w-56" type="email" placeholder="Address" aria-label="Commit address" disabled={!admin} value={draft.authorEmail} onChange={(e) => setDraft({ ...draft, authorEmail: e.target.value })} />
                </div>
              </Row>
              <label className="flex min-h-(--row-h) items-center gap-3 px-4 py-2.5">
                <LockSimpleIcon weight="bold" className="size-4 shrink-0 text-muted-foreground" />
                <RowText
                  title="Agents may push to any branch"
                  sub={<span className="whitespace-normal">Off: a run can push only its own branch. Other branches, tags and other repositories are refused at the server, whatever the agent tries.</span>}
                />
                <Switch checked={draft.anyBranch} disabled={!admin} onCheckedChange={(anyBranch) => setDraft({ ...draft, anyBranch })} aria-label="Agents may push to any branch" />
              </label>
              <label className="flex min-h-(--row-h) items-center gap-3 px-4 py-2.5">
                <RowText title="Open pull requests ready for review" sub={<span className="whitespace-normal">Off: they open as drafts, and a person marks them ready on GitHub.</span>} />
                <Switch checked={draft.ready} disabled={!admin} onCheckedChange={(ready) => setDraft({ ...draft, ready })} aria-label="Open pull requests ready for review" />
              </label>
            </ListCard>
          </section>

          <section className="flex flex-col gap-2.5">
            <SectionLabel className="px-1">How it works</SectionLabel>
            <ListCard>
              {[
                ["Start", "Pick a repository when you start a run. Its sandbox clones it and checks out the run's branch."],
                ["Work", "The agent commits as it goes. git push and git fetch go through this server, which adds the token for the run's repository only."],
                ["Hand over", "On the run, Commit and Push or Open pull request. The description is the agent's last summary, with a link back to the run."],
              ].map(([t, d]) => (
                <Row key={t}>
                  <RowText title={t} sub={<span className="whitespace-normal">{d}</span>} />
                </Row>
              ))}
            </ListCard>
          </section>
        </>
      )}
    </Page>
  )
}
