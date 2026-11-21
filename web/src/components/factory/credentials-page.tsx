import { useEffect, useState } from "react"
import { toast } from "sonner"
import { DotsThreeIcon } from "@phosphor-icons/react"

import {
  AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription,
  AlertDialogFooter, AlertDialogHeader, AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { usePolled, useRuns } from "@/hooks/use-run"
import { api, type Catalog, type Credential, type CredentialKind, type CredentialKindInfo, type CredentialWindow, type UserView } from "@/lib/api"

import { Empty, LabeledMeter, ListCard, Page, PageHeader, Segmented } from "./bits"
import { ago, resetsAt, until, spendLine } from "./format"
import { BackToSettings } from "./settings-page"

// Usage is a subscription's use in its two windows, as the server reads it
// from the rate limit headers of the provider's answers.
export type Usage = NonNullable<Credential["usage"]>

export function usageOf(c: Credential): Usage | undefined {
  return c.usage?.five || c.usage?.week ? c.usage : undefined
}

// windowNote says when a window resets, and whether it is used up.
export function windowNote(w: CredentialWindow): string | undefined {
  const reset = w.resets ? `resets ${resetsAt(w.resets)}` : undefined
  return w.full ? ["used up", reset].filter(Boolean).join(" · ") : reset
}

// A usage window as a fraction used and, while it runs, its reset in
// seconds since the epoch. Full means requests are refused until then.
export interface UsageWindow { utilization?: number; resetsAt?: number; status?: string; full?: boolean }

// currentWindow reads a window from the agent's own report. It drops what
// was used in a window that has since reset, since the figures only change
// with the next request, and counts a window the provider closed as used up.
export function currentWindow(x?: UsageWindow, refused = false): UsageWindow | undefined {
  if (!x && !refused) return undefined
  if (x?.resetsAt && x.resetsAt * 1000 <= Date.now()) return { utilization: 0 }
  if (refused || x?.status === "rejected") return { ...x, utilization: Math.max(1, x?.utilization ?? 0), full: true }
  return x
}

// useUsage is the subscription's use for the default credential, from the
// figures of every request. The agent's report is the fallback.
export function useUsage(catalog?: Catalog) {
  const { data: creds } = usePolled(api.credentials, 15000)
  const used = (creds?.credentials ?? []).map((c) => ({ c, u: usageOf(c) })).filter((x) => x.u)
  const main = used.find((x) => x.c.default) ?? used[0]
  const l = catalog?.limits
  const refused = (type: string) => l?.status === "rejected" && l.rateLimitType === type
  const win = (x: CredentialWindow): UsageWindow => ({ utilization: x.used / 100, resetsAt: x.resets, full: x.full })
  return {
    used,
    five: main?.u?.five ? win(main.u.five) : currentWindow(l?.unifiedWindows?.five_hour, refused("five_hour")),
    week: main?.u?.week ? win(main.u.week) : currentWindow(l?.unifiedWindows?.seven_day, refused("seven_day")),
  }
}

function status(c: Credential, kinds: CredentialKindInfo[]): string {
  const kind = kinds.find((k) => k.kind === c.kind)?.label ?? c.kind
  const parts = [kind, `ends in …${c.hint}`]
  if (c.expiresAt) parts.push(`valid until about ${new Date(c.expiresAt).toLocaleDateString([], { dateStyle: "medium" })}`)
  return parts.join(" · ")
}

// shareTitle says what the server's share counts, and what its cost means.
function shareTitle(c: Credential): string {
  const what = c.kind === "claude-subscription"
    ? "Cost is what the tokens would cost with an API key; the subscription is paid flat."
    : "Cost is at the provider's list prices."
  return `Counted from the provider's answers to this server's runs. Use of the account elsewhere is not in it. ${what}`
}

function health(c: Credential): { text: string; bad: boolean } {
  const lastBad = c.lastErrorAt && (!c.lastUsed || c.lastErrorAt >= c.lastUsed) && (c.lastStatus ?? 0) >= 400
  if (lastBad) return { text: `Refused ${ago(c.lastErrorAt)}: ${c.lastError}`, bad: true }
  if (c.check && !c.check.ok && (!c.lastUsed || c.check.at > c.lastUsed)) return { text: `Check failed: ${c.check.message}`, bad: true }
  if (c.lastUsed) return { text: `Last used ${ago(c.lastUsed)} · ${c.requests.toLocaleString()} requests`, bad: false }
  if (c.check?.ok) return { text: `Checked ${ago(c.check.at)}, not used yet`, bad: false }
  return { text: "Not used yet", bad: false }
}

// CredentialsPage lists what agents may use. Secrets go in once and never
// come back out; the page shows metadata and use only.
export function CredentialsPage() {
  const { data, refresh } = usePolled(api.credentials, 5000)
  const { data: runs } = useRuns()
  const [adding, setAdding] = useState(false)
  const [renaming, setRenaming] = useState<Credential>()
  const [owning, setOwning] = useState<Credential>()
  const [removing, setRemoving] = useState<Credential>()
  const [checking, setChecking] = useState<string>()
  const kinds = data?.kinds ?? []
  const list = data?.credentials ?? []
  const usedBy = (c: Credential) => (runs ?? []).filter((r) => r.credential === c.id && r.state !== "expired").length

  const check = (c: Credential) => {
    setChecking(c.id)
    api.checkCredential(c.id).then(
      (r) => { refresh(); r.check?.ok ? toast.success(`${r.name}: the provider accepts it`) : toast.error(`${r.name}: ${r.check?.message}`) },
      (e) => toast.error(e.message),
    ).finally(() => setChecking(undefined))
  }
  const makeDefault = (c: Credential) =>
    api.updateCredential(c.id, { default: true }).then(() => { refresh(); toast.success(`New runs use ${c.name}`) }, (e) => toast.error(e.message))

  return (
    <Page>
      <PageHeader
        back={<BackToSettings />}
        title="Credentials"
        sub="Agents borrow these through the server. A sandbox only ever holds a placeholder; the server puts in the secret as a request leaves."
        action={<Button size="lg" onClick={() => setAdding(true)}>Connect credential</Button>}
      />
      {data && list.length === 0 && (
        <ListCard>
          <Empty title="No credential yet">
            Runs cannot start until one is connected. A Claude subscription token from claude setup-token works, so does an Anthropic API key.
          </Empty>
        </ListCard>
      )}
      {list.length > 0 && (
        <ListCard>
          {list.map((c) => {
            const u = usageOf(c)
            const h = health(c)
            const n = usedBy(c)
            return (
              <div key={c.id} className="flex min-h-(--row-h) flex-wrap items-center gap-x-5 gap-y-2 py-3 pr-2 pl-4">
                <span className="flex min-w-60 flex-1 flex-col gap-0.5">
                  <span className="truncate font-medium">
                    {c.name}
                    {c.default && <span className="font-normal text-muted-foreground"> · default for new runs</span>}
                    {kinds.find((k) => k.kind === c.kind)?.personal && (
                      <span className="font-normal text-muted-foreground"> · {c.ownerName ? `${c.ownerName}'s` : "given to nobody"}</span>
                    )}
                  </span>
                  <span className="truncate text-muted-foreground text-sm">{status(c, kinds)}</span>
                  <span className={h.bad ? "text-sm font-medium" : "truncate text-muted-foreground text-sm"}>
                    {h.text}{n > 0 && !h.bad ? ` · ${n} ${n === 1 ? "run" : "runs"} use it` : ""}
                  </span>
                  {c.factory && (
                    <span className="truncate text-muted-foreground text-sm tnum" title={shareTitle(c)}>
                      Through this server: {spendLine(c.factory.five)} in 5 hours, {spendLine(c.factory.week)} in 7 days
                    </span>
                  )}
                </span>
                {u?.five && <LabeledMeter className="w-36" label="5 hours" value={u.five.used} note={windowNote(u.five)} />}
                {u?.week && <LabeledMeter className="w-36" label="This week" value={u.week.used} note={windowNote(u.week)} />}
                {!u && c.kind === "claude-subscription" && (
                  <span className="w-76 text-muted-foreground text-sm">Use of the 5-hour and weekly windows shows here with the first request an agent makes.</span>
                )}
                <DropdownMenu>
                  <DropdownMenuTrigger asChild>
                    <Button variant="ghost" size="icon" aria-label={`Actions for ${c.name}`}><DotsThreeIcon weight="bold" /></Button>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="end" className="w-52">
                    <DropdownMenuItem disabled={checking === c.id} onSelect={() => check(c)}>Check now</DropdownMenuItem>
                    {!c.default && <DropdownMenuItem onSelect={() => makeDefault(c)}>Use for new runs</DropdownMenuItem>}
                    <DropdownMenuItem onSelect={() => setRenaming(c)}>Rename</DropdownMenuItem>
                    {kinds.find((k) => k.kind === c.kind)?.personal && <DropdownMenuItem onSelect={() => setOwning(c)}>Belongs to…</DropdownMenuItem>}
                    <DropdownMenuSeparator />
                    <DropdownMenuItem onSelect={() => setRemoving(c)}>Disconnect</DropdownMenuItem>
                  </DropdownMenuContent>
                </DropdownMenu>
              </div>
            )
          })}
        </ListCard>
      )}
      <p className="px-1 text-muted-foreground text-sm">
        Use and limits come from the provider's answers, so they are as fresh as the last request and update here as agents work. The 5-hour and weekly windows belong to the subscription, not to this server.
      </p>
      <Connect open={adding} onOpenChange={setAdding} kinds={kinds} first={list.length === 0} onDone={refresh} />
      <Rename credential={renaming} onClose={() => setRenaming(undefined)} onDone={refresh} />
      <Owner key={owning?.id} credential={owning} onClose={() => setOwning(undefined)} onDone={refresh} />
      <AlertDialog open={!!removing} onOpenChange={(o) => !o && setRemoving(undefined)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Disconnect {removing?.name}?</AlertDialogTitle>
            <AlertDialogDescription>
              The server forgets the secret. Runs that used it switch to the default credential with their next request, or stop working if there is none.
              {removing?.kind === "claude-subscription" && " The token itself stays valid at Anthropic until you revoke it there."}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Keep it</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              onClick={() => removing && api.removeCredential(removing.id).then(() => { refresh(); toast.success("Disconnected") }, (e) => toast.error(e.message))}
            >
              Disconnect
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Page>
  )
}

function Connect({ open, onOpenChange, kinds, first, onDone }: {
  open: boolean
  onOpenChange: (o: boolean) => void
  kinds: CredentialKindInfo[]
  first: boolean
  onDone: () => void
}) {
  const [kind, setKind] = useState<CredentialKind>("claude-subscription")
  const [name, setName] = useState("")
  const [secret, setSecret] = useState("")
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    if (!open) {
      setSecret("")
      setName("")
    }
  }, [open])
  const info = kinds.find((k) => k.kind === kind)
  const submit = () => {
    setBusy(true)
    api.addCredential({ name, kind, secret }).then(
      (c) => {
        onOpenChange(false)
        onDone()
        if (c.check && !c.check.ok) toast.error(`Stored, but the provider refuses it: ${c.check.message}`)
        else toast.success(first ? "Connected. Runs can start now." : "Connected. The provider accepts it.")
      },
      (e) => toast.error(e.message),
    ).finally(() => setBusy(false))
  }
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>Connect a credential</DialogTitle>
          <DialogDescription>It is stored encrypted on this server and never shown again.</DialogDescription>
        </DialogHeader>
        <form className="flex flex-col gap-4" onSubmit={(e) => { e.preventDefault(); submit() }}>
          <Segmented label="Kind" value={kind} onChange={setKind} options={kinds.map((k) => ({ value: k.kind, label: k.label }))} className="self-start" />
          {info && <Steps info={info} />}
          <label className="flex flex-col gap-1.5 text-sm">
            <span className="font-medium">Name</span>
            <Input value={name} onChange={(e) => setName(e.target.value)} placeholder={info?.label} />
          </label>
          <label className="flex flex-col gap-1.5 text-sm">
            <span className="font-medium">{kind === "claude-subscription" ? "Token" : "Key"}</span>
            <Input
              type="password"
              autoComplete="off"
              spellCheck={false}
              className="mono"
              value={secret}
              onChange={(e) => setSecret(e.target.value)}
              placeholder={info ? `${info.prefix}…` : ""}
            />
          </label>
          <div className="flex justify-end gap-2">
            <Button type="button" variant="ghost" onClick={() => onOpenChange(false)}>Cancel</Button>
            <Button type="submit" size="lg" disabled={busy || !secret.trim()}>{busy ? "Checking" : "Connect"}</Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}

// Steps says how to get a secret of a kind. Text in backticks is something
// to type and is set as code.
function Steps({ info }: { info: CredentialKindInfo }) {
  if (!info.steps?.length) return <p className="text-muted-foreground text-sm">{info.help}</p>
  return (
    <ol className="flex list-decimal flex-col gap-1.5 pl-5 text-muted-foreground text-sm marker:text-muted-foreground">
      {info.steps.map((step) => (
        <li key={step} className="pl-1">
          {step.split("`").map((part, i) => (i % 2 ? <code key={i} className="rounded-[6px] bg-muted px-1.25 py-0.5 text-[0.86em] text-foreground">{part}</code> : part))}
        </li>
      ))}
    </ol>
  )
}

function Rename({ credential, onClose, onDone }: { credential?: Credential; onClose: () => void; onDone: () => void }) {
  const [name, setName] = useState("")
  useEffect(() => setName(credential?.name ?? ""), [credential])
  const save = () =>
    credential && api.updateCredential(credential.id, { name }).then(() => { onClose(); onDone() }, (e) => toast.error(e.message))
  return (
    <Dialog open={!!credential} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Rename</DialogTitle>
        </DialogHeader>
        <form className="flex flex-col gap-4" onSubmit={(e) => { e.preventDefault(); save() }}>
          <Input value={name} onChange={(e) => setName(e.target.value)} autoFocus />
          <div className="flex justify-end gap-2">
            <Button type="button" variant="ghost" onClick={onClose}>Cancel</Button>
            <Button type="submit" disabled={!name.trim()}>Save</Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}

// Owner gives a subscription to the person it belongs to. Only their runs
// may use it then.
function Owner({ credential, onClose, onDone }: { credential?: Credential; onClose: () => void; onDone: () => void }) {
  const [people, setPeople] = useState<UserView[]>()
  const [owner, setOwner] = useState(credential?.owner ?? "")
  useEffect(() => {
    if (credential) api.users().then((d) => setPeople(d.users), (e) => toast.error(e.message))
  }, [credential])
  const save = () =>
    credential &&
    api.updateCredential(credential.id, { owner }).then(() => { onClose(); onDone() }, (e) => toast.error(e.message))
  return (
    <Dialog open={!!credential} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Whose subscription is {credential?.name}?</DialogTitle>
        </DialogHeader>
        <p className="text-muted-foreground text-sm">
          A subscription belongs to one person. Only runs they start may use it, and others cannot switch to it. Given to nobody, any run may use it.
        </p>
        <Select value={owner || "nobody"} onValueChange={(v) => setOwner(v === "nobody" ? "" : v)}>
          <SelectTrigger className="w-full"><SelectValue /></SelectTrigger>
          <SelectContent>
            <SelectItem value="nobody">Nobody</SelectItem>
            {(people ?? []).map((p) => <SelectItem key={p.id} value={p.id}>{p.name}</SelectItem>)}
          </SelectContent>
        </Select>
        <div className="flex justify-end gap-2">
          <Button type="button" variant="ghost" onClick={onClose}>Cancel</Button>
          <Button onClick={save} disabled={!people}>Save</Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}

// Until says when a credential ends, for the run view.
export function credentialLine(c?: Credential): string {
  if (!c) return "–"
  return c.expiresAt ? `${c.name}, valid ${until(c.expiresAt)}` : c.name
}
