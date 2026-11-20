import { useEffect, useState } from "react"
import { toast } from "sonner"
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
import { usePolled } from "@/hooks/use-run"
import { api, type AgentKind, type ConfigOption, type Credential, type Profile, type Role } from "@/lib/api"
import { modeLabels } from "@/lib/states"

import { ListCard, Page, PageHeader, Segmented, SectionLabel } from "./bits"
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

export function ProfilesPage() {
  const { data, refresh } = usePolled(api.profiles, 0)
  const { data: catalog } = usePolled(api.agent, 0)
  const { data: creds } = usePolled(api.credentials, 0)
  const [editing, setEditing] = useState<Partial<Profile>>()
  const [removing, setRemoving] = useState<Profile>()
  const options = catalog?.options ?? []
  const agents = data?.agents ?? []
  const credentials = creds?.credentials ?? []
  const profiles = data?.profiles ?? []

  const fresh = (role: Role): Partial<Profile> => ({
    role,
    agent: agents[0]?.id ?? "claude-code",
    name: "",
    config: Object.fromEntries(selectOptions(options).map((o) => [o.id, startValue(o)])),
    ...(role === "advisor" ? { cadence: "turn" as const, strictness: "normal" as const } : {}),
  })
  const makeDefault = (p: Profile) =>
    api.saveProfile({ ...p, default: true }).then(() => { refresh(); toast.success(`${p.name} is the default ${roleNames[p.role].one} now`) }, (e) => toast.error(e.message))

  return (
    <Page>
      <PageHeader
        back={<BackToSettings />}
        title="Agent profiles"
        sub="Which agent works with which model, effort, mode and credential. A run starts from a profile; what is picked in the composer goes on top."
        action={<Button size="lg" onClick={() => setEditing(fresh("worker"))}>New profile</Button>}
      />
      {(["worker", "advisor"] as Role[]).map((role) => {
        const list = profiles.filter((p) => p.role === role)
        return (
          <section key={role} className="flex flex-col gap-2.5">
            <div className="flex items-baseline gap-3 px-1">
              <SectionLabel className="flex-1">{roleNames[role].many}</SectionLabel>
              {role === "advisor" && <Button variant="ghost" size="sm" onClick={() => setEditing(fresh("advisor"))}>New advisor</Button>}
            </div>
            <p className="-mt-1 px-1 text-muted-foreground text-sm">{roleNames[role].note}</p>
            {role !== "worker" && data && (
              <label className="flex items-center gap-3 rounded-lg border bg-card px-4 py-3 shadow-card">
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
            {list.length > 0 && (
              <ListCard>
                {list.map((p) => (
                  <div key={p.id} className="flex min-h-(--row-h) items-center gap-3 py-2.5 pr-2 pl-4">
                    <button type="button" className="flex min-w-0 flex-1 cursor-pointer flex-col text-left" onClick={() => setEditing(p)}>
                      <span className="truncate font-medium">
                        {p.name}
                        {p.default && <span className="font-normal text-muted-foreground"> · default</span>}
                      </span>
                      <span className="truncate text-muted-foreground text-sm">
                        {[agents.find((a) => a.id === p.agent)?.name ?? p.agent, profileSummary(p, options), credentialName(p, credentials)].filter(Boolean).join(" · ")}
                        {p.role === "advisor" && ` · ${p.cadence === "end" ? "when the work is done" : "after every turn"}, ${p.strictness}`}
                      </span>
                    </button>
                    <DropdownMenu>
                      <DropdownMenuTrigger asChild>
                        <Button variant="ghost" size="icon" aria-label={`Actions for ${p.name}`}><DotsThreeIcon weight="bold" /></Button>
                      </DropdownMenuTrigger>
                      <DropdownMenuContent align="end" className="w-48">
                        <DropdownMenuItem onSelect={() => setEditing(p)}>Edit</DropdownMenuItem>
                        {!p.default && <DropdownMenuItem onSelect={() => makeDefault(p)}>Make default</DropdownMenuItem>}
                        <DropdownMenuItem onSelect={() => setEditing({ ...p, id: undefined, default: false, name: `${p.name} copy` })}>Duplicate</DropdownMenuItem>
                        <DropdownMenuSeparator />
                        <DropdownMenuItem onSelect={() => setRemoving(p)}>Delete</DropdownMenuItem>
                      </DropdownMenuContent>
                    </DropdownMenu>
                  </div>
                ))}
              </ListCard>
            )}
          </section>
        )
      })}
      <Editor profile={editing} onClose={() => setEditing(undefined)} onDone={refresh} options={options} agents={agents} credentials={credentials} />
      <AlertDialog open={!!removing} onOpenChange={(o) => !o && setRemoving(undefined)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete {removing?.name}?</AlertDialogTitle>
            <AlertDialogDescription>Runs that started from it keep their settings. New runs can no longer pick it.</AlertDialogDescription>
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

function Field({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="grid grid-cols-[120px_minmax(0,1fr)] items-center gap-3 text-sm">
      <span className="font-medium">{label}</span>
      {children}
    </div>
  )
}

function Editor({ profile, onClose, onDone, options, agents, credentials }: {
  profile?: Partial<Profile>
  onClose: () => void
  onDone: () => void
  options: ConfigOption[]
  agents: AgentKind[]
  credentials: Credential[]
}) {
  const [p, setP] = useState<Partial<Profile>>({})
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    if (profile) setP({ ...profile, config: { ...profile.config } })
  }, [profile])
  const agent = agents.find((a) => a.id === p.agent)
  const usable = credentials.filter((c) => !agent || c.provider === agent.provider)
  const shown = withConfig(options, p.config)
  const save = () => {
    setBusy(true)
    api.saveProfile(p).then(
      (out) => { onClose(); onDone(); toast.success(`${out.name} saved`) },
      (e) => toast.error(e.message),
    ).finally(() => setBusy(false))
  }
  return (
    <Dialog open={!!profile} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{p.id ? `Edit ${profile?.name}` : "New profile"}</DialogTitle>
          <DialogDescription>Applies to runs that start from it from now on.</DialogDescription>
        </DialogHeader>
        <form className="flex flex-col gap-3.5" onSubmit={(e) => { e.preventDefault(); save() }}>
          <Field label="Name">
            <Input value={p.name ?? ""} autoFocus onChange={(e) => setP({ ...p, name: e.target.value })} placeholder="Opus, careful" />
          </Field>
          <Field label="Role">
            <Segmented
              label="Role"
              value={p.role ?? "worker"}
              onChange={(role) => setP({ ...p, role, ...(role === "advisor" ? { cadence: p.cadence ?? "turn", strictness: p.strictness ?? "normal" } : {}) })}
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
          <div className="flex justify-end gap-2">
            <Button type="button" variant="ghost" onClick={onClose}>Cancel</Button>
            <Button type="submit" size="lg" disabled={busy || !p.name?.trim()}>Save</Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}
