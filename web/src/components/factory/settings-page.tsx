import { useEffect, useState } from "react"
import { toast } from "sonner"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { api, type GCAction, type ServerConfig, type ServerInfo, type Settings } from "@/lib/api"

function ServerSection() {
  const [data, setData] = useState<{ info: ServerInfo; config: ServerConfig }>()
  const [draft, setDraft] = useState<ServerConfig>()
  useEffect(() => {
    api.server().then((d) => { setData(d); setDraft(d.config) }, (e) => toast.error(e.message))
  }, [])
  if (!data || !draft) return null
  const { info } = data
  const changed = JSON.stringify(draft) !== JSON.stringify(data.config)
  const save = () =>
    api.saveServerConfig(draft).then((d) => { setData(d); setDraft(d.config); toast.success("Saved; applies at once") }, (e) => toast.error(e.message))
  const fixed: [string, string, string?][] = [
    ["Version", info.version],
    ["API and web interface", info.apiAddr, "Listen address. There is no sign-in yet, so it stays on localhost."],
    ["Link port", info.linkListen, "Where hosts connect."],
    ["Preview listener", info.previewAddr || "off", "Where previews are served. Off unless started with --preview-addr."],
    ["Authority fingerprint", info.caFingerprint, "Hosts trust this server by this fingerprint; it is part of every join command."],
    ["Binary checksum", info.binarySum, "Join commands check the downloaded program against it."],
    ["Data directory", info.dataDir],
  ]
  return (
    <section className="space-y-4">
      <div>
        <h2 className="font-semibold text-lg">Server and network</h2>
        <p className="text-muted-foreground text-sm">These apply at once, without a restart.</p>
      </div>
      <div className="grid gap-1.5">
        <Label htmlFor="linkPublic">Address hosts connect to</Label>
        <Input id="linkPublic" className="max-w-80 font-mono" value={draft.linkPublic} onChange={(e) => setDraft({ ...draft, linkPublic: e.target.value })} />
        <p className="text-muted-foreground text-xs">host:port, written into join commands. Use a name or address every new host can reach.</p>
      </div>
      <div className="grid gap-1.5">
        <Label htmlFor="previewDomain">Preview domain</Label>
        <Input id="previewDomain" className="max-w-80 font-mono" value={draft.previewDomain} placeholder="previews off"
          disabled={!info.previewAddr} onChange={(e) => setDraft({ ...draft, previewDomain: e.target.value })} />
        <p className="text-muted-foreground text-xs">
          Ports are published at &lt;port&gt;-&lt;key&gt;.this-domain. Use a domain of its own, not a subdomain of the one this
          interface runs on, and point a wildcard record at the server.
        </p>
      </div>
      <div className="grid gap-1.5">
        <Label>Preview scheme</Label>
        <Select value={draft.previewScheme} onValueChange={(v) => setDraft({ ...draft, previewScheme: v as "http" | "https" })} disabled={!info.previewAddr}>
          <SelectTrigger className="w-80"><SelectValue /></SelectTrigger>
          <SelectContent>
            <SelectItem value="http">http</SelectItem>
            <SelectItem value="https">https (a TLS proxy such as Caddy in front)</SelectItem>
          </SelectContent>
        </Select>
      </div>
      <Button onClick={save} disabled={!changed}>Save</Button>
      <div className="space-y-1 rounded-lg border p-3">
        <div className="mb-1 text-muted-foreground text-xs">Set when the service starts (command-line flags of factory serve)</div>
        {fixed.map(([label, value, help]) => (
          <div key={label} className="grid grid-cols-[12rem_1fr] gap-3 py-1 text-sm">
            <span className="text-muted-foreground">{label}</span>
            <span>
              <span className="break-all font-mono text-xs">{value}</span>
              {help && <span className="block text-muted-foreground text-xs">{help}</span>}
            </span>
          </div>
        ))}
      </div>
    </section>
  )
}

const fields: { key: keyof Settings; label: string; help: string }[] = [
  { key: "idleTimeout", label: "Stay awake after a turn", help: "How long a sandbox waits for the next message before it sleeps. 0s sleeps right away, never stays awake." },
  { key: "maxTurnRuntime", label: "Longest turn", help: "A turn that runs longer is stopped. Time spent waiting for an answer does not count." },
  { key: "maxLifetime", label: "Longest sandbox life", help: "A sandbox is replaced after this long, even when busy." },
  { key: "keep", label: "Keep work state", help: "How long a run's volumes stay after its last turn." },
]

export function SettingsPage() {
  const [settings, setSettings] = useState<Settings>()
  const [draft, setDraft] = useState<Partial<Settings>>({})
  const [actions, setActions] = useState<GCAction[]>()
  const [preview, setPreview] = useState(true)
  useEffect(() => {
    api.settings().then(setSettings, (e) => toast.error(e.message))
  }, [])
  const save = () =>
    api.saveSettings(draft).then((s) => { setSettings(s); setDraft({}); toast.success("Saved") }, (e) => toast.error(e.message))
  const gc = (dry: boolean) =>
    api.gc(dry).then((a) => { setActions(a); setPreview(dry) }, (e) => toast.error(e.message))

  return (
    <div className="mx-auto max-w-2xl space-y-10 p-6">
      <section className="space-y-4">
        <h1 className="font-semibold text-xl">Settings</h1>
        <h2 className="font-semibold text-lg">Sandboxes</h2>
        <p className="text-muted-foreground text-sm">
          For every host. Durations like 30s, 15m, 12h or 7d. Changes reach every connected host at once and apply from the next
          time a value is needed; a host that connects later gets them then.
        </p>
        {settings && fields.map((f) => (
          <div key={f.key} className="grid gap-1.5">
            <Label htmlFor={f.key}>{f.label}</Label>
            <Input id={f.key} className="max-w-48" value={draft[f.key] ?? settings[f.key]} onChange={(e) => setDraft((d) => ({ ...d, [f.key]: e.target.value }))} />
            <p className="text-muted-foreground text-xs">{f.help}</p>
          </div>
        ))}
        <Button onClick={save} disabled={Object.keys(draft).length === 0}>Save</Button>
      </section>
      <ServerSection />
      <section className="space-y-4">
        <h2 className="font-semibold text-lg">Cleanup</h2>
        <p className="text-muted-foreground text-sm">
          On every connected host: removes leftover sandboxes and volumes and expires runs whose work state is due. It also runs
          every minute on its own.
        </p>
        <div className="flex gap-2">
          <Button variant="outline" onClick={() => gc(true)}>Preview</Button>
          <Button onClick={() => gc(false)}>Clean up now</Button>
        </div>
        {actions && (
          actions.length === 0 ? (
            <p className="text-sm">Nothing to clean up.</p>
          ) : (
            <table className="w-full text-sm">
              <thead className="text-left text-muted-foreground text-xs">
                <tr><th className="py-1">{preview ? "Would" : "Did"}</th><th>What</th><th>Why</th></tr>
              </thead>
              <tbody>
                {actions.map((a, i) => (
                  <tr key={i} className="border-t align-top">
                    <td className="py-1.5 pr-3">{a.do}</td>
                    <td className="pr-3 font-mono text-xs">{a.kind} {a.name}</td>
                    <td>{a.reason}{a.error && <span className="block text-destructive">{a.error}</span>}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )
        )}
      </section>
    </div>
  )
}
