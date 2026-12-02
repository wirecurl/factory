import { useEffect, useRef, useState } from "react"
import { toast } from "sonner"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Textarea } from "@/components/ui/textarea"
import { usePolled } from "@/hooks/use-run"
import { api, type RepoSetup } from "@/lib/api"

import { ListCard, SectionLabel } from "./bits"
import { ago, bytes } from "./format"

// status is a line on a repository's image.
function status(rs: RepoSetup): string {
  const st = rs.state
  if (!st) return ""
  if (st.build.running) return `building, started ${ago(st.build.started)}`
  if (st.build.error) return "the last build failed"
  if (!st.present) return "not built"
  return `${st.image.size ? bytes(st.image.size) : "built"}${st.image.created ? `, built ${ago(st.image.created)}` : ""}`
}

// RepoImages lists the repositories with an image of their own, and edits
// what such an image adds to the sandbox image.
export function RepoImages() {
  const { data, refresh } = usePolled(api.repoSetups, 3000)
  const [open, setOpen] = useState<string>()
  const [adding, setAdding] = useState("")
  const list = data ?? []
  const add = () => {
    const repo = adding.trim().toLowerCase().replace(/^https:\/\/github\.com\//, "").replace(/\.git$/, "")
    if (!/^[a-z0-9_.-]+\/[a-z0-9_.-]+$/.test(repo)) {
      toast.error("Give the repository as owner/name")
      return
    }
    setOpen(repo)
    setAdding("")
  }
  const shown = open && !list.some((r) => r.repo === open) ? [...list, { repo: open, setup: {} } as RepoSetup] : list
  return (
    <section className="flex flex-col gap-2.5">
      <SectionLabel className="px-1">Repository images</SectionLabel>
      <p className="px-1 text-muted-foreground text-sm">
        A repository can have an image of its own: the sandbox image with the system packages its runs need, and the
        language versions its version files pin (mise.toml, .tool-versions, .python-version, .nvmrc), installed once
        instead of in every run. The server builds it again when the sandbox image changes; one image per repository,
        a new build replaces the old.
      </p>
      <ListCard>
        {shown.map((rs) => (
          <div key={rs.repo} className="flex flex-col gap-2 px-4 py-2.5">
            <div className="flex items-center gap-3">
              <span className="min-w-0 flex-1 truncate text-sm">{rs.repo}</span>
              <span className="text-muted-foreground text-sm tnum">{status(rs)}</span>
              <Button variant="ghost" size="sm" onClick={() => setOpen(open === rs.repo ? undefined : rs.repo)}>
                {open === rs.repo ? "Close" : "Edit"}
              </Button>
            </div>
            {open === rs.repo && (
              <SetupEditor
                key={rs.repo}
                repo={rs.repo}
                isNew={!list.some((r) => r.repo === rs.repo)}
                onChange={refresh}
                onClose={() => setOpen(undefined)}
              />
            )}
          </div>
        ))}
        <div className="flex items-center gap-2 px-4 py-2.5">
          <Input
            value={adding}
            onChange={(e) => setAdding(e.target.value)}
            onKeyDown={(e) => e.key === "Enter" && add()}
            placeholder="owner/name"
            aria-label="Repository"
            className="mono h-8 max-w-72"
          />
          <Button variant="secondary" size="sm" onClick={add} disabled={!adding.trim()}>Add a repository</Button>
        </div>
      </ListCard>
    </section>
  )
}

// SetupEditor edits a repository's setup and shows its image's build.
function SetupEditor({ repo, isNew, onChange, onClose }: { repo: string; isNew: boolean; onChange: () => void; onClose: () => void }) {
  const [view, setView] = useState<RepoSetup>()
  const [packages, setPackages] = useState("")
  const [script, setScript] = useState("")
  const [busy, setBusy] = useState(false)
  const log = useRef<HTMLPreElement>(null)

  const load = (first: boolean) =>
    api.repoSetup(repo).then(
      (v) => {
        setView(v)
        if (first) {
          setPackages((v.setup.packages ?? []).join(" "))
          setScript(v.setup.script ?? "")
        }
      },
      (e) => toast.error(e.message),
    )
  useEffect(() => {
    load(true)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [repo])
  // While it builds, follow the build.
  const running = view?.state?.build.running
  useEffect(() => {
    if (!running) return
    const t = setInterval(() => load(false), 2000)
    return () => clearInterval(t)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [running])
  useEffect(() => {
    if (log.current) log.current.scrollTop = log.current.scrollHeight
  }, [view?.state?.build.log?.length])

  const act = (p: Promise<RepoSetup | void>, done: string) => {
    setBusy(true)
    p.then(
      (v) => {
        if (v) setView(v)
        toast.success(done)
        onChange()
      },
      (e) => toast.error(e.message),
    ).finally(() => setBusy(false))
  }
  const save = () => act(api.putRepoSetup(repo, { packages: packages.split(/\s+/).filter(Boolean), script }), "Saved. The image is being built.")
  const rebuild = () => act(api.buildRepoImage(repo), "The image is being built.")
  const remove = () => {
    if (!window.confirm(`Remove the setup of ${repo} and its image? Its runs start from the sandbox image again.`)) return
    act(api.removeRepoSetup(repo), "Removed.")
    onClose()
  }

  const st = view?.state
  const tools = view?.tools ?? []
  return (
    <div className="flex flex-col gap-3 pb-1">
      <p className="text-muted-foreground text-sm">
        {view?.toolsError
          ? `The version files could not be read: ${view.toolsError}`
          : !view
            ? "Reading the repository's version files…"
            : tools.length
              ? <>Installs the versions in <span className="mono">{tools.join(", ")}</span> of the default branch.</>
              : "The repository pins no language versions; runs use the image's Node.js."}
        {st?.present && !st.current && !st.build.running && " The image is older than this setup, its version files or the sandbox image: build it again."}
      </p>
      <label className="flex flex-col gap-1.5 text-sm">
        <span className="font-medium">Debian packages</span>
        <Textarea
          value={packages}
          onChange={(e) => setPackages(e.target.value)}
          placeholder="libpango-1.0-0 build-essential"
          rows={2}
          className="mono"
        />
        <span className="text-muted-foreground">Separated by spaces or lines; installed as root from Debian's mirrors.</span>
      </label>
      <label className="flex flex-col gap-1.5 text-sm">
        <span className="font-medium">Script</span>
        <Textarea
          value={script}
          onChange={(e) => setScript(e.target.value)}
          placeholder="# runs as root after the packages, without the repository"
          rows={4}
          className="mono"
        />
        <span className="text-muted-foreground">Runs with sh as root while the image is built, with the server's network. The repository's files are not there.</span>
      </label>
      <div className="flex flex-wrap gap-2">
        <Button size="sm" onClick={save} disabled={busy || running}>Save and build</Button>
        {!isNew && <Button size="sm" variant="secondary" onClick={rebuild} disabled={busy || running}>Build again</Button>}
        {!isNew && <Button size="sm" variant="ghost" onClick={remove} disabled={busy || running}>Remove</Button>}
      </div>
      {st && (st.build.running || st.build.error || (st.build.log?.length ?? 0) > 0) && (
        <div className="flex flex-col gap-1.5">
          <span className="text-sm">
            {st.build.running ? `Building, started ${ago(st.build.started)}` : st.build.error ? st.build.error : `Last build finished ${ago(st.build.finished)}`}
          </span>
          <pre ref={log} className="mono max-h-64 overflow-auto rounded-sm bg-muted p-3 text-xs leading-relaxed">{(st.build.log ?? []).join("\n")}</pre>
        </div>
      )}
    </div>
  )
}
