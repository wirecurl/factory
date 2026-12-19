import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode } from "react"
import { createPortal } from "react-dom"
import { toast } from "sonner"
import { useLocation } from "wouter"

import { useHosts } from "@/hooks/use-hosts"
import { useLayout, workspaceBounds } from "@/hooks/use-layout"
import { usePhone } from "@/hooks/use-media"
import { useOwner, useOwns, usePolled, useRun, useRunView, useRuns } from "@/hooks/use-run"
import { api, type AsideQuestion, type Catalog, type ConfigOption, type Issue, type Profile, type Run, type Skill } from "@/lib/api"
import { withSkills } from "@/lib/commands"
import { appKey } from "@/lib/keys"
import { type OtherRun, runMentions } from "@/lib/mentions"
import { switchable } from "@/lib/profile-view"
import { formatMessage, touchesOf, turnsOf, type Known, type Ref } from "@/lib/refs"
import { agentShortName, stateWord, viewState } from "@/lib/states"
import { cn } from "@/lib/utils"

import { LimitDock, useRunCredential } from "./credential-switch"
import { OpenPullDialog, useBranch } from "./branch"
import { Chat } from "./chat"
import { type CodeTarget, type Links, LinksProvider, NotePills, useNotes } from "./code-links"
import { Composer, type PickerGroup } from "./composer"
import { FileFinder } from "./file-finder"
import { relPath, runTitle } from "./format"
import { ResizeHandle } from "./resize-handle"
import { openRequest, RequestDock } from "./requests"
import { QueueDock } from "./queue-dock"
import { ContextDock } from "./context-dock"
import { RunHeader } from "./run-header"
import { useRunCode, useTabs, Workspace, WorkspaceProvider } from "./workspace"

// useConfigChoices shows a change at once, before the agent confirms it or
// while the sandbox sleeps and the change waits for the next one.
export function useConfigChoices(base: ConfigOption[], chosen: Record<string, string> | undefined) {
  const [local, setLocal] = useState<Record<string, string>>({})
  useEffect(() => setLocal({}), [base])
  const options = base.map((o) => {
    const v = local[o.id] ?? chosen?.[o.id]
    return v && o.options?.some((c) => c.value === v) ? { ...o, currentValue: v } : o
  })
  return {
    options,
    set: (id: string, value: string) => setLocal((l) => ({ ...l, [id]: value })),
    reset: () => setLocal({}),
  }
}

// The conversation beside the result: 440px in a window of about 1434,
// 680px in a wide one. Without a result it is centred and at most 860px.
function conversationWidth(body: number): number {
  return body >= 1400 ? 680 : 440
}

// RunPage is one run: its header, the conversation, and beside it the
// result box with what the run changed. A run that changed nothing shows
// only the conversation, centred. The composer holds the bottom.
const noSkills: Skill[] = []

// useProfileSkills finds the skills of a run's profile, which the agent
// finds in its sandbox and takes as commands.
function useProfileSkills(profile: string | undefined, profiles: Profile[] | undefined): Skill[] {
  const { data } = usePolled(() => (profile ? api.library() : Promise.resolve(undefined)), 60000, [profile])
  return useMemo(() => {
    if (!data || !profiles) return noSkills
    const ids = new Set(profiles.find((p) => p.id === profile)?.skills ?? [])
    return data.skills.filter((k) => ids.has(k.id))
  }, [data, profiles, profile])
}

// useRunProfile offers the run's owner and admins the other profiles of its
// agent at the composer, and names the one it has while there is a choice.
function useRunProfile(run: Run | undefined, profiles: Profile[] | undefined, onChange: () => void): { group?: PickerGroup; name?: string } {
  const owns = useOwns(run)
  if (!run || !profiles || !owns) return {}
  const choices = switchable(profiles, run.profile)
  if (choices.length < 2) return {}
  return {
    group: {
      id: "profile",
      label: "Profile",
      value: run.profile ?? "",
      onChange: (id) => {
        if (id !== run.profile) api.update(run.id, { profile: id }).then(onChange, (e) => toast.error(e.message))
      },
      choices: choices.map((p) => ({ value: p.id, name: p.name })),
    },
    name: profiles.find((p) => p.id === run.profile)?.name,
  }
}

// useOtherRuns lists the runs "@" offers beside this one: those of the
// same repository first, the recently active first.
function useOtherRuns(self: string, repo?: string): OtherRun[] {
  const { data } = useRuns()
  return useMemo(() => {
    const list = (data ?? []).filter((r) => r.id !== self)
    const same = (r: Run) => (repo && r.repo?.name === repo ? 0 : 1)
    list.sort((a, b) => same(a) - same(b) || b.updated.localeCompare(a.updated))
    return list.slice(0, 40).map((r) => ({
      id: r.id,
      title: r.title || runTitle(r),
      state: stateWord[viewState(r)],
      repo: r.repo?.name,
      branch: r.repo?.branch,
      pull: r.repo?.pullRequest?.number,
    }))
  }, [data, self, repo])
}

// useIssues looks for the repository's issues and pull requests that fit
// what is typed after "@", a moment after the typing stops. Without a
// repository, or while no "@" is typed, there are none.
function useIssues(repo: string | undefined, query: string | undefined): Issue[] {
  const [found, setFound] = useState<{ byKey: Map<string, Issue[]>; last?: string }>({ byKey: new Map() })
  const key = repo && query !== undefined ? `${repo} ${query}` : undefined
  const known = key !== undefined && found.byKey.has(key)
  useEffect(() => {
    if (!key || !repo || query === undefined || known) return
    let alive = true
    const t = setTimeout(() => {
      api.issues(repo, query).then(
        (list) => alive && setFound((f) => ({ byKey: new Map(f.byKey).set(key, list), last: key })),
        () => {},
      )
    }, 250)
    return () => {
      alive = false
      clearTimeout(t)
    }
  }, [key, repo, query, known])
  if (!key) return noIssues
  // What was found for the query, or for the last one while this one loads.
  return found.byKey.get(key) ?? (found.last ? found.byKey.get(found.last) : undefined) ?? noIssues
}

const noIssues: Issue[] = []
const noPaths: string[] = []

export function RunPage({ id, catalog }: { id: string; catalog?: Catalog }) {
  const { data: run, refresh } = useRun(id)
  const { view } = useRunView(id)
  const [owner] = useOwner()
  // Only the run's owner and admins open a shell in its sandbox.
  const owns = useOwns(run)
  const { snapshot } = useHosts()
  const host = snapshot?.hosts.find((h) => h.id === run?.host)
  // A sleeping run shows the options its last sandbox reported, or the
  // host's, with the run's own choices on top.
  const config = useConfigChoices(view.options.length ? view.options : (catalog?.options ?? []), run?.config)

  const state = run ? viewState(run) : undefined
  const busy = view.openTurns.length > 0 || state === "running" || state === "waiting"
  const credential = useRunCredential(run, busy, refresh)
  const expired = state === "expired"
  const title = view.title || run?.title || (run ? runTitle(run) : "")
  const { data: profileData } = usePolled(api.profiles, 60000)
  const skills = useProfileSkills(run?.profile, profileData?.profiles)
  // A profile brings its options, so what was picked here gives way.
  const profile = useRunProfile(run, profileData?.profiles, () => {
    config.reset()
    refresh()
  })
  const agentCommands = view.commands.length ? view.commands : catalog?.commands
  const commands = useMemo(() => withSkills(agentCommands ?? [], skills), [agentCommands, skills])
  const pending = openRequest(view)
  const agent = agentShortName(view.agent?.name ?? catalog?.agent.name)
  const branch = useBranch(id, view.completedTurns * 1000 + view.gitChanges, !!run?.repo)
  const [pull, setPull] = useState(false)
  const { layout, set } = useLayout()
  const phone = usePhone()
  const body = useRef<HTMLDivElement>(null)
  const [live, setLive] = useState<number>()
  const [bodyWidth, setBodyWidth] = useState(1200)
  useEffect(() => {
    const el = body.current
    if (!el) return
    const ro = new ResizeObserver(([e]) => setBodyWidth(e.contentRect.width))
    ro.observe(el)
    return () => ro.disconnect()
  }, [])
  // Whether the result box shows, and whether it takes the whole width, is
  // the person's choice, kept for every run and the next visit.
  const [content, setContent] = useState<{ run: string; has?: boolean; changed?: number }>({ run: id })
  const [asked, setAsked] = useState<string>()
  const has = content.run === id ? content.has : undefined
  const changed = content.run === id ? content.changed : undefined
  const onContent = useCallback((h: boolean | undefined, n?: number) => setContent({ run: id, has: h, changed: n }), [id])
  // Where there is no room beside the conversation, on a phone or in a
  // narrow window, the result opens over it, only when asked for, and
  // closing it there says nothing about wider screens. On a phone it is a
  // page of its own; otherwise it covers the conversation.
  const over = phone || bodyWidth < workspaceBounds.min + 400
  const open = over ? asked === id : layout.workspaceOpen
  const show = () => {
    setAsked(id)
    if (!over && !layout.workspaceOpen) set({ workspaceOpen: true })
  }
  const hide = () => {
    setAsked(undefined)
    if (!over) set({ workspaceOpen: false, workspaceMax: false })
  }
  // Focused, the result takes the whole width and the conversation steps
  // aside. Only where the two stand side by side.
  const focused = layout.workspaceMax && open && !over
  const setFocus = (on: boolean) => {
    if (on !== layout.workspaceMax) set({ workspaceMax: on })
  }
  const toggleFocus = () => {
    if (over) return
    set(focused ? { workspaceMax: false } : { workspaceOpen: true, workspaceMax: true })
  }
  // The conversation keeps its width and the result takes the rest. It can
  // be dragged wider, as long as the conversation keeps 360px.
  const wsMax = Math.max(workspaceBounds.min, bodyWidth - 360)
  const wsDefault = bodyWidth - conversationWidth(bodyWidth)
  const wsPx = Math.round(Math.min(wsMax, Math.max(workspaceBounds.min, live ?? layout.workspace ?? wsDefault)))
  // settled once the run's changes are known and drawn
  const known = has !== undefined
  const [settledFor, setSettledFor] = useState<string>()
  useEffect(() => {
    if (!known) return
    const t = setTimeout(() => setSettledFor(id), 50)
    return () => clearTimeout(t)
  }, [known, id])
  const settled = known && settledFor === id
  const tabs = useTabs(id)
  // Folding the title gives the conversation its height back, so it folds
  // only with room to spare and unfolds only near the top: it never flips
  // back and forth.
  const [scrolled, setScrolled] = useState(false)
  const onScroll = useCallback((top: number, room: number) => setScrolled((s) => (s ? top > 8 : top > 48 && room > 160)), [])

  // The run's code, and how the conversation, the code and the composer
  // lead to each other.
  const code = useRunCode(id, view.completedTurns)
  const notes = useNotes(id)
  const [target, setTarget] = useState<CodeTarget>()
  const [, navigate] = useLocation()
  const touches = useMemo(() => touchesOf(view.items), [view.items])
  const turns = useMemo(() => turnsOf(view.items), [view.items])
  const commits = branch.git?.status?.commits
  const refsKnown = useMemo<Known>(
    () => ({ files: code.files, repo: run?.repo?.name, commits: commits?.map((c) => c.sha), ports: view.ports.map((p) => p.port), turns: turns.length }),
    [code.files, run?.repo?.name, commits, view.ports, turns.length],
  )
  // What "@" in the composer offers.
  const changedPaths = code.diff?.files
  const others = useOtherRuns(id, run?.repo?.name)
  const [mentionQuery, setMentionQuery] = useState<string>()
  const issues = useIssues(run?.repo?.name, mentionQuery)
  const mentions = useMemo(
    () => runMentions({ changed: (changedPaths ?? []).map((f) => f.path), files: code.files, turns, commits: commits ?? [], ports: view.ports, runs: others, issues }),
    [changedPaths, code.files, turns, commits, view.ports, others, issues],
  )
  const openRef = (ref: Ref, mode?: "file" | "changes") => {
    if (ref.kind === "run") {
      navigate(`/runs/${ref.id}`)
      return
    }
    if (ref.kind === "turn") {
      const t = turns.find((x) => x.turn === ref.turn)
      if (t) jump(t.key)
      return
    }
    show()
    if (ref.kind === "port") {
      tabs.show("preview")
      return
    }
    tabs.show("code")
    setTarget({ path: ref.path, from: ref.from, to: ref.to, mode, at: Date.now() })
  }
  // A place in the conversation: the result steps aside where it covers it.
  const jump = (key: string) => {
    setFocus(false)
    if (over) setAsked(undefined)
    requestAnimationFrame(() => document.querySelector(`[data-keys~="${CSS.escape(key)}"]`)?.scrollIntoView({ block: "center", behavior: "smooth" }))
  }
  const ask = (q: AsideQuestion) =>
    api.ask(id, q).then(
      () => refresh(),
      (e) => { toast.error(e.message); throw e },
    )
  const links: Links = { known: refsKnown, open: openRef, touches, jump, ...notes, asides: view.asides, ask }
  const workspace = { openFile: (path: string) => openRef({ kind: "file", path: relPath(path) }) }

  // On a phone the result is a page over the run, so the back button or
  // gesture closes it rather than leaving the run.
  useEffect(() => {
    if (!phone || !open) return
    window.history.pushState(window.history.state, "")
    const onPop = () => setAsked(undefined)
    window.addEventListener("popstate", onPop)
    return () => window.removeEventListener("popstate", onPop)
  }, [phone, open])

  // ⌘\ shows and hides the result, ⇧⌘\ gives it the whole width; ⌘E shows
  // the code or hides it, ⌘J the terminal, ⌘P finds a file. They take the
  // key from the browser even while a dialog keeps them from acting.
  const [finding, setFinding] = useState(false)
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const key = appKey(e)
      if (key !== "\\" && key !== "shift+\\" && key !== "e" && key !== "p" && !(key === "j" && owns)) return
      e.preventDefault()
      if (document.querySelector("[role=dialog]")) return
      if (key === "shift+\\") {
        if (!over) toggleFocus()
      } else if (key === "\\") {
        if (open) hide()
        else show()
      } else if (key === "e" || key === "j") {
        const tab = key === "e" ? "code" : "terminal"
        if (open && tabs.active === tab) hide()
        else {
          show()
          tabs.show(tab)
        }
      } else setFinding(true)
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  })

  const docks = (
    <div className="flex w-full flex-col gap-2.5">
      {pending && <RequestDock key={pending.key} run={id} owner={owner} item={pending} />}
      {!pending && run?.queue && <QueueDock run={run} onDone={refresh} />}
      {!pending && run && view.limitHit && view.openTurns.length === 0 && (
        <LimitDock run={run} owner={owner} message={view.limitHit.message} prompt={view.limitHit.prompt} onDone={refresh} />
      )}
      {!pending && run && !view.limitHit && !busy && !expired && (
        <ContextDock key={id} run={id} owner={owner} usage={view.usage} commands={commands} onDone={refresh} />
      )}
      <Composer
        variant="run"
        attached={<NotePills />}
        mentions={mentions}
        onMentionQuery={setMentionQuery}
        ready={notes.notes.length > 0}
        options={config.options}
        commands={commands}
        busy={busy}
        disabled={expired}
        context={view.usage}
        groupsFirst={profile.group && [profile.group]}
        groups={credential.group && [credential.group]}
        profile={profile.name}
        credential={credential.name}
        placeholder={expired ? "This run has expired; its work state is gone." : busy ? `Reply, or redirect ${agent} while it works` : "Ask a follow-up"}
        onSubmit={(text, images) =>
          api.send(id, formatMessage(text, notes.notes), owner, images).then(
            (sent) => {
              notes.clearNotes()
              if (sent.queue && !sent.queue.error) toast.info("Your message waits for room on the machine; it goes to the agent by itself.")
              refresh()
            },
            (e) => { toast.error(e.message); throw e },
          )}
        onStop={() => api.cancel(id).catch((e) => toast.error(e.message))}
        onConfig={(k, v) => {
          config.set(k, v)
          api.setConfig(id, { [k]: v }).then(refresh, (e) => toast.error(e.message))
        }}
      />
    </div>
  )

  return (
    <LinksProvider value={links}>
    <WorkspaceProvider value={workspace}>
    <div className="flex h-full min-h-0 flex-col">
      {run && (
        <RunHeader
          run={run}
          view={view}
          title={title}
          host={host}
          b={branch}
          busy={busy}
          owner={owner}
          pending={pending}
          options={config.options}
          changed={changed}
          resultOpen={open}
          scrolled={scrolled}
          animate={settled}
          onToggleResult={open ? hide : show}
          onOpenPull={() => setPull(true)}
          onChange={refresh}
        />
      )}
      <div ref={body} className="relative flex min-h-0 flex-1 overflow-hidden">
        {/* The composer holds the bottom of the conversation, however
            short it is, so the field one writes in is always in one place. */}
        {/* Focused, the conversation steps aside with its composer and
            requests: the result is there to be read. It stays mounted, so a
            message being written is still there; the title says when the
            run needs the user. */}
        <section aria-label="Conversation" className={cn("flex min-h-0 min-w-0 flex-1 flex-col", focused && "hidden")}>
          <Chat run={id} owner={run?.owner} view={view} openKey={pending?.key} width={open && !over ? "max-w-full" : "max-w-215"} onScroll={onScroll} />
          <div className={cn("mx-auto w-full px-6 pb-4 max-md:px-2 max-md:pb-safe-3", open && !over ? "max-w-full" : "max-w-215")}>{docks}</div>
        </section>
        {over ? (
          // Closed, it stays mounted to tell whether there is a result. On a
          // phone it is a page over everything, so it hangs from the body:
          // the page transitions give the shell's content a transform, and
          // a fixed box inside one would stay under the bar at the top.
          maybePortal(phone,
            <div
              aria-hidden={!open}
              inert={!open}
              className={cn(
                "z-40 flex animate-in flex-col bg-background duration-(--duration-base) ease-out fade-in-0 slide-in-from-right-12",
                phone ? "fixed inset-0 pt-safe" : "absolute inset-0",
                !open && "hidden",
              )}
            >
              <Workspace run={id} record={run} onRunChange={refresh} view={view} code={code} target={target} tabs={tabs} width={bodyWidth} sheet
                onCollapse={phone ? () => window.history.back() : hide} onContent={onContent} onFind={() => setFinding(true)} shell={owns} />
            </div>,
          )
        ) : (
        /* The result slides in from the right and takes its width from the
            conversation; closed, it keeps its state but takes no room. */
        <div
          aria-hidden={!open}
          inert={!open}
          style={{ "--ws-slot": `${open ? wsPx : 0}px` } as CSSProperties}
          className={cn(
            "flex min-h-0 shrink-0 overflow-hidden",
            focused ? "w-full flex-1 pl-3" : "w-(--ws-slot)",
            // No slide while a run opens: the result is there or it is not.
            live === undefined && settled && "transition-[width] duration-200 ease-out motion-reduce:transition-none",
          )}
        >
          {!focused && <ResizeHandle
            className="-mr-1"
            label="Width of the result"
            value={wsPx}
            min={workspaceBounds.min}
            max={wsMax}
            direction={-1}
            onChange={(w, done) => {
              if (done) {
                setLive(undefined)
                set({ workspace: w })
              } else setLive(w)
            }}
            onReset={() => set({ workspace: undefined })}
            onDouble={toggleFocus}
            doubleHint="give the result the whole width"
          />}
          <Workspace run={id} record={run} onRunChange={refresh} view={view} code={code} target={target} tabs={tabs} width={focused ? bodyWidth - 12 : wsPx}
            onCollapse={hide} focused={focused} onFocus={toggleFocus} onContent={onContent} onFind={() => setFinding(true)} shell={owns} />
        </div>
        )}
      </div>
      <FileFinder open={finding} onOpenChange={setFinding} files={code.files} changed={changedPaths?.map((f) => f.path) ?? noPaths}
        onPick={(path) => openRef({ kind: "file", path })} />
      {run?.repo && <OpenPullDialog run={id} title={title} open={pull} onOpenChange={setPull} onDone={branch.reload} />}
    </div>
    </WorkspaceProvider>
    </LinksProvider>
  )
}

function maybePortal(portal: boolean, node: ReactNode) {
  return portal ? createPortal(node, document.body) : node
}
