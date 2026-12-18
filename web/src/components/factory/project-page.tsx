import { useMemo, useState } from "react"
import { toast } from "sonner"
import { useLocation } from "wouter"
import { GitPullRequestIcon, PlusIcon, UsersIcon, XIcon } from "lucide-react"

import {
  AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription,
  AlertDialogFooter, AlertDialogHeader, AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Textarea } from "@/components/ui/textarea"
import { useAuth } from "@/hooks/use-auth"
import { useHosts } from "@/hooks/use-hosts"
import { usePolled, useProjects, useRuns } from "@/hooks/use-run"
import { api, type Catalog, type Project, type Run, type Visibility } from "@/lib/api"
import { anyMachine, changeOf, draftOf, serverDefault, visibilityNames, type Draft } from "@/lib/project-draft"
import { listedIn, noProject, projectGroups, runNote } from "@/lib/run-groups"
import { since } from "@/lib/since"
import { viewState } from "@/lib/states"

import { Avatar, Box, BoxHead, Chip, Empty, Field, ListCard, Page, PageHeader, Row, RowText, SaveBar, SettingRow } from "./bits"
import { runTitle } from "./format"
import { StateGlyph } from "./glyph"
import { NewRun } from "./new-run"
import { NewProjectDialog } from "./new-project"
import { RepoPicker } from "./repo-picker"

// useManages says whether the person signed in may change a project: its
// owner and admins. A server without sign-in has only admins.
function useManages(project?: Project): boolean {
  const { user } = useAuth()
  return !user || user.role === "admin" || (!!project && project.owner === user.id)
}

// ProjectsPage lists the projects with what they hold.
export function ProjectsPage() {
  const { data: projects } = useProjects()
  const { data: runs } = useRuns()
  const [creating, setCreating] = useState(false)
  const groups = projectGroups(projects ?? [], runs ?? [])
  const byId = new Map((projects ?? []).map((p) => [p.id, p]))
  return (
    <Page width="max-w-250">
      <PageHeader
        title="Projects"
        sub="Each project keeps its runs, their instructions and defaults, and the people who work in it."
        action={<Button onClick={() => setCreating(true)}><PlusIcon />New project</Button>}
      />
      {projects && groups.length === 0 ? (
        <Empty title="No projects yet">A project needs only a name. Connect a repository now or later.</Empty>
      ) : (
        <ListCard>
          {groups.map((g) => {
            const p = byId.get(g.id)
            const facts = [
              p ? (p.repo?.name ?? "No repository") : "Runs without a project",
              p && p.people.length > 1 && `${p.people.length} people`,
              g.total > 0 ? `${g.total} ${g.total === 1 ? "run" : "runs"}` : "no runs",
            ].filter(Boolean).join(" · ")
            return (
              <Row key={g.id} href={`/projects/${g.id}`}>
                <RowText title={g.label} sub={facts} />
                {g.waiting > 0 && <Chip>{g.waiting} {g.waiting === 1 ? "needs" : "need"} you</Chip>}
              </Row>
            )
          })}
        </ListCard>
      )}
      <NewProjectDialog open={creating} onOpenChange={setCreating} />
    </Page>
  )
}

// RunRows lists runs, newest first as given. Where they come from several
// projects, place names the one each is in.
export function RunRows({ runs, empty, place }: { runs: Run[]; empty: string; place?: (run: Run) => string }) {
  if (runs.length === 0) return <Empty title="No runs yet">{empty}</Empty>
  return (
    <ListCard>
      {runs.map((r) => (
        <Row key={r.id} href={`/runs/${r.id}`}>
          <StateGlyph state={viewState(r)} />
          <RowText title={runTitle(r)} sub={[place?.(r), r.owner, runNote(r)].filter(Boolean).join(" · ")} />
          {r.visibility === "project" && <UsersIcon aria-label="Shared with the project" className="size-4 shrink-0 text-muted-foreground" />}
          <span className="w-16 shrink-0 text-right text-dim text-xs tnum">{since(r.updated)}</span>
        </Row>
      ))}
    </ListCard>
  )
}

function PullRows({ runs }: { runs: Run[] }) {
  const pulls = runs.filter((r) => r.repo?.pullRequest)
  if (pulls.length === 0) return <Empty title="No pull requests yet">A run opens one from its branch when its work is ready.</Empty>
  return (
    <ListCard>
      {pulls.map((r) => {
        const pr = r.repo!.pullRequest!
        return (
          <Row key={r.id} href={`/runs/${r.id}`}>
            <GitPullRequestIcon className="size-4 shrink-0 text-muted-foreground" />
            <RowText title={`#${pr.number} ${pr.title || runTitle(r)}`} sub={[r.repo!.name, r.owner].join(" · ")} />
            <Chip>{pr.draft && pr.state === "open" ? "draft" : pr.state}</Chip>
          </Row>
        )
      })}
    </ListCard>
  )
}

// RepoChip is the project's repository beside its name: a way to connect,
// change or remove it for its owner, a plain name for everyone else.
function RepoChip({ project, manages }: { project: Project; manages: boolean }) {
  const { put } = useProjects()
  const value = { repo: project.repo?.name ?? "", base: project.repo?.base ?? "" }
  if (!manages) return <Chip>{project.repo?.name ?? "No repository"}</Chip>
  return (
    <RepoPicker
      value={value}
      branch={false}
      empty="No repository · Connect"
      onChange={(c) => {
        if (c.repo.toLowerCase() === value.repo.toLowerCase()) return
        api.updateProject(project.id, { repo: c.repo }).then(
          (p) => { put(p); toast.success(c.repo ? `New runs work in ${c.repo}` : "New runs start without a repository") },
          (e) => toast.error(e.message),
        )
      }}
    />
  )
}

function ProjectSettings({ project }: { project: Project }) {
  const manages = useManages(project)
  const { put, drop } = useProjects()
  const [, navigate] = useLocation()
  const { snapshot } = useHosts()
  const { data: profiles } = usePolled(api.profiles, 60000)
  const { data: people } = usePolled(api.people, 60000)
  const [draft, setDraft] = useState(() => draftOf(project))
  const [saving, setSaving] = useState(false)
  const [removing, setRemoving] = useState(false)
  const change = useMemo(() => changeOf(project, draft), [project, draft])
  const changed = Object.keys(change).length > 0
  const workers = (profiles?.profiles ?? []).filter((p) => p.role === "worker")
  const hosts = (snapshot?.hosts ?? []).filter((h) => !h.removed)
  const names = new Map([...(people ?? []), ...project.people].map((p) => [p.id, p.name]))
  const others = (people ?? []).filter((p) => p.id !== project.owner && !draft.members.includes(p.id))
  const set = (d: Partial<Draft>) => setDraft({ ...draft, ...d })
  const save = () => {
    setSaving(true)
    api.updateProject(project.id, change)
      .then((p) => { put(p); toast.success("Saved. New runs start with it.") }, (e) => toast.error(e.message))
      .finally(() => setSaving(false))
  }
  const remove = () =>
    api.removeProject(project.id).then(() => {
      drop(project.id)
      navigate("/projects")
      toast.success(`${project.name} is deleted; its runs go on without a project.`)
    }, (e) => toast.error(e.message))
  return (
    <div className="flex flex-col gap-4">
      {!manages && <p className="note">Only the project's owner and admins change it.</p>}
      <fieldset disabled={!manages} className="flex flex-col gap-4">
        <Box>
          <BoxHead title="Project" />
          <Field label="Name">
            <Input value={draft.name} maxLength={80} onChange={(e) => set({ name: e.target.value })} />
          </Field>
          <div className="flex flex-col gap-1.5 text-sm">
            <span className="font-medium">Repository</span>
            <div className="flex"><RepoPicker value={draft.repo} onChange={(repo) => set({ repo })} disabled={!manages} /></div>
            <span className="text-muted-foreground text-xs">New runs work in it, from the branch named, or its default branch. Runs keep the repository they started with.</span>
          </div>
          <Field label="Instructions" hint="Every run of the project gets these, after its profile's instructions. Markdown.">
            <Textarea className="min-h-32" value={draft.instructions} maxLength={20000} onChange={(e) => set({ instructions: e.target.value })} />
          </Field>
        </Box>
        <Box>
          <BoxHead title="New runs" note="A run may choose otherwise" />
          <SettingRow label="Profile">
            <Select value={draft.profile} onValueChange={(profile) => set({ profile })} disabled={!manages}>
              <SelectTrigger className="w-64"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value={serverDefault}>The server's default</SelectItem>
                {workers.map((p) => <SelectItem key={p.id} value={p.id}>{p.name}</SelectItem>)}
              </SelectContent>
            </Select>
          </SettingRow>
          {(hosts.length > 1 || draft.host !== anyMachine) && (
            <SettingRow label="Machine">
              <Select value={draft.host} onValueChange={(host) => set({ host })} disabled={!manages}>
                <SelectTrigger className="w-64"><SelectValue /></SelectTrigger>
                <SelectContent>
                  <SelectItem value={anyMachine}>Any machine, the least busy</SelectItem>
                  {hosts.map((h) => <SelectItem key={h.id} value={h.id}>{h.name}</SelectItem>)}
                </SelectContent>
              </Select>
            </SettingRow>
          )}
          <SettingRow label="Who sees them" note="Besides who starts them and the admins. Each run can change it.">
            <Select value={draft.runVisibility} onValueChange={(v) => set({ runVisibility: v as Visibility })} disabled={!manages}>
              <SelectTrigger className="w-64"><SelectValue /></SelectTrigger>
              <SelectContent>
                {(Object.keys(visibilityNames) as Visibility[]).map((v) => <SelectItem key={v} value={v}>{visibilityNames[v]}</SelectItem>)}
              </SelectContent>
            </Select>
          </SettingRow>
        </Box>
        <Box>
          <BoxHead title="People" note="They start runs here and see what is shared" />
          <div className="flex flex-col">
            {[project.owner, ...draft.members].map((id) => (
              <div key={id} className="flex min-h-11 items-center gap-3">
                <Avatar name={names.get(id) ?? "?"} className="size-7 bg-secondary text-xs" />
                <span className="min-w-0 flex-1 truncate">{names.get(id) ?? "Someone who left"}</span>
                {id === project.owner ? (
                  <span className="text-dim text-xs">owner</span>
                ) : (
                  manages && (
                    <Button variant="ghost" size="icon-sm" aria-label={`Take ${names.get(id) ?? "them"} out`} onClick={() => set({ members: draft.members.filter((m) => m !== id) })}>
                      <XIcon />
                    </Button>
                  )
                )}
              </div>
            ))}
          </div>
          {manages && others.length > 0 && (
            <Select value="" onValueChange={(id) => set({ members: [...draft.members, id] })}>
              <SelectTrigger className="w-64"><SelectValue placeholder="Add a person" /></SelectTrigger>
              <SelectContent>
                {others.map((p) => <SelectItem key={p.id} value={p.id}>{p.name}</SelectItem>)}
              </SelectContent>
            </Select>
          )}
        </Box>
        {manages && (
          <Box>
            <SettingRow label="Delete the project" note="Its runs stay, without a project and private.">
              <Button variant="outline" type="button" onClick={() => setRemoving(true)}>Delete…</Button>
            </SettingRow>
          </Box>
        )}
      </fieldset>
      <SaveBar changed={changed} saving={saving} disabled={!draft.name.trim()} onSave={save} onDiscard={() => setDraft(draftOf(project))} />
      <AlertDialog open={removing} onOpenChange={setRemoving}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete {project.name}?</AlertDialogTitle>
            <AlertDialogDescription>Its runs stay, without a project and private to who started them. Its instructions and defaults are gone.</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction onClick={remove}>Delete</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}

type Tab = "runs" | "pulls" | "settings"

// ProjectPage is a project: its name and repository, a line to start a run
// in it, and its runs, pull requests and settings. "none" is the runs
// without a project.
export function ProjectPage({ id, catalog }: { id: string; catalog?: Catalog }) {
  const { data: projects } = useProjects()
  const { data: runs } = useRuns()
  const { data: profileData } = usePolled(api.profiles, 30000)
  const [tab, setTab] = useState<Tab>("runs")
  const none = id === noProject
  const project = projects?.find((p) => p.id === id)
  const manages = useManages(project)
  if (!none && !project) {
    return <Page>{projects && <Empty title="No such project">It was deleted, or you are not in it.</Empty>}</Page>
  }
  const known = (p: string) => !!projects?.some((x) => x.id === p)
  const mine = (runs ?? []).filter((r) => listedIn(r, known) === id).sort((a, b) => b.updated.localeCompare(a.updated))
  const facts = project && [
    project.people.length > 1 ? `${project.people.length} people` : "Only you",
    project.runVisibility === "project" ? "runs shared with the project" : "runs private",
  ].join(" · ")
  return (
    <Page className="gap-7">
      <PageHeader
        title={project?.name ?? "No project"}
        badge={project && <RepoChip project={project} manages={manages} />}
        sub={facts ?? "Runs started without a project, and those of projects you are not in."}
      />
      <NewRun key={id} catalog={catalog} profileData={profileData} project={project} />
      <Tabs value={tab} onValueChange={(v) => setTab(v as Tab)}>
        <TabsList>
          <TabsTrigger value="runs">Runs</TabsTrigger>
          <TabsTrigger value="pulls">Pull requests</TabsTrigger>
          {project && <TabsTrigger value="settings">Settings</TabsTrigger>}
        </TabsList>
        <TabsContent value="runs" className="pt-3">
          <RunRows runs={mine} empty={project ? "Describe a task above to start the first run of the project." : "Runs started without a project show here."} />
        </TabsContent>
        <TabsContent value="pulls" className="pt-3"><PullRows runs={mine} /></TabsContent>
        {/* Saved here or elsewhere, the project as it is now is what is edited. */}
        {project && <TabsContent value="settings" className="pt-3"><ProjectSettings key={project.updated} project={project} /></TabsContent>}
      </Tabs>
    </Page>
  )
}
