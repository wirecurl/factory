import { useCallback, useEffect, useMemo, useState } from "react"
import { toast } from "sonner"
import { Link, useLocation } from "wouter"
import { ChevronRightIcon, CopyIcon, EllipsisIcon, PencilIcon, PlusIcon } from "lucide-react"

import {
  AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription,
  AlertDialogFooter, AlertDialogHeader, AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Textarea } from "@/components/ui/textarea"
import { usePolled, useRuns } from "@/hooks/use-run"
import { api, type ConfigOption, type Credential, type LibraryView, type Profile, type ProfilesView, type Role } from "@/lib/api"
import { lines, plural, preview, rulesNote, runsOf, runsTabLabel, startedThisWeek, usageLabel, workingNow } from "@/lib/profile-view"
import { modeLabels } from "@/lib/states"
import { cn } from "@/lib/utils"

import { Empty, IconButton, Page, PageHeader, SaveBar, Segmented } from "./bits"
import { choiceLabel, selectOptions, shownOptions, triggerLabel } from "./composer"
import { ProfileAside, ProfileRuns } from "./profile-activity"
import { Pill, RulesEditor, Setting, SettingsBox, TextDialog, Toggle, pill } from "./profile-parts"

const roleNames: Record<Role, { one: string; many: string; note: string }> = {
  worker: { one: "worker", many: "Workers", note: "Do the work of a run. New runs start from the default one; the composer on Home can pick another." },
  advisor: { one: "advisor", many: "Advisors", note: "Read along and give a second opinion, with another model or provider if you like." },
}

// startValue is what a new profile chooses for an option: the agent's own
// default where it has one.
function startValue(o: ConfigOption): string {
  const values = o.options?.map((c) => c.value) ?? []
  return values.find((v) => v === "default") ?? values.find((v) => v === "off") ?? o.currentValue
}

// withConfig shows the catalog's options as the profile sets them.
export function withConfig(options: ConfigOption[], config?: Record<string, string>): ConfigOption[] {
  return options.map((o) => {
    const v = config?.[o.id] ?? startValue(o)
    return o.options?.some((c) => c.value === v) ? { ...o, currentValue: v } : o
  })
}

// profileSummary says what a profile runs with: "Opus · High effort · Asks first".
export function profileSummary(p: Profile, options: ConfigOption[]): string {
  return shownOptions(withConfig(options, p.config)).map(triggerLabel).join(" · ")
}

function credentialName(p: Profile, creds: Credential[]): string {
  if (!p.credential) return "default credential"
  return creds.find((c) => c.id === p.credential)?.name ?? "a removed credential, so the default"
}

// kitSummary says what a profile gives its agent beyond the options.
function kitSummary(p: Profile): string {
  const parts: string[] = []
  if (p.instructions) parts.push("own instructions")
  if (p.skills?.length) parts.push(plural(p.skills.length, "skill"))
  if (p.helpers?.length) parts.push(plural(p.helpers.length, "helper"))
  const rules = (p.allow?.length ?? 0) + (p.deny?.length ?? 0)
  if (rules) parts.push(plural(rules, "rule"))
  return parts.join(", ")
}

// roleTextState says whose words the standing instructions of a role are.
function roleTextState(text?: { text: string; custom: boolean }): string {
  return text?.custom ? "changed here" : text?.text ? "Factory's text" : "nothing yet"
}

// ProfilesPage lists the profiles of each role in a box of its own, with
// what every agent of the role is told, and for the advisor whether it joins
// new runs.
export function ProfilesPage() {
  const { data, refresh } = usePolled(api.profiles, 0)
  const { data: lib, refresh: refreshLib } = usePolled(api.library, 0)
  const { data: catalog } = usePolled(api.agent, 0)
  const { data: creds } = usePolled(api.credentials, 0)
  const [, navigate] = useLocation()
  const [removing, setRemoving] = useState<Profile>()
  const [roleText, setRoleText] = useState<Role>()
  const options = catalog?.options ?? []
  const agents = data?.agents ?? []
  const credentials = creds?.credentials ?? []
  const profiles = data?.profiles ?? []

  const makeDefault = (p: Profile) =>
    api.saveProfile({ ...p, default: true }).then(() => { refresh(); toast.success(`${p.name} is the default ${roleNames[p.role].one} now`) }, (e) => toast.error(e.message))
  const duplicate = (p: Profile) =>
    api.saveProfile({ ...p, id: undefined, default: false, name: `${p.name} copy` }).then((c) => navigate(`/settings/profiles/${c.id}`), (e) => toast.error(e.message))

  return (
    <Page width="max-w-none" className="gap-4 pt-7">
      <PageHeader
        title="Agent profiles"
        sub="What each role does, and which agent does it with which model, instructions, skills and rights. A run starts from a profile; what is picked in the composer goes on top."
        action={<Button onClick={() => navigate("/settings/profiles/new/worker")}>New profile</Button>}
      />
      <div className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,32rem),1fr))] items-start gap-4">
        {(["worker", "advisor"] as Role[]).map((role) => {
          const list = profiles.filter((p) => p.role === role)
          const text = lib?.roles[role]
          return (
            <SettingsBox
              key={role}
              title={roleNames[role].many}
              sub={roleNames[role].note}
              aside={role === "advisor" && (
                <IconButton label="New advisor" onClick={() => navigate("/settings/profiles/new/advisor")}><PlusIcon /></IconButton>
              )}
            >
              <Setting
                label={<>What every {roleNames[role].one} is told<span className="font-normal text-muted-foreground"> · {roleTextState(text)}</span></>}
                note={text?.text ? preview(text.text) : `Add standing instructions for all ${roleNames[role].many.toLowerCase()}, before each profile's own.`}
              >
                <IconButton label={`Edit what every ${roleNames[role].one} is told`} onClick={() => setRoleText(role)}><PencilIcon /></IconButton>
              </Setting>
              {role !== "worker" && data && (
                <Setting
                  label="Joins new runs"
                  note={
                    list.length === 0
                      ? "Make an advisor profile first."
                      : data.roles[role]?.on
                        ? `New runs get ${list.find((p) => p.default)?.name ?? "the default"} unless they turn it off.`
                        : "New runs go without, unless they turn it on. Each run can change it later in its sandbox menu."
                  }
                >
                  <Toggle
                    checked={!!data.roles[role]?.on}
                    disabled={list.length === 0}
                    onCheckedChange={(on) => api.setRole(role, on).then(refresh, (e) => toast.error(e.message))}
                    aria-label={`${roleNames[role].many} join new runs`}
                  />
                </Setting>
              )}
              {list.map((p) => (
                <div key={p.id} className="-mx-2 flex min-h-12.5 items-center gap-2 rounded-[12px] px-2 transition-colors duration-(--duration-quick) hover:bg-secondary">
                  <Link href={`/settings/profiles/${p.id}`} className="flex min-w-0 flex-1 flex-col py-1.5">
                    <span className="truncate font-medium">
                      {p.name}
                      {p.default && <span className="font-normal text-muted-foreground"> · default</span>}
                      {p.builtin && p.changed && <span className="font-normal text-muted-foreground"> · changed here</span>}
                    </span>
                    <span className="truncate text-[12.5px] text-dim leading-4.5">
                      {[agents.find((a) => a.id === p.agent)?.name ?? p.agent, profileSummary(p, options), credentialName(p, credentials), kitSummary(p)]
                        .filter(Boolean).join(" · ")}
                    </span>
                  </Link>
                  <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                      <IconButton label={`Actions for ${p.name}`}><EllipsisIcon /></IconButton>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="end" className="w-48">
                      <DropdownMenuItem onSelect={() => navigate(`/settings/profiles/${p.id}`)}>Edit</DropdownMenuItem>
                      {!p.default && <DropdownMenuItem onSelect={() => makeDefault(p)}>Make default</DropdownMenuItem>}
                      <DropdownMenuItem onSelect={() => duplicate(p)}>Duplicate</DropdownMenuItem>
                      <DropdownMenuSeparator />
                      <DropdownMenuItem onSelect={() => setRemoving(p)}>Delete</DropdownMenuItem>
                    </DropdownMenuContent>
                  </DropdownMenu>
                </div>
              ))}
            </SettingsBox>
          )
        })}
      </div>
      <RoleTextDialog role={roleText} lib={lib} onClose={() => setRoleText(undefined)} onDone={refreshLib} />
      <RemoveDialog
        profile={removing}
        onClose={() => setRemoving(undefined)}
        onRemoved={() => { refresh(); toast.success("Deleted") }}
      />
    </Page>
  )
}

// RemoveDialog asks before a profile is deleted.
function RemoveDialog({ profile, onClose, onRemoved }: { profile?: Profile; onClose: () => void; onRemoved: () => void }) {
  return (
    <AlertDialog open={!!profile} onOpenChange={(o) => !o && onClose()}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Delete {profile?.name}?</AlertDialogTitle>
          <AlertDialogDescription>Runs that started from it get the default profile's instructions and settings with their next sandbox. New runs can no longer pick it.</AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Keep it</AlertDialogCancel>
          <AlertDialogAction
            variant="destructive"
            onClick={() => profile && api.removeProfile(profile.id).then(onRemoved, (e) => toast.error(e.message))}
          >
            Delete
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}

// RoleTextDialog edits what every agent of a role is told. The text is
// shared by all profiles of the role, so it is saved here, on its own.
function RoleTextDialog({ role, lib, onClose, onDone }: { role?: Role; lib?: LibraryView; onClose: () => void; onDone: () => void }) {
  const current = role ? lib?.roles[role] : undefined
  const [text, setText] = useState("")
  useEffect(() => setText(current?.text ?? ""), [role, current?.text])
  const save = (reset = false) =>
    role && api.saveRoleText(role, text, reset).then(
      () => { onDone(); onClose(); toast.success(reset ? "Back to Factory's text" : "Saved. It applies from each run's next sandbox.") },
      (e) => toast.error(e.message),
    )
  return (
    <Dialog open={!!role} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[92dvh] sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>What every {role ? roleNames[role].one : ""} is told</DialogTitle>
          <DialogDescription>
            Standing instructions for the role, in Markdown. Each profile's own instructions come after them. The agent cannot change them.
          </DialogDescription>
        </DialogHeader>
        <Textarea className="mono field-sizing-fixed h-[55dvh] min-h-48 resize-none overflow-y-auto text-sm" spellCheck={false} value={text} onChange={(e) => setText(e.target.value)} />
        <div className="flex flex-wrap items-center gap-2">
          {current?.default && (current.custom || text !== current.default) && (
            <Button variant="ghost" onClick={() => save(true)}>Reset to Factory's text</Button>
          )}
          <span className="flex-1" />
          <Button variant="ghost" onClick={onClose}>Cancel</Button>
          <Button size="lg" onClick={() => save()} disabled={text === (current?.text ?? "")}>Save</Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}

// canon orders an object's keys, so that two profiles compare by what they
// hold, not by the order their fields were set in.
const canon = (v: unknown): unknown =>
  Array.isArray(v)
    ? v.map(canon)
    : v && typeof v === "object"
      ? Object.fromEntries(Object.keys(v).sort().map((k) => [k, canon((v as Record<string, unknown>)[k])]))
      : v

// asSaved is a profile as saving would store it: lists that are absent are
// empty.
const asSaved = (x: Partial<Profile>) =>
  JSON.stringify(canon({ ...x, allow: x.allow ?? [], deny: x.deny ?? [], skills: x.skills ?? [], helpers: x.helpers ?? [] }))

// Notes for the agent's options, in the words of this page. The agent's own
// descriptions are the fallback for options it adds later.
const optionNotes: Record<string, string> = {
  model: "Used for the main agent",
  thought_level: "How long it thinks before it answers",
  mode: "When the agent stops to ask you",
}

const strictness: Record<NonNullable<Profile["strictness"]>, { label: string; note: string }> = {
  relaxed: { label: "Relaxed", note: "Concerns and blockers; nits are left out" },
  normal: { label: "Normal", note: "Nits, concerns and blockers" },
  strict: { label: "Strict", note: "Also tests, naming and edge cases" },
}

const ruleHelp = (
  <>
    One rule per line: a tool name, optionally with a pattern, like <span className="mono">Bash(git push:*)</span>, <span className="mono">Edit(docs/**)</span> or{" "}
    <span className="mono">WebFetch</span>.
  </>
)

const about = "An agent profile decides which agent runs, with which model, and what it may do without asking."

const tabClass = "h-9 flex-none px-3 font-normal text-base data-active:font-semibold"

// OptionSelect is one of the agent's options as a pill at the right of its
// row.
function OptionSelect({ option: o, onChange }: { option: ConfigOption; onChange: (value: string) => void }) {
  return (
    <Select value={o.currentValue} onValueChange={onChange}>
      <SelectTrigger size="sm" className={pill} aria-label={o.name}>
        <SelectValue>{choiceLabel(o)}</SelectValue>
      </SelectTrigger>
      <SelectContent position="popper" align="end">
        {o.options!.map((c) => (
          <SelectItem key={c.value} value={c.value} title={c.description}>
            {o.category === "mode" ? (modeLabels[c.value] ?? c.name) : c.name}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}

// ProfilePage is one profile: its settings in boxes, saved together from the
// save bar, its runs in a second tab, and on wide screens what it did this
// week beside them. Without an id it makes a new profile for a role.
export function ProfilePage({ id, role }: { id?: string; role?: Role }) {
  const [view, setView] = useState<ProfilesView>()
  const { data: lib, refresh: refreshLib } = usePolled(api.library, 0)
  const { data: catalog } = usePolled(api.agent, 0)
  const { data: creds } = usePolled(api.credentials, 0)
  const { data: allRuns } = useRuns()
  const [, navigate] = useLocation()
  const [p, setP] = useState<Partial<Profile>>()
  const [allow, setAllow] = useState("")
  const [deny, setDeny] = useState("")
  // reviewOn is a change to whether reviewers join new runs, kept until the
  // save bar saves it with the profile; unset, it is as saved.
  const [reviewOn, setReviewOn] = useState<boolean>()
  const [busy, setBusy] = useState(false)
  const [tab, setTab] = useState("configuration")
  const [writing, setWriting] = useState(false)
  const [roleText, setRoleText] = useState<Role>()
  const [removing, setRemoving] = useState<Profile>()
  const options = catalog?.options ?? []
  const agents = view?.agents ?? []
  const existing = view?.profiles.find((x) => x.id === id)

  const fill = useCallback((x: Profile) => {
    setP({ ...x, config: { ...x.config } })
    setAllow((x.allow ?? []).join("\n"))
    setDeny((x.deny ?? []).join("\n"))
    setReviewOn(undefined)
  }, [])
  // load reads the profiles and starts the form over from what is saved.
  const load = useCallback(
    () =>
      api.profiles().then(
        (v) => {
          setView(v)
          const x = v.profiles.find((y) => y.id === id)
          if (x) fill(x)
        },
        (e) => toast.error(e.message),
      ),
    [id, fill],
  )
  useEffect(() => {
    load()
  }, [load])

  // A new profile starts from the agent's defaults.
  useEffect(() => {
    if (p || id || !view || !catalog) return
    const r = role ?? "worker"
    setP({
      role: r,
      agent: view.agents[0]?.id ?? "claude-code",
      name: "",
      config: Object.fromEntries(selectOptions(catalog.options).map((o) => [o.id, startValue(o)])),
      ...(r === "advisor" ? { cadence: "turn" as const, strictness: "normal" as const } : {}),
    })
  }, [p, id, view, catalog, role])

  const shown = useMemo(() => withConfig(catalog?.options ?? [], p?.config), [catalog, p?.config])
  const runs = useMemo(() => (existing ? runsOf(existing, allRuns ?? []) : []), [existing, allRuns])
  if (!p || !view) return <Page><Empty title={id && view && !existing ? "No such profile" : "Loading"} /></Page>

  const r = p.role ?? "worker"
  const agent = agents.find((a) => a.id === p.agent)
  const usable = (creds?.credentials ?? []).filter((c) => !agent || c.provider === agent.provider)
  const toggle = (key: "skills" | "helpers", itemId: string, on: boolean) =>
    setP({ ...p, [key]: on ? [...(p[key] ?? []), itemId] : (p[key] ?? []).filter((x) => x !== itemId) })
  const setConfig = (option: string, value: string) => setP({ ...p, config: { ...p.config, [option]: value } })
  const sharedText = lib?.roles[r]
  const modes = selectOptions(shown).filter((o) => o.category === "mode")
  const settings = selectOptions(shown).filter((o) => o.category !== "mode")
  const advisors = view.profiles.filter((x) => x.role === "advisor")
  const advisor = advisors.find((x) => x.default) ?? advisors[0]
  const advisorModel = (a: Profile) => {
    const m = withConfig(options, a.config).find((o) => o.category === "model")
    return m ? choiceLabel(m) : a.config?.model
  }
  // The server keeps a role's default until another profile takes it.
  const keptDefault = !!existing?.default && existing.role === p.role
  const week = startedThisWeek(runs)
  const label = existing && usageLabel(existing, workingNow(runs).length)

  const edited = { ...p, allow: lines(allow), deny: lines(deny) }
  // A new profile is a change until it is created or given up.
  const profileChanged = !existing || asSaved(edited) !== asSaved(existing)
  const savedOn = !!view.roles.advisor?.on
  const on = reviewOn ?? savedOn
  const changed = profileChanged || on !== savedOn
  const discard = () => (existing ? fill(existing) : navigate("/settings/profiles"))
  const save = () => {
    setBusy(true)
    const run = async () => {
      const out = profileChanged ? await api.saveProfile(edited) : existing!
      if (on !== savedOn) await api.setRole("advisor", on)
      toast.success(profileChanged ? `${out.name} saved. Runs get it with their next sandbox.` : on ? "New runs get a reviewer" : "New runs go without a reviewer")
      if (existing) await load()
      else navigate(`/settings/profiles/${out.id}`)
    }
    run().catch((e) => toast.error(e.message)).finally(() => setBusy(false))
  }
  // A copy is made of what the page shows, changes included, and opened.
  const duplicate = () =>
    api.saveProfile({ ...edited, id: undefined, builtin: undefined, changed: undefined, default: false, name: `${edited.name?.trim() || existing?.name} copy` }).then(
      (c) => { toast.success(`${c.name} made`); navigate(`/settings/profiles/${c.id}`) },
      (e) => toast.error(e.message),
    )
  const reset = (x: Profile) =>
    api.resetProfile(x.id).then(() => { toast.success("Back to Factory's version"); load() }, (e) => toast.error(e.message))

  const config = (
    <div className="columns-[25rem] gap-4 *:mb-4 *:break-inside-avoid">
      <SettingsBox title="Agent" sub="Which coding agent runs, with which model, and how it signs in">
        <Setting label="Name" note="Shown in pickers and lists">
          <Input
            aria-label="Name"
            className="h-8 w-56 text-sm"
            value={p.name ?? ""}
            autoFocus={!p.id}
            onChange={(e) => setP({ ...p, name: e.target.value })}
            placeholder="Frontend worker"
          />
        </Setting>
        <Setting label="Harness" note="The agent program inside the sandbox">
          <Select value={p.agent} onValueChange={(v) => setP({ ...p, agent: v })}>
            <SelectTrigger size="sm" className={pill} aria-label="Harness"><SelectValue /></SelectTrigger>
            <SelectContent position="popper" align="end">
              {agents.map((a) => <SelectItem key={a.id} value={a.id}>{a.name}</SelectItem>)}
              {!agents.some((a) => a.id === "codex") && <SelectItem value="codex" disabled>Codex, comes with the advisor</SelectItem>}
            </SelectContent>
          </Select>
        </Setting>
        {settings.map((o) => (
          <Setting key={o.id} label={o.name} note={optionNotes[o.category ?? ""] ?? o.description}>
            <OptionSelect option={o} onChange={(v) => setConfig(o.id, v)} />
          </Setting>
        ))}
        <Setting label="Credential" note="How the agent signs in">
          <Select value={p.credential || "default"} onValueChange={(v) => setP({ ...p, credential: v === "default" ? "" : v })}>
            <SelectTrigger size="sm" className={pill} aria-label="Credential"><SelectValue /></SelectTrigger>
            <SelectContent position="popper" align="end">
              <SelectItem value="default">The default credential</SelectItem>
              {usable.map((c) => <SelectItem key={c.id} value={c.id}>{c.name} · …{c.hint}</SelectItem>)}
            </SelectContent>
          </Select>
        </Setting>
        <Setting label="Role" note={r === "advisor" ? "Reads along and gives a second opinion" : "Does the work of a run"}>
          <Segmented
            label="Role"
            value={r}
            onChange={(next) => setP({ ...p, role: next, ...(next === "advisor" ? { cadence: p.cadence ?? "turn", strictness: p.strictness ?? "normal" } : {}) })}
            options={[{ value: "worker", label: "Worker" }, { value: "advisor", label: "Advisor" }]}
          />
        </Setting>
        <Setting
          label={r === "advisor" ? "Default advisor" : "Default for new runs"}
          note={keptDefault ? "Make another profile the default to change this" : r === "advisor" ? "The advisor that joins new runs" : "New runs start from it unless they pick another"}
        >
          <Toggle
            checked={!!p.default}
            disabled={keptDefault}
            onCheckedChange={(v) => setP({ ...p, default: v })}
            aria-label={r === "advisor" ? "Default advisor" : "Default for new runs"}
          />
        </Setting>
      </SettingsBox>

      {r === "advisor" ? (
        <SettingsBox title="Reviewer" sub="When this advisor reads along, and how much it says">
          <Setting label="Review every turn" note={p.cadence === "end" ? "Only after turns a person started" : "After each turn the worker finishes"}>
            <Toggle checked={(p.cadence ?? "turn") === "turn"} onCheckedChange={(v) => setP({ ...p, cadence: v ? "turn" : "end" })} aria-label="Review every turn" />
          </Setting>
          <Setting label="Strictness" note={strictness[p.strictness ?? "normal"].note}>
            <Select value={p.strictness ?? "normal"} onValueChange={(v) => setP({ ...p, strictness: v as Profile["strictness"] })}>
              <SelectTrigger size="sm" className={pill} aria-label="Strictness"><SelectValue /></SelectTrigger>
              <SelectContent position="popper" align="end">
                {Object.entries(strictness).map(([value, s]) => <SelectItem key={value} value={value}>{s.label}</SelectItem>)}
              </SelectContent>
            </Select>
          </Setting>
          {existing?.default && (
            <Setting label="Joins new runs" note={on ? "New runs get this advisor unless they turn it off" : "New runs go without, unless they turn it on"}>
              <Toggle checked={on} onCheckedChange={setReviewOn} aria-label="Joins new runs" />
            </Setting>
          )}
        </SettingsBox>
      ) : (
        <SettingsBox title="Reviewer" sub="A second agent that reads along and leaves notes">
          {advisor ? (
            <>
              <Setting label="Review new runs" note="For new runs of every profile; each run can turn it off">
                <Toggle checked={on} onCheckedChange={setReviewOn} aria-label="Review new runs" />
              </Setting>
              <Setting
                label="Reviewer"
                note={[advisorModel(advisor), advisor.cadence === "end" ? "after turns a person started" : "after every turn", strictness[advisor.strictness ?? "normal"].label.toLowerCase()].filter(Boolean).join(" · ")}
              >
                <Button asChild variant="secondary" className={cn(pill, "pr-2 pl-3.5 font-normal")}>
                  <Link href={`/settings/profiles/${advisor.id}`}>
                    <span className="truncate">{advisor.name}</span>
                    <ChevronRightIcon className="text-muted-foreground" />
                  </Link>
                </Button>
              </Setting>
            </>
          ) : (
            <Setting label="No reviewer yet" note="Make an advisor profile to have a second agent read along">
              <IconButton label="New advisor" onClick={() => navigate("/settings/profiles/new/advisor")}><PlusIcon /></IconButton>
            </Setting>
          )}
        </SettingsBox>
      )}

      <SettingsBox title="Permissions" sub="What the agent may do without asking you">
        {modes.map((o) => (
          <Setting key={o.id} label="Permission mode" note={optionNotes.mode}>
            <OptionSelect option={o} onChange={(v) => setConfig(o.id, v)} />
          </Setting>
        ))}
        <Setting label="Always allowed" note={rulesNote(lines(allow), "Nothing beyond what the mode allows")}>
          <RulesEditor title="Always allowed" help={ruleHelp} value={allow} onChange={setAllow} placeholder="Bash(npm test:*)" />
        </Setting>
        <Setting label="Denied" note={rulesNote(lines(deny), "Nothing is denied outright")}>
          <RulesEditor
            title="Denied"
            help={<>{ruleHelp} Denied stays denied in every mode, also in Never asks.</>}
            value={deny}
            onChange={setDeny}
            placeholder={"Bash(git push:*)\nBash(curl:*)"}
          />
        </Setting>
        <Setting label="Only these rules" note="Ignore rules from repositories and the agent's own settings">
          <Toggle checked={!!p.onlyTheseRules} onCheckedChange={(v) => setP({ ...p, onlyTheseRules: v })} aria-label="Only these rules" />
        </Setting>
      </SettingsBox>

      <SettingsBox title="Instructions" sub={`How this profile works, in Markdown, after what every ${r} is told`}>
        <Setting label="Extra instructions" note={preview(p.instructions) || "None yet"} tip={p.instructions || undefined}>
          <IconButton label="Edit the instructions" onClick={() => setWriting(true)}><PencilIcon /></IconButton>
        </Setting>
        <Setting
          label={<>What every {r} is told<span className="font-normal text-muted-foreground"> · {roleTextState(sharedText)}</span></>}
          note={sharedText?.text ? preview(sharedText.text) : `Standing instructions for all ${r}s, before each profile's own`}
          tip={sharedText?.text || undefined}
        >
          <IconButton label={`Edit what every ${r} is told`} onClick={() => setRoleText(r)}><PencilIcon /></IconButton>
        </Setting>
      </SettingsBox>

      <SettingsBox
        title="Skills"
        sub={lib ? `${(p.skills ?? []).filter((k) => lib.skills.some((s) => s.id === k)).length} of ${plural(lib.skills.length, "skill")} are available to this profile` : undefined}
        aside={<LibraryLink>Manage skills</LibraryLink>}
      >
        {lib && lib.skills.length === 0 && <Setting label="No skills yet" note="A skill is loaded when a task matches its description" />}
        {lib?.skills.map((k) => (
          <Setting key={k.id} label={<span className="mono font-medium text-[13px]">{k.name}</span>} note={k.description}>
            <Toggle checked={!!p.skills?.includes(k.id)} onCheckedChange={(v) => toggle("skills", k.id, v)} aria-label={k.name} />
          </Setting>
        ))}
      </SettingsBox>

      <SettingsBox
        title="Helpers"
        sub={lib ? `Smaller agents it can hand work to: ${(p.helpers ?? []).filter((k) => lib.helpers.some((h) => h.id === k)).length} of ${lib.helpers.length}` : undefined}
        aside={<LibraryLink>Manage helpers</LibraryLink>}
      >
        {lib && lib.helpers.length === 0 && <Setting label="No helpers yet" note="Each helper has its own instructions, tools and model" />}
        {lib?.helpers.map((h) => (
          <Setting
            key={h.id}
            label={
              <>
                <span className="mono font-medium text-[13px]">{h.name}</span>
                <span className="font-normal text-[12.5px] text-dim"> · {h.model || "same model"} · {h.tools?.length ? h.tools.join(", ") : "all tools"}</span>
              </>
            }
            note={h.description}
          >
            <Toggle checked={!!p.helpers?.includes(h.id)} onCheckedChange={(v) => toggle("helpers", h.id, v)} aria-label={h.name} />
          </Setting>
        ))}
      </SettingsBox>
    </div>
  )

  return (
    <Page
      width="max-w-none"
      className="gap-4 pt-7"
      bar={
        <SaveBar
          changed={changed}
          saving={busy}
          disabled={!p.name?.trim()}
          onSave={save}
          onDiscard={discard}
          note={existing ? "Unsaved changes" : p.name?.trim() ? `New ${r === "advisor" ? "advisor" : "profile"}` : "Give it a name to create it"}
          label={existing ? "Save changes" : "Create"}
        />
      }
    >
      <PageHeader
        title={existing ? existing.name : `New ${r === "advisor" ? "advisor" : "profile"}`}
        badge={label && <Pill>{label}</Pill>}
        sub={
          existing?.builtin
            ? `${about} ${existing.changed ? "This one shipped with Factory and was changed here, so Factory's updates no longer reach it." : "This one shipped with Factory and follows its updates until it is changed here."}`
            : about
        }
        action={
          existing && (
            <>
              <IconButton label="Duplicate profile" variant="secondary" onClick={duplicate}><CopyIcon /></IconButton>
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <IconButton label="More actions" variant="secondary"><EllipsisIcon /></IconButton>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" className="w-56">
                  {existing.builtin && existing.changed && (
                    <>
                      <DropdownMenuItem onSelect={() => reset(existing)}>Reset to Factory's version</DropdownMenuItem>
                      <DropdownMenuSeparator />
                    </>
                  )}
                  <DropdownMenuItem onSelect={() => setRemoving(existing)}>Delete</DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
            </>
          )
        }
      />

      <div className="@container/profile flex min-w-0 items-start gap-4">
        {existing ? (
          <Tabs value={tab} onValueChange={setTab} className="min-w-0 flex-1 gap-5">
            <TabsList variant="line" className="p-0 group-data-horizontal/tabs:h-auto">
              <TabsTrigger value="configuration" className={tabClass}>Configuration</TabsTrigger>
              <TabsTrigger value="runs" className={tabClass}>{runsTabLabel(runs.length, week.length)}</TabsTrigger>
            </TabsList>
            <TabsContent value="configuration" className="text-base">{config}</TabsContent>
            <TabsContent value="runs" className="text-base"><ProfileRuns runs={runs} role={r} /></TabsContent>
          </Tabs>
        ) : (
          <div className="min-w-0 flex-1 pt-1">{config}</div>
        )}
        {existing && <ProfileAside profile={existing} runs={runs} className="sticky top-6 hidden @min-[96rem]/profile:flex" />}
      </div>

      <TextDialog
        open={writing}
        onOpenChange={setWriting}
        title="Extra instructions"
        description={<>How this profile works, in Markdown. They come after what every {r} is told, and the agent cannot change them. They are saved with the profile.</>}
        value={p.instructions ?? ""}
        onChange={(text) => setP({ ...p, instructions: text })}
        placeholder={"Work test first. Keep commits small.\nAsk before changing the database schema."}
      />
      <RoleTextDialog role={roleText} lib={lib} onClose={() => setRoleText(undefined)} onDone={refreshLib} />
      <RemoveDialog
        profile={removing}
        onClose={() => setRemoving(undefined)}
        onRemoved={() => { toast.success("Deleted"); navigate("/settings/profiles") }}
      />
    </Page>
  )
}

// LibraryLink leads to the page where skills and helpers are written.
function LibraryLink({ children }: { children: string }) {
  return (
    <Link
      href="/settings/library"
      className="inline-flex h-7 items-center rounded-full px-2.5 text-[12.5px] text-muted-foreground transition-colors duration-(--duration-quick) hover:bg-secondary hover:text-foreground"
    >
      {children}
    </Link>
  )
}
