import { useState } from "react"
import { toast } from "sonner"

import { Button } from "@/components/ui/button"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { usePolled } from "@/hooks/use-run"
import { api, type Credential, type CredentialKindInfo, type Run } from "@/lib/api"
import { lendable, startCredential } from "@/lib/credentials"

import type { PickerGroup } from "./composer"
import { StateGlyph } from "./glyph"

// current is the credential the run uses: its own, or the default.
function current(creds: Credential[], run: Run): Credential | undefined {
  return creds.find((c) => c.id === run.credential) ?? creds.find((c) => c.default)
}

function label(c: Credential, kinds: CredentialKindInfo[]): string {
  const kind = kinds.find((k) => k.kind === c.kind)?.label ?? c.kind
  return `${c.name} · ${kind}`
}

// switchTo switches the run's credential and says what happens next.
function switchTo(run: Run, to: Credential, from: Credential | undefined, busy: boolean) {
  return api.update(run.id, { credential: to.id }).then((r) => {
    const restart = from && from.kind !== to.kind
    toast.success(
      restart
        ? busy
          ? `${to.name} takes over when the agent has finished, with a new sandbox`
          : `Switched to ${to.name}; the sandbox restarts for it`
        : `Switched to ${to.name}; it applies from the agent's next request`,
    )
    return r
  })
}

// useCredentialChoice offers the credentials a new run of owner may use, as
// a group of the composer's menu, when there is more than one. picked is
// what to send; without a pick the server chooses as startCredential does.
export function useCredentialChoice(owner: string, profileCredential?: string): { group?: PickerGroup; picked?: string; name?: string } {
  const { data } = usePolled(api.credentials, 30000)
  const [pick, setPick] = useState<string>()
  if (!data) return {}
  const choices = lendable(data.credentials, data.kinds, owner)
  const chosen = choices.find((c) => c.id === pick) ?? startCredential(choices, profileCredential)
  if (choices.length < 2 || !chosen) return {}
  return {
    group: {
      id: "credential",
      label: "Credential",
      value: chosen.id,
      onChange: setPick,
      choices: choices.map((c) => ({ value: c.id, name: label(c, data.kinds) })),
    },
    picked: choices.some((c) => c.id === pick) ? pick : undefined,
    name: chosen.name,
  }
}

// useRunCredential offers the credentials a run may switch to, as a group
// of its composer's menu, when there is more than one: one subscription's
// limit is reached, and the work goes on with another. Only a pick
// switches; nothing switches by itself.
export function useRunCredential(run: Run | undefined, busy: boolean, onChange: () => void): { group?: PickerGroup; name?: string } {
  const { data } = usePolled(api.credentials, 60000)
  if (!data || !run) return {}
  const choices = lendable(data.credentials, data.kinds, run.owner)
  const now = current(data.credentials, run)
  if (choices.length < 2 || !now) return {}
  return {
    group: {
      id: "credential",
      label: "Credential",
      value: now.id,
      onChange: (id) => {
        const to = choices.find((c) => c.id === id)
        if (to && to.id !== now.id) switchTo(run, to, now, busy).then(onChange, (e) => toast.error(e.message))
      },
      choices: choices.map((c) => ({ value: c.id, name: label(c, data.kinds) })),
    },
    name: now.name,
  }
}

// LimitDock offers to go on with another credential when the last turn
// stopped at the credential's limit. Nothing switches by itself.
export function LimitDock({ run, owner, message, prompt, onDone }: {
  run: Run
  owner: string
  message: string
  prompt: string
  onDone: () => void
}) {
  const { data } = usePolled(api.credentials, 60000)
  const [choice, setChoice] = useState<string>()
  const [busy, setBusy] = useState(false)
  if (!data) return null
  const now = current(data.credentials, run)
  const others = lendable(data.credentials, data.kinds, run.owner).filter((c) => c.id !== now?.id)
  const to = others.find((c) => c.id === choice) ?? others[0]

  const go = (retry: boolean) => {
    if (!to) return
    setBusy(true)
    switchTo(run, to, now, false)
      .then(() => (retry && prompt ? api.send(run.id, prompt, owner) : undefined))
      .then(onDone, (e) => toast.error(e.message))
      .finally(() => setBusy(false))
  }

  return (
    <div role="alert" className="animate-rise rounded-box bg-card">
      <div className="flex items-center gap-2 px-4.5 pt-4 text-sm">
        <StateGlyph state="waiting" size={14} label={false} />
        <span className="flex-1 font-medium">{now ? `${now.name} reached its limit` : "The credential reached its limit"}</span>
      </div>
      <div className="flex flex-col gap-3 px-4.5 pt-2.5 pb-4.5">
        <p className="text-muted-foreground text-sm">{message}</p>
        {to ? (
          <>
            <div className="flex flex-wrap items-center gap-2 text-sm">
              <span className="text-muted-foreground">Go on with</span>
              <Select value={to.id} onValueChange={setChoice}>
                <SelectTrigger size="sm" className="min-w-56"><SelectValue /></SelectTrigger>
                <SelectContent>
                  {others.map((c) => (
                    <SelectItem key={c.id} value={c.id}>{label(c, data.kinds)}</SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className="flex flex-wrap gap-1.5">
              {prompt && <Button onClick={() => go(true)} disabled={busy}>Switch and send again</Button>}
              <Button variant="secondary" onClick={() => go(false)} disabled={busy}>Switch only</Button>
            </div>
            {now && to.kind !== now.kind && (
              <p className="text-muted-foreground text-sm">The agent signs in differently with it, so the sandbox restarts; the conversation goes on.</p>
            )}
          </>
        ) : (
          <p className="text-sm">
            No other credential of yours is connected. Wait until the window resets, or connect an API key in Settings, Credentials.
          </p>
        )}
      </div>
    </div>
  )
}
