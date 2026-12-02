// Adding a machine: a one-time join command, made only when someone asks
// for one, shown until the machine has joined. The same flow sits in a box
// on the Machines page and in the dialog behind its "+".

import { useCallback, useEffect, useState } from "react"
import { toast } from "sonner"
import { CheckIcon, CopyIcon, PlusIcon, XIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { api, type HostView, type JoinToken } from "@/lib/api"
import { cn } from "@/lib/utils"

import { Box, BoxHead, IconButton } from "./bits"
import { countdown } from "./format"

type Made = { token: JoinToken; command: string; server: string }

// useJoin holds one join command: the name it is for, the command once it is
// made, and the machine once it has joined with it.
function useJoin(hosts: HostView[], onMade?: () => void) {
  const [name, setName] = useState("")
  const [made, setMade] = useState<Made>()
  const [busy, setBusy] = useState(false)
  const create = () => {
    setBusy(true)
    api.newToken(name.trim()).then(
      (m) => { setMade(m); onMade?.() },
      (e) => toast.error(e.message),
    ).finally(() => setBusy(false))
  }
  const reset = useCallback(() => {
    setMade(undefined)
    setName("")
  }, [])
  const joined = made && hosts.find((h) => Date.parse(h.created) >= Date.parse(made.token.created) && h.name === (made.token.name || h.name))
  return { name, setName, made, busy, create, reset, joined }
}

type Join = ReturnType<typeof useJoin>

// The button that moves the flow on is raised in a box and ink in a dialog,
// whose surface is already the raised one.
type Lift = "secondary" | "default"

function NameForm({ join, lift, autoFocus }: { join: Join; lift: Lift; autoFocus?: boolean }) {
  return (
    <form className="flex flex-wrap gap-2" onSubmit={(e) => { e.preventDefault(); join.create() }}>
      <Input
        aria-label="Name of the new machine"
        autoFocus={autoFocus}
        value={join.name}
        placeholder="Name, for example fsn1-04"
        className={cn("h-8 min-w-40 max-w-90 flex-1", lift === "default" && "bg-background")}
        onChange={(e) => join.setName(e.target.value)}
      />
      <Button type="submit" variant={lift} disabled={join.busy}>Create command</Button>
    </form>
  )
}

function copy(text: string, done: () => void) {
  navigator.clipboard.writeText(text).then(() => { done(); toast.success("Command copied") }, () => toast.error("Could not copy"))
}

// JoinCommand shows a command that was made: to copy, how long it works,
// and whether the machine has joined with it yet.
function JoinCommand({ join, lift, now }: { join: Join; lift: Lift; now: number }) {
  // The command that was copied last: a new one is not copied yet.
  const [copied, setCopied] = useState<string>()
  const made = join.made!
  const left = Date.parse(made.token.expires) - now
  const who = made.token.name || "the machine"
  return (
    <>
      <div className="mono overflow-x-auto whitespace-nowrap rounded-[10px] bg-background px-3 py-2.5 text-foreground" title={made.command}>
        {made.command}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <Button variant={lift} onClick={() => copy(made.command, () => setCopied(made.token.hash))}>
          {copied === made.token.hash ? <CheckIcon /> : <CopyIcon />}
          Copy command
        </Button>
        <Button variant="ghost" onClick={join.reset}>New token</Button>
        <span className="ml-auto text-[12.5px] text-dim tnum">
          {left > 0 ? `works once, for ${countdown(left)}` : "expired, make a new one"}
        </span>
      </div>
      <p className="text-[12.5px] text-dim text-pretty">
        The machine must reach <span className="mono">{made.server}</span>. It checks what it downloads, makes its own key and trusts
        this server only by the fingerprint in the command.
      </p>
      <p className="flex items-center gap-2 text-sm">
        {join.joined ? (
          <>
            <CheckIcon className="size-4" />
            <span><span className="font-medium">{join.joined.name}</span> joined{join.joined.connected ? " and is connected." : ". Waiting for its connection."}</span>
          </>
        ) : (
          <>
            <span aria-hidden className="size-2 shrink-0 animate-state-pulse rounded-full bg-foreground" />
            Waiting for {who} to join
          </>
        )}
      </p>
    </>
  )
}

// OpenJoins lists the join commands that still work, so a forgotten one
// can be revoked.
function OpenJoins({ tokens, now, except, onRevoked }: { tokens: JoinToken[]; now: number; except?: string; onRevoked: () => void }) {
  const open = tokens.filter((t) => !t.used && Date.parse(t.expires) > now && t.hash !== except)
  if (open.length === 0) return null
  return (
    <div className="flex flex-col gap-0.5 pt-1">
      <h3 className="pb-1 font-semibold">Open commands</h3>
      {open.map((t) => (
        <div key={t.hash} className="flex h-8 min-w-0 items-center gap-2.5">
          <span className="min-w-0 flex-1 truncate">{t.name || "Unnamed machine"}</span>
          <span className="shrink-0 text-[12.5px] text-dim tnum">expires in {countdown(Date.parse(t.expires) - now)}</span>
          <IconButton
            label="Revoke this command"
            size="icon-sm"
            className="-mr-1.5"
            onClick={() => api.revokeToken(t.hash).then(onRevoked, (e) => toast.error(e.message))}
          >
            <XIcon />
          </IconButton>
        </div>
      ))}
    </div>
  )
}

const what = "Run this on any Linux server with Docker. It installs Factory, joins with a one-time token and connects out to this server, so the machine needs no open port."

// AddMachineBox is the join flow in a box on the Machines page, with the
// commands that are still open beneath it.
export function AddMachineBox({ hosts, tokens, now, refreshTokens }: { hosts: HostView[]; tokens: JoinToken[]; now: number; refreshTokens: () => void }) {
  const join = useJoin(hosts, refreshTokens)
  return (
    <Box className="gap-3 p-4.5">
      <BoxHead icon={<PlusIcon />} title="Add a machine" note="one command, valid for an hour" />
      <p className="text-[13.5px] text-muted-foreground leading-normal text-pretty">{what}</p>
      {join.made ? <JoinCommand join={join} lift="secondary" now={now} /> : <NameForm join={join} lift="secondary" />}
      <OpenJoins tokens={tokens} now={now} except={join.made?.token.hash} onRevoked={refreshTokens} />
    </Box>
  )
}

// AddMachineDialog is the same flow behind the "+" of the page header.
export function AddMachineDialog({ open, onOpenChange, hosts, now, onMade }: {
  open: boolean
  onOpenChange: (o: boolean) => void
  hosts: HostView[]
  now: number
  onMade: () => void
}) {
  const join = useJoin(hosts, onMade)
  const { reset } = join
  useEffect(() => {
    if (!open) reset()
  }, [open, reset])
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>Add a machine</DialogTitle>
          <DialogDescription>{what}</DialogDescription>
        </DialogHeader>
        <div className="flex min-w-0 flex-col gap-3">
          {join.made ? <JoinCommand join={join} lift="default" now={now} /> : <NameForm join={join} lift="default" autoFocus />}
        </div>
      </DialogContent>
    </Dialog>
  )
}
