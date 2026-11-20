import { useState } from "react"
import { toast } from "sonner"
import { CopyIcon, KeyIcon, TrashIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { useAuth } from "@/hooks/use-auth"
import { usePolled } from "@/hooks/use-run"
import { api, type UserRole } from "@/lib/api"
import { createPasskey } from "@/lib/passkey"

import { Avatar, Empty, ListCard, Page, PageHeader, Row, RowText, SectionLabel } from "./bits"
import { ago, until } from "./format"
import { BackToSettings } from "./settings-page"

function copy(text: string, what: string) {
  navigator.clipboard.writeText(text).then(() => toast.success(`${what} copied.`), () => toast.error("Copying did not work; select it by hand."))
}

function Secret({ label, value, note }: { label: string; value: string; note: string }) {
  return (
    <div className="flex flex-col gap-2 rounded-lg border bg-card p-4 shadow-card">
      <span className="font-medium text-sm">{label}</span>
      <div className="flex gap-2">
        <Input readOnly value={value} className="mono flex-1 text-sm" onFocus={(e) => e.target.select()} aria-label={label} />
        <Button variant="secondary" onClick={() => copy(value, label)}><CopyIcon weight="bold" /> Copy</Button>
      </div>
      <p className="text-muted-foreground text-sm">{note}</p>
    </div>
  )
}

// AccountPage is the signed-in person's own: their passkeys, one per
// address and device, and their API keys for programs.
export function AccountPage() {
  const { user, signOut } = useAuth()
  const { data, refresh } = usePolled(api.me, 0)
  const [keyName, setKeyName] = useState("")
  const [secret, setSecret] = useState<string>()
  const addPasskey = async () => {
    try {
      const { flow, options } = await api.registerBegin({ kind: "add" })
      await api.registerFinish(flow, await createPasskey(options))
      toast.success("Passkey added.")
      refresh()
    } catch (e) {
      toast.error(e instanceof Error ? e.message : String(e))
    }
  }
  const newKey = () =>
    api.newKey(keyName).then((r) => { setSecret(r.secret); setKeyName(""); refresh() }, (e) => toast.error(e.message))
  const me = data?.user
  return (
    <Page>
      <PageHeader
        back={<BackToSettings />}
        title={user?.name ?? "Your account"}
        sub={user ? `${user.role === "admin" ? "Admin" : "Member"}. Runs you start and requests you answer carry this name.` : ""}
        action={<Button size="lg" variant="secondary" onClick={signOut}>Sign out</Button>}
      />
      <section className="flex flex-col gap-2.5">
        <div className="flex items-center gap-3 px-1">
          <SectionLabel className="flex-1">Passkeys</SectionLabel>
          <Button variant="ghost" onClick={addPasskey}><KeyIcon weight="bold" /> Add a passkey here</Button>
        </div>
        <p className="px-1 text-muted-foreground text-sm">
          A passkey works only at the address it was made for. To sign in both through the SSH tunnel and at the public domain, add one at each.
        </p>
        <ListCard>
          {(me?.passkeys ?? []).map((p) => (
            <Row key={p.id} className="flex-wrap">
              <RowText
                title={p.name}
                sub={`${p.rpId} · made ${ago(p.created)}${p.lastUsed ? ` · used ${ago(p.lastUsed)}` : ""}${p.synced ? " · synced" : ""}`}
              />
              <Button
                variant="ghost"
                size="icon"
                aria-label={`Remove ${p.name}`}
                disabled={(me?.passkeys.length ?? 0) < 2}
                onClick={() => api.removePasskey(p.id).then(refresh, (e) => toast.error(e.message))}
              >
                <TrashIcon weight="bold" />
              </Button>
            </Row>
          ))}
        </ListCard>
      </section>
      <section className="flex flex-col gap-2.5">
        <SectionLabel className="px-1">API keys</SectionLabel>
        <p className="px-1 text-muted-foreground text-sm">
          For scripts, CI and other programs, and for agents that use Factory as a tool (MCP). A key acts as you, with your rights. Send it as <span className="mono">Authorization: Bearer fx_…</span>.
        </p>
        {secret && <Secret label="New API key" value={secret} note="Shown this once. Keep it like a password; remove the key below if it gets out." />}
        <ListCard>
          {(data?.keys ?? []).map((k) => (
            <Row key={k.id} className="flex-wrap">
              <RowText title={k.name} sub={`…${k.hint} · made ${ago(k.created)}${k.lastUsed ? ` · used ${ago(k.lastUsed)}` : " · not used yet"}`} />
              <Button variant="ghost" size="icon" aria-label={`Remove ${k.name}`} onClick={() => api.removeKey(k.id).then(refresh, (e) => toast.error(e.message))}>
                <TrashIcon weight="bold" />
              </Button>
            </Row>
          ))}
          <form className="flex gap-2 px-4 py-2.5" onSubmit={(e) => { e.preventDefault(); newKey() }}>
            <Input value={keyName} onChange={(e) => setKeyName(e.target.value)} placeholder="What it is for, e.g. CI" aria-label="Name of the new key" className="flex-1" />
            <Button type="submit" variant="secondary" disabled={!keyName.trim()}>Make a key</Button>
          </form>
        </ListCard>
      </section>
    </Page>
  )
}

// PeoplePage is for admins: who may use Factory, with what rights, and
// invitations for new people.
export function PeoplePage() {
  const { user: me } = useAuth()
  const { data, refresh } = usePolled(api.users, 10000)
  const [name, setName] = useState("")
  const [role, setRole] = useState<UserRole>("member")
  const [link, setLink] = useState<string>()
  const invite = () =>
    api.newInvite(name, role).then((r) => { setLink(`${window.location.origin}/invite#${r.token}`); setName(""); refresh() }, (e) => toast.error(e.message))
  return (
    <Page>
      <PageHeader back={<BackToSettings />} title="People and access" sub="Who may use Factory. Members start runs and answer requests; admins also change the settings and invite people." />
      <ListCard>
        {(data?.users ?? []).map((u) => (
          <Row key={u.id} className="flex-wrap">
            <Avatar name={u.name} />
            <RowText title={u.name + (u.id === me?.id ? " (you)" : "")} sub={`${u.passkeys.length} passkey${u.passkeys.length === 1 ? "" : "s"}${u.lastSeen ? ` · seen ${ago(u.lastSeen)}` : ""}`} />
            <Select value={u.role} onValueChange={(v) => api.setUserRole(u.id, v as UserRole).then(refresh, (e) => toast.error(e.message))}>
              <SelectTrigger className="w-32"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value="member">Member</SelectItem>
                <SelectItem value="admin">Admin</SelectItem>
              </SelectContent>
            </Select>
            <Button variant="ghost" size="icon" aria-label={`Remove ${u.name}`} disabled={u.id === me?.id}
              onClick={() => api.removeUser(u.id).then(refresh, (e) => toast.error(e.message))}>
              <TrashIcon weight="bold" />
            </Button>
          </Row>
        ))}
      </ListCard>
      <section className="flex flex-col gap-2.5">
        <SectionLabel className="px-1">Invite someone</SectionLabel>
        <ListCard>
          <form className="flex flex-wrap gap-2 px-4 py-2.5" onSubmit={(e) => { e.preventDefault(); invite() }}>
            <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="Their name" aria-label="Their name" className="min-w-48 flex-1" />
            <Select value={role} onValueChange={(v) => setRole(v as UserRole)}>
              <SelectTrigger className="w-32"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value="member">Member</SelectItem>
                <SelectItem value="admin">Admin</SelectItem>
              </SelectContent>
            </Select>
            <Button type="submit" variant="secondary" disabled={!name.trim()}>Make a link</Button>
          </form>
        </ListCard>
        {link && <Secret label="Invitation link" value={link} note="Valid for 7 days and once. Send it to them yourself; whoever opens it first gets the account. It works at this address." />}
        {data && data.invites.length > 0 && (
          <ListCard>
            {data.invites.map((i) => (
              <Row key={i.hash} className="flex-wrap">
                <RowText title={i.name} sub={`${i.role} · by ${i.by} · expires ${until(i.expires)}`} />
                <Button variant="ghost" onClick={() => api.removeInvite(i.hash).then(refresh, (e) => toast.error(e.message))}>Revoke</Button>
              </Row>
            ))}
          </ListCard>
        )}
        {data && data.users.length === 1 && data.invites.length === 0 && !link && (
          <Empty title="Only you so far">Invite people with a link; they make their own passkey when they open it.</Empty>
        )}
      </section>
    </Page>
  )
}
