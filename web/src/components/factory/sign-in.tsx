import { useEffect, useState } from "react"
import { KeyIcon } from "@phosphor-icons/react"

import iconDark from "@design/logo/app-icon-dark.svg?url"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { useAuth } from "@/hooks/use-auth"
import { api } from "@/lib/api"
import { createPasskey, getPasskey, passkeysAvailable } from "@/lib/passkey"

// The token of a setup or invitation link sits after the #, so it is never
// sent to a server or kept in its logs.
function linkToken(): { kind: "setup" | "invite"; token: string } | undefined {
  const token = window.location.hash.slice(1)
  if (!token) return undefined
  if (window.location.pathname === "/setup") return { kind: "setup", token }
  if (window.location.pathname === "/invite") return { kind: "invite", token }
  return undefined
}

function Frame({ title, sub, children }: { title: string; sub: string; children: React.ReactNode }) {
  return (
    <div className="grid min-h-dvh place-items-center bg-sidebar px-4 text-foreground">
      <div className="flex w-full max-w-sm flex-col gap-5 rounded-xl border bg-background p-6 shadow-card">
        <img src={iconDark} alt="" className="size-9 rounded-lg" />
        <div className="flex flex-col gap-1.5">
          <h1 className="font-semibold text-lg">{title}</h1>
          <p className="text-muted-foreground text-sm">{sub}</p>
        </div>
        {children}
      </div>
    </div>
  )
}

// SignIn is all a visitor sees until they are signed in: sign in with a
// passkey, or make the first one with a setup or invitation link.
export function SignIn() {
  const { state, refresh } = useAuth()
  const [link] = useState(linkToken)
  const [name, setName] = useState("")
  const [invite, setInvite] = useState<{ name: string; role: string }>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()

  useEffect(() => {
    if (link?.kind === "invite") api.invite(link.token).then(setInvite, (e) => setError(e.message))
  }, [link])

  const done = async () => {
    window.history.replaceState(null, "", "/")
    await refresh()
  }
  const run = (f: () => Promise<void>) => async () => {
    setBusy(true)
    setError(undefined)
    try {
      await f()
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }
  const register = run(async () => {
    const { flow, options } = await api.registerBegin({ kind: link!.kind, token: link!.token, name: link!.kind === "setup" ? name : undefined })
    await api.registerFinish(flow, await createPasskey(options))
    await done()
  })
  const signIn = run(async () => {
    const { flow, options } = await api.loginBegin()
    await api.loginFinish(flow, await getPasskey(options))
    await done()
  })

  const problem = state?.passkeyProblem ?? (passkeysAvailable() ? undefined : "This browser cannot use passkeys here. Open Factory at its domain over HTTPS, or at localhost.")
  const errorLine = (problem || error) && <p className="text-sm text-state-failed">{problem ?? error}</p>

  if (link?.kind === "setup") {
    return (
      <Frame title="Set up your account" sub="Your name, then a passkey: the phone, laptop or password manager you sign in with. It belongs to this address; add one for every other address later.">
        <form className="flex flex-col gap-3" onSubmit={(e) => { e.preventDefault(); register() }}>
          <Input autoFocus value={name} onChange={(e) => setName(e.target.value)} placeholder="Your name" aria-label="Your name" />
          <Button type="submit" size="lg" disabled={busy || !name.trim() || !!problem}>
            <KeyIcon weight="bold" /> {busy ? "Waiting for the passkey…" : "Make a passkey"}
          </Button>
        </form>
        {errorLine}
      </Frame>
    )
  }
  if (link?.kind === "invite") {
    return (
      <Frame
        title={invite ? `Welcome, ${invite.name}` : "Invitation"}
        sub={invite ? `You are invited ${invite.role === "admin" ? "as an admin" : "to use Factory"}. Make a passkey to sign in with: on this device, your phone or your password manager.` : "Checking the invitation…"}
      >
        <Button size="lg" onClick={register} disabled={busy || !invite || !!problem}>
          <KeyIcon weight="bold" /> {busy ? "Waiting for the passkey…" : "Make a passkey"}
        </Button>
        {errorLine}
      </Frame>
    )
  }
  return (
    <Frame
      title="Sign in to Factory"
      sub={state?.needsSetup
        ? "Nobody has an account yet. The server printed a setup link when it started; \"factory auth link\" on the server makes a new one."
        : "With the passkey you made for this address."}
    >
      {!state?.needsSetup && (
        <Button size="lg" onClick={signIn} disabled={busy || !!problem} autoFocus>
          <KeyIcon weight="bold" /> {busy ? "Waiting for the passkey…" : "Sign in with a passkey"}
        </Button>
      )}
      {errorLine}
      {!state?.needsSetup && (
        <p className="text-muted-foreground text-xs">No passkey for this address? Ask an admin for an invitation, or run "factory auth link" on the server.</p>
      )}
    </Frame>
  )
}
