import { useEffect, useState } from "react"
import { toast } from "sonner"

import {
  AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription,
  AlertDialogFooter, AlertDialogHeader, AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Textarea } from "@/components/ui/textarea"
import { usePolled } from "@/hooks/use-run"
import { api, type Helper, type Profile, type Skill } from "@/lib/api"

import { ListCard, Page, PageHeader, SectionLabel } from "./bits"
import { BackToSettings } from "./settings-page"

type Entry = { kind: "skill"; item: Partial<Skill> } | { kind: "helper"; item: Partial<Helper> }

function usedBy(id: string, profiles: Profile[], key: "skills" | "helpers"): string {
  const names = profiles.filter((p) => p[key]?.includes(id)).map((p) => p.name)
  return names.length ? `used by ${names.join(", ")}` : "not used by any profile"
}

// LibraryPage keeps the skills and helpers profiles can give their agents.
export function LibraryPage() {
  const { data, refresh } = usePolled(api.library, 0)
  const { data: profileData } = usePolled(api.profiles, 0)
  const [editing, setEditing] = useState<Entry>()
  const [removing, setRemoving] = useState<{ id: string; name: string }>()
  const profiles = profileData?.profiles ?? []

  return (
    <Page>
      <PageHeader
        back={<BackToSettings />}
        title="Skills and helpers"
        sub="What profiles can give their agents. Skills are instructions an agent loads when a task matches; helpers are smaller agents it can hand work to. Pick them per profile under Agent profiles."
        action={<Button size="lg" onClick={() => setEditing({ kind: "skill", item: { name: "", description: "", body: "" } })}>New skill</Button>}
      />

      <section className="flex flex-col gap-2.5">
        <SectionLabel className="px-1">Skills</SectionLabel>
        <ListCard>
          {data && data.skills.length === 0 && (
            <div className="px-4 py-6 text-center text-muted-foreground text-sm">
              No skills yet. A skill could say how your team writes release notes, deploys, or uses its design system.
            </div>
          )}
          {data?.skills.map((k) => (
            <button key={k.id} type="button" onClick={() => setEditing({ kind: "skill", item: k })} className="flex min-h-(--row-h) w-full cursor-pointer items-center gap-3 px-4 py-2.5 text-left hover:bg-muted">
              <span className="flex min-w-0 flex-1 flex-col">
                <span className="truncate">
                  <span className="mono font-medium">{k.name}</span>
                  {k.builtin && <span className="text-muted-foreground text-sm">{k.changed ? " · shipped, changed here" : " · shipped with Factory"}</span>}
                </span>
                <span className="truncate text-muted-foreground text-sm">{k.description}</span>
              </span>
              <span className="shrink-0 text-muted-foreground text-sm">{usedBy(k.id, profiles, "skills")}</span>
            </button>
          ))}
        </ListCard>
      </section>

      <section className="flex flex-col gap-2.5">
        <div className="flex items-baseline gap-3 px-1">
          <SectionLabel className="flex-1">Helpers</SectionLabel>
          <Button variant="ghost" size="sm" onClick={() => setEditing({ kind: "helper", item: { name: "", description: "", body: "", tools: [], model: "" } })}>New helper</Button>
        </div>
        <ListCard>
          {data?.helpers.map((h) => (
            <button key={h.id} type="button" onClick={() => setEditing({ kind: "helper", item: h })} className="flex min-h-(--row-h) w-full cursor-pointer items-center gap-3 px-4 py-2.5 text-left hover:bg-muted">
              <span className="flex min-w-0 flex-1 flex-col">
                <span className="truncate">
                  <span className="mono font-medium">{h.name}</span>
                  <span className="text-muted-foreground text-sm">
                    {" · "}{h.model || "same model"}{h.builtin ? (h.changed ? " · shipped, changed here" : " · shipped with Factory") : ""}
                  </span>
                </span>
                <span className="truncate text-muted-foreground text-sm">{h.description}</span>
              </span>
              <span className="shrink-0 text-muted-foreground text-sm">{usedBy(h.id, profiles, "helpers")}</span>
            </button>
          ))}
        </ListCard>
        <p className="px-1 text-muted-foreground text-sm">The shipped helpers draw on ideas from the reviewers in oh-my-pi, written for Claude Code's tools.</p>
      </section>

      <Editor entry={editing} onClose={() => setEditing(undefined)} onDone={refresh} onRemove={(id, name) => setRemoving({ id, name })} />
      <AlertDialog open={!!removing} onOpenChange={(o) => !o && setRemoving(undefined)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete {removing?.name}?</AlertDialogTitle>
            <AlertDialogDescription>Profiles that use it lose it with their runs' next sandbox.</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Keep it</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              onClick={() => removing && api.removeLibraryEntry(removing.id).then(() => { setEditing(undefined); refresh(); toast.success("Deleted") }, (e) => toast.error(e.message))}
            >
              Delete
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Page>
  )
}

function Field({ label, hint, children }: { label: string; hint?: string; children: React.ReactNode }) {
  return (
    <label className="flex flex-col gap-1.5 text-sm">
      <span className="font-medium">{label}</span>
      {children}
      {hint && <span className="text-muted-foreground text-xs">{hint}</span>}
    </label>
  )
}

function Editor({ entry, onClose, onDone, onRemove }: {
  entry?: Entry
  onClose: () => void
  onDone: () => void
  onRemove: (id: string, name: string) => void
}) {
  const [item, setItem] = useState<Partial<Skill & Helper>>({})
  const [tools, setTools] = useState("")
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    if (!entry) return
    setItem({ ...entry.item })
    setTools(((entry.item as Partial<Helper>).tools ?? []).join(", "))
  }, [entry])
  if (!entry) return <Dialog open={false} />
  const helper = entry.kind === "helper"
  const save = () => {
    setBusy(true)
    const p = helper
      ? api.saveHelper({ ...item, tools: tools.split(",").map((t) => t.trim()).filter(Boolean) } as Partial<Helper>)
      : api.saveSkill(item as Partial<Skill>)
    p.then(() => { onClose(); onDone(); toast.success("Saved. Runs get it with their next sandbox.") }, (e) => toast.error(e.message)).finally(() => setBusy(false))
  }
  const reset = () =>
    item.id && api.resetLibraryEntry(item.id).then(() => { onClose(); onDone(); toast.success("Back to the shipped version") }, (e) => toast.error(e.message))
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>{item.id ? `Edit ${entry.item.name}` : helper ? "New helper" : "New skill"}</DialogTitle>
          <DialogDescription>
            {helper
              ? "The main agent decides by the description when to hand work to the helper."
              : "The agent sees only the name and description until a task matches; then it reads the rest."}
          </DialogDescription>
        </DialogHeader>
        <form className="flex flex-col gap-3.5" onSubmit={(e) => { e.preventDefault(); save() }}>
          <Field label="Name" hint="Lowercase letters, digits and dashes.">
            <Input className="mono" value={item.name ?? ""} onChange={(e) => setItem({ ...item, name: e.target.value })} placeholder={helper ? "test-runner" : "release-notes"} />
          </Field>
          <Field label="Description" hint={helper ? "When to use it, in one or two sentences." : "What it is for and when to load it."}>
            <Textarea className="min-h-16" value={item.description ?? ""} onChange={(e) => setItem({ ...item, description: e.target.value })} />
          </Field>
          {helper && (
            <div className="grid grid-cols-2 gap-3">
              <Field label="Tools" hint="Comma separated, like Read, Grep, Bash. Empty: all of the main agent's.">
                <Input className="mono" value={tools} onChange={(e) => setTools(e.target.value)} />
              </Field>
              <Field label="Model">
                <Select value={item.model || "same"} onValueChange={(v) => setItem({ ...item, model: v === "same" ? "" : (v as Helper["model"]) })}>
                  <SelectTrigger className="w-full"><SelectValue /></SelectTrigger>
                  <SelectContent>
                    <SelectItem value="same">Same as the main agent</SelectItem>
                    <SelectItem value="haiku">Haiku, fast</SelectItem>
                    <SelectItem value="sonnet">Sonnet</SelectItem>
                    <SelectItem value="opus">Opus, thorough</SelectItem>
                  </SelectContent>
                </Select>
              </Field>
            </div>
          )}
          <Field label="Instructions" hint="Markdown.">
            <Textarea className="mono field-sizing-fixed h-[45dvh] min-h-48 resize-none overflow-y-auto text-sm" spellCheck={false} value={item.body ?? ""} onChange={(e) => setItem({ ...item, body: e.target.value })} />
          </Field>
          <div className="flex flex-wrap items-center gap-2">
            {item.id && <Button type="button" variant="outline" onClick={() => onRemove(item.id!, item.name ?? "")}>Delete</Button>}
            {item.builtin && entry.item.changed && <Button type="button" variant="ghost" onClick={reset}>Reset to shipped</Button>}
            <span className="flex-1" />
            <Button type="button" variant="ghost" onClick={onClose}>Cancel</Button>
            <Button type="submit" size="lg" disabled={busy || !item.name?.trim()}>Save</Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}
