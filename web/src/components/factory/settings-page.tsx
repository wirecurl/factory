import { useEffect, useState } from "react"
import { toast } from "sonner"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { api, type GCAction, type Settings } from "@/lib/api"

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
        <h1 className="font-semibold text-lg">Host settings</h1>
        <p className="text-muted-foreground text-sm">Durations like 30s, 15m, 12h or 7d. Changes apply from the next time a value is needed.</p>
        {settings && fields.map((f) => (
          <div key={f.key} className="grid gap-1.5">
            <Label htmlFor={f.key}>{f.label}</Label>
            <Input id={f.key} className="max-w-48" value={draft[f.key] ?? settings[f.key]} onChange={(e) => setDraft((d) => ({ ...d, [f.key]: e.target.value }))} />
            <p className="text-muted-foreground text-xs">{f.help}</p>
          </div>
        ))}
        <Button onClick={save} disabled={Object.keys(draft).length === 0}>Save</Button>
      </section>
      <section className="space-y-4">
        <h2 className="font-semibold text-lg">Cleanup</h2>
        <p className="text-muted-foreground text-sm">
          Removes leftover sandboxes and volumes and expires runs whose work state is due. It also runs every minute on its own.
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
