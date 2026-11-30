import { useEffect, useMemo, useState, type ReactNode } from "react"
import { toast } from "sonner"
import { Link, useLocation } from "wouter"
import { DotsThreeIcon } from "@phosphor-icons/react"

import {
  AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription,
  AlertDialogFooter, AlertDialogHeader, AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { Textarea } from "@/components/ui/textarea"
import { usePolled } from "@/hooks/use-run"
import { api, type ConfigOption, type Credential, type LibraryView, type Profile, type Role } from "@/lib/api"
import { modeLabels } from "@/lib/states"

import { Empty, ListCard, Page, PageHeader, Segmented, SectionLabel, SaveBar } from "./bits"
import { choiceLabel, selectOptions, shownOptions, triggerLabel } from "./composer"
import { BackToSettings } from "./settings-page"

const roleNames: Record<Role, { one: string; many: string; note: string }> = {
  worker: { one: "worker", many: "Workers", note: "Do the work of a run. New runs start from the default one; the composer on Home can pick another." },
  advisor: { one: "advisor", many: "Advisors", note: "Read along and give a second opinion, with another model or provider if you like. Advisors join runs once the advisor is built; profiles can be prepared now." },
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

function plural(n: number, one: string, many = `${one}s`) {
  return `${n} ${n === 1 ? one : many}`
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

function preview(text: string): string {
  return text.split("\n").map((l) => l.trim()).filter(Boolean).slice(0, 2).join(" ")
}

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
    <Page>
      <PageHeader
        title="Agent profiles"
        sub="What each role does, and which agent does it with which model, instructions, skills and rights. A run starts from a profile; what is picked in the composer goes on top."
        action={<Button size="lg" onClick={() => navigate("/settings/profiles/new/worker")}>New profile</Button>}
      />
      {(["worker", "advisor"] as Role[]).map((role) => {
        const list = profiles.filter((p) => p.role === role)
        const text = lib?.roles[role]
        return (
          <section key={role} className="flex flex-col gap-2.5">
            <div className="flex items-baseline gap-3 px-1">
              <SectionLabel className="flex-1">{roleNames[role].many}</SectionLabel>
              {role === "advisor" && <Button variant="ghost" size="sm" onClick={() => navigate("/settings/profiles/new/advisor")}>New advisor</Button>}
            </div>
            <p className="-mt-1 px-1 text-muted-foreground text-sm">{roleNames[role].note}</p>
            <ListCard>
              <button type="button" onClick={() => setRoleText(role)} className="flex min-h-(--row-h) w-full cursor-pointer items-center gap-3 px-4 py-2.5 text-left hover:bg-muted">
                <span className="flex min-w-0 flex-1 flex-col">
                  <span className="font-medium">
                    What every {roleNames[role].one} is told
                    <span className="font-normal text-muted-foreground"> · {text?.custom ? "changed here" : text?.text ? "Factory's text" : "nothing yet"}</span>
                  </span>
                  <span className="truncate text-muted-foreground text-sm">
                    {text?.text ? preview(text.text) : `Add standing instructions for all ${roleNames[role].many.toLowerCase()}, before each profile's own.`}
                  </span>
                </span>
                <span className="text-muted-foreground text-sm">Edit</span>
              </button>
              {role !== "worker" && data && (
                <label className="flex min-h-(--row-h) items-center gap-3 px-4 py-2.5">
                  <span className="flex min-w-0 flex-1 flex-col">
                    <span className="font-medium">Joins new runs</span>
                    <span className="text-muted-foreground text-sm">
                      {list.length === 0
                        ? "Make an advisor profile first."
                        : data.roles[role]?.on
                          ? `New runs get ${list.find((p) => p.default)?.name ?? "the default"} unless they turn it off.`
                          : "New runs go without, unless they turn it on. Each run can change it later in its sandbox menu."}
                    </span>
                  </span>
                  <Switch
                    checked={!!data.roles[role]?.on}
                    disabled={list.length === 0}
                    onCheckedChange={(on) => api.setRole(role, on).then(refresh, (e) => toast.error(e.message))}
                    aria-label={`${roleNames[role].many} join new runs`}
                  />
                </label>
              )}
              {list.map((p) => (
                <div key={p.id} className="flex min-h-(--row-h) items-center gap-3 py-2.5 pr-2 pl-4 hover:bg-muted">
                  <Link href={`/settings/profiles/${p.id}`} className="flex min-w-0 flex-1 flex-col">
                    <span className="truncate font-medium">
                      {p.name}
                      {p.default && <span className="font-normal text-muted-foreground"> · default</span>}
                      {p.builtin && p.changed && <span className="font-normal text-muted-foreground"> · changed here</span>}
                    </span>
                    <span className="truncate text-muted-foreground text-sm">
                      {[agents.find((a) => a.id === p.agent)?.name ?? p.agent, profileSummary(p, options), credentialName(p, credentials), kitSummary(p)]
                        .filter(Boolean).join(" · ")}
                    </span>
                  </Link>
                  <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                      <Button variant="ghost" size="icon" aria-label={`Actions for ${p.name}`}><DotsThreeIcon weight="bold" /></Button>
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
            </ListCard>
          </section>
        )
      })}
      <RoleTextDialog role={roleText} lib={lib} onClose={() => setRoleText(undefined)} onDone={refreshLib} />
      <AlertDialog open={!!removing} onOpenChange={(o) => !o && setRemoving(undefined)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete {removing?.name}?</AlertDialogTitle>
            <AlertDialogDescription>Runs that started from it get the default profile's instructions and settings with their next sandbox. New runs can no longer pick it.</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Keep it</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              onClick={() => removing && api.removeProfile(removing.id).then(() => { refresh(); toast.success("Deleted") }, (e) => toast.error(e.message))}
            >
              Delete
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Page>
  )
}

// RoleTextDialog edits what every agent of a role is told.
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

function Section({ title, sub, children }: { title: string; sub?: ReactNode; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-2.5">
      <div className="flex flex-col gap-0.5 px-1">
        <SectionLabel>{title}</SectionLabel>
        {sub && <p className="text-muted-foreground text-sm">{sub}</p>}
      </div>
      <div className="flex flex-col gap-3.5 rounded-box bg-card p-4">{children}</div>
    </section>
  )
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid grid-cols-[140px_minmax(0,1fr)] items-center gap-3 text-sm">
      <span className="font-medium">{label}</span>
      {children}
    </div>
  )
}

const lines = (s: string) => s.split("\n").map((l) => l.trim()).filter(Boolean)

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

// ProfilePage edits one profile, or makes a new one for a role.
export function ProfilePage({ id, role }: { id?: string; role?: Role }) {
  const { data } = usePolled(api.profiles, 0)
  const { data: lib } = usePolled(api.library, 0)
  const { data: catalog } = usePolled(api.agent, 0)
  const { data: creds } = usePolled(api.credentials, 0)
  const [, navigate] = useLocation()
  const [p, setP] = useState<Partial<Profile>>()
  const [allow, setAllow] = useState("")
  const [deny, setDeny] = useState("")
  const [busy, setBusy] = useState(false)
  const options = catalog?.options ?? []
  const agents = data?.agents ?? []
  const existing = data?.profiles.find((x) => x.id === id)

  useEffect(() => {
    if (p || !data || !catalog) return
    if (id) {
      if (!existing) return
      setP({ ...existing, config: { ...existing.config } })
      setAllow((existing.allow ?? []).join("\n"))
      setDeny((existing.deny ?? []).join("\n"))
    } else {
      const r = role ?? "worker"
      setP({
        role: r,
        agent: agents[0]?.id ?? "claude-code",
        name: "",
        config: Object.fromEntries(selectOptions(options).map((o) => [o.id, startValue(o)])),
        ...(r === "advisor" ? { cadence: "turn" as const, strictness: "normal" as const } : {}),
      })
    }
  }, [data, catalog, existing, id, role, p, agents, options])

  const shown = useMemo(() => withConfig(options, p?.config), [options, p?.config])
  if (!p) return <Page><Empty title={id && data && !existing ? "No such profile" : "Loading"} /></Page>

  const agent = agents.find((a) => a.id === p.agent)
  const usable = (creds?.credentials ?? []).filter((c) => !agent || c.provider === agent.provider)
  const toggle = (key: "skills" | "helpers", itemId: string, on: boolean) =>
    setP({ ...p, [key]: on ? [...(p[key] ?? []), itemId] : (p[key] ?? []).filter((x) => x !== itemId) })
  const roleText = lib?.roles[p.role ?? "worker"]

  const edited = { ...p, allow: lines(allow), deny: lines(deny) }
  // A new profile is a change until it is created or given up.
  const changed = !existing || asSaved(edited) !== asSaved(existing)
  const discard = () => (existing ? setP(undefined) : navigate("/settings/profiles"))
  const save = () => {
    setBusy(true)
    api.saveProfile(edited).then(
      (out) => {
        toast.success(`${out.name} saved. Runs get it with their next sandbox.`)
        navigate("/settings/profiles")
      },
      (e) => toast.error(e.message),
    ).finally(() => setBusy(false))
  }

  return (
    <Page
      bar={
        <SaveBar
          changed={changed}
          saving={busy}
          disabled={!p.name?.trim()}
          onSave={save}
          onDiscard={discard}
          note={existing ? "Unsaved changes" : p.name?.trim() ? `New ${p.role === "advisor" ? "advisor" : "profile"}` : "Give it a name to create it"}
          label={existing ? "Save changes" : "Create"}
        />
      }
    >
      <PageHeader
        back={<BackToSettings to="/settings/profiles" label="Agent profiles" />}
        title={p.id ? existing?.name : `New ${p.role === "advisor" ? "advisor" : "profile"}`}
        sub={
          existing?.builtin
            ? existing.changed
              ? "Shipped with Factory and changed here, so Factory's updates no longer reach it. Applies to runs from their next sandbox on."
              : "Shipped with Factory. It follows Factory's updates until it is changed here. Applies to runs from their next sandbox on."
            : "Applies to runs that start from it, from their next sandbox on."
        }
        action={
          existing?.builtin && existing.changed && (
            <Button variant="ghost" size="lg" onClick={() => api.resetProfile(existing.id).then(() => { toast.success("Back to Factory's version"); navigate("/settings/profiles") }, (e) => toast.error(e.message))}>
              Reset to Factory's version
            </Button>
          )
        }
      />

      <Section title="Basics">
        <Field label="Name">
          <Input value={p.name ?? ""} autoFocus={!p.id} onChange={(e) => setP({ ...p, name: e.target.value })} placeholder="Frontend worker" />
        </Field>
        <Field label="Role">
          <Segmented
            label="Role"
            value={p.role ?? "worker"}
            onChange={(r) => setP({ ...p, role: r, ...(r === "advisor" ? { cadence: p.cadence ?? "turn", strictness: p.strictness ?? "normal" } : {}) })}
            options={[{ value: "worker", label: "Worker" }, { value: "advisor", label: "Advisor" }]}
            className="self-start"
          />
        </Field>
        <Field label="Agent">
          <Select value={p.agent} onValueChange={(v) => setP({ ...p, agent: v })}>
            <SelectTrigger className="w-full"><SelectValue /></SelectTrigger>
            <SelectContent>
              {agents.map((a) => <SelectItem key={a.id} value={a.id}>{a.name}</SelectItem>)}
              <SelectItem value="codex" disabled>Codex, comes with the advisor</SelectItem>
            </SelectContent>
          </Select>
        </Field>
        {selectOptions(shown).map((o) => (
          <Field key={o.id} label={o.name}>
            <Select value={o.currentValue} onValueChange={(v) => setP({ ...p, config: { ...p.config, [o.id]: v } })}>
              <SelectTrigger className="w-full"><SelectValue>{choiceLabel(o)}</SelectValue></SelectTrigger>
              <SelectContent>
                {o.options!.map((c) => (
                  <SelectItem key={c.value} value={c.value} title={c.description}>
                    {o.category === "mode" ? (modeLabels[c.value] ?? c.name) : c.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
        ))}
        <Field label="Credential">
          <Select value={p.credential || "default"} onValueChange={(v) => setP({ ...p, credential: v === "default" ? "" : v })}>
            <SelectTrigger className="w-full"><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value="default">The default credential</SelectItem>
              {usable.map((c) => <SelectItem key={c.id} value={c.id}>{c.name} · …{c.hint}</SelectItem>)}
            </SelectContent>
          </Select>
        </Field>
        {p.role === "advisor" && (
          <>
            <Field label="Reads along">
              <Segmented
                label="Cadence"
                value={p.cadence ?? "turn"}
                onChange={(cadence) => setP({ ...p, cadence })}
                options={[{ value: "turn", label: "After every turn" }, { value: "end", label: "When the work is done" }]}
                className="self-start"
              />
            </Field>
            <Field label="Strictness">
              <Segmented
                label="Strictness"
                value={p.strictness ?? "normal"}
                onChange={(strictness) => setP({ ...p, strictness })}
                options={[{ value: "relaxed", label: "Relaxed" }, { value: "normal", label: "Normal" }, { value: "strict", label: "Strict" }]}
                className="self-start"
              />
            </Field>
          </>
        )}
        <label className="flex items-center gap-2.5 text-sm">
          <Checkbox checked={!!p.default} onCheckedChange={(v) => setP({ ...p, default: !!v })} />
          Use for new runs, as the default {p.role ?? "worker"}
        </label>
      </Section>

      <Section
        title="Instructions"
        sub={<>How this profile works, in Markdown. They come after what every {p.role ?? "worker"} is told{roleText?.text ? "" : " (nothing so far)"}, and the agent cannot change them.</>}
      >
        <Textarea
          className="mono max-h-[60dvh] min-h-56 overflow-y-auto text-sm"
          spellCheck={false}
          value={p.instructions ?? ""}
          onChange={(e) => setP({ ...p, instructions: e.target.value })}
          placeholder={"Work test first. Keep commits small.\nAsk before changing the database schema."}
        />
      </Section>

      <Section title="Skills" sub={<>Loaded when a task matches their description. <Link href="/settings/library" className="underline underline-offset-2">Manage skills and helpers</Link></>}>
        {(lib?.skills.length ?? 0) === 0 && <p className="text-muted-foreground text-sm">No skills in the library yet.</p>}
        {lib?.skills.map((k) => (
          <label key={k.id} className="flex items-start gap-2.5 text-sm">
            <Checkbox className="mt-0.5" checked={!!p.skills?.includes(k.id)} onCheckedChange={(v) => toggle("skills", k.id, !!v)} />
            <span className="flex min-w-0 flex-col">
              <span className="mono font-medium">{k.name}</span>
              <span className="text-muted-foreground">{k.description}</span>
            </span>
          </label>
        ))}
      </Section>

      <Section title="Helpers" sub="Smaller agents this one can hand work to, each with its own instructions, tools and model.">
        {lib?.helpers.map((h) => (
          <label key={h.id} className="flex items-start gap-2.5 text-sm">
            <Checkbox className="mt-0.5" checked={!!p.helpers?.includes(h.id)} onCheckedChange={(v) => toggle("helpers", h.id, !!v)} />
            <span className="flex min-w-0 flex-col">
              <span>
                <span className="mono font-medium">{h.name}</span>
                <span className="text-muted-foreground"> · {h.model || "same model"} · {h.tools?.length ? h.tools.join(", ") : "all tools"}</span>
              </span>
              <span className="text-muted-foreground">{h.description}</span>
            </span>
          </label>
        ))}
      </Section>

      <Section
        title="Rights"
        sub={<>Rules for the agent's tools, one per line: a tool name, optionally with a pattern, like <span className="mono">Bash(git push:*)</span>, <span className="mono">Edit(docs/**)</span> or <span className="mono">WebFetch</span>. Denied stays denied in every mode, also in Never asks.</>}
      >
        <Field label="Always allowed">
          <Textarea className="mono min-h-20 text-sm" spellCheck={false} value={allow} onChange={(e) => setAllow(e.target.value)} placeholder="Bash(npm test:*)" />
        </Field>
        <Field label="Denied">
          <Textarea className="mono min-h-20 text-sm" spellCheck={false} value={deny} onChange={(e) => setDeny(e.target.value)} placeholder={"Bash(git push:*)\nBash(curl:*)"} />
        </Field>
        <label className="flex items-center gap-2.5 text-sm">
          <Checkbox checked={!!p.onlyTheseRules} onCheckedChange={(v) => setP({ ...p, onlyTheseRules: !!v })} />
          Only these rules apply; ignore rules from repositories and the agent's own settings
        </label>
      </Section>
    </Page>
  )
}
