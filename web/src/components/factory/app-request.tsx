import { useState } from "react"
import { toast } from "sonner"
import { Link } from "wouter"

import { Button } from "@/components/ui/button"
import { api } from "@/lib/api"
import type { Item } from "@/lib/run-view"

import { clock } from "./format"

export type AppItem = Extract<Item, { kind: "app" }>

type Decision = "setup" | "here" | "never" | "ask"

// AppChoice asks what to do when the app is to start and the repository has
// no factory.yml: have a run of its own set it up (recommended, as every
// later run then starts the app by itself), have the agent start it in this
// run only, or stop asking for the repository. Without a repository only
// the second makes sense.
export function AppChoice({ run, repo, onDone }: { run: string; repo?: string; onDone?: () => void }) {
  const [busy, setBusy] = useState(false)
  const decide = (d: Decision) => {
    setBusy(true)
    api.decideApp(run, d).then(
      () => onDone?.(),
      (e: Error) => toast.error(e.message),
    ).finally(() => setBusy(false))
  }
  return (
    <div className="flex flex-col gap-2 rounded-box bg-card px-3.5 py-2.5 text-sm">
      <span className="font-semibold">Factory does not know how to start this app</span>
      <span className="text-muted-foreground">
        {repo ? (
          <>
            {repo} has no <span className="mono">factory.yml</span>, and the run knows no command that starts a server.
            Recommended: a run of its own finds out how the app is set up and started, adds the entry points and a
            factory.yml, checks them from a fresh start and opens a pull request. Once it is merged, every run starts the
            app by itself.
          </>
        ) : (
          <>The run knows no command that starts a server. The agent can find out how the app starts and start it.</>
        )}
      </span>
      <div className="flex flex-wrap gap-2">
        {repo && <Button size="sm" disabled={busy} onClick={() => decide("setup")}>Set it up in its own run</Button>}
        <Button size="sm" variant={repo ? "secondary" : "default"} disabled={busy} onClick={() => decide("here")}>
          Start it in this run only
        </Button>
        {repo && <Button size="sm" variant="ghost" disabled={busy} onClick={() => decide("never")}>Don't ask for this repository</Button>}
      </div>
    </div>
  )
}

// AppRequest is the question in the conversation, or once answered, one
// line that says what was decided.
export function AppRequest({ item, run }: { item: AppItem; run: string }) {
  const [busy, setBusy] = useState(false)
  if (!item.decision) return <AppChoice run={run} repo={item.repo} />
  const by = item.by ? ` · ${item.by}` : ""
  switch (item.decision) {
    case "setup":
      return (
        <p className="text-muted-foreground text-xs tnum">
          A run of its own sets the app up
          {item.run && (
            <>
              : <Link href={`/runs/${item.run}`} className="underline underline-offset-2">{item.run}</Link>
            </>
          )}
          {by} · {clock(item.time)}
        </p>
      )
    case "here":
      return <p className="text-muted-foreground text-xs tnum">Asked the agent to start the app in this run{by} · {clock(item.time)}</p>
    default:
      return (
        <p className="text-muted-foreground text-xs tnum">
          Runs of {item.repo ?? "this repository"} no longer ask how to start the app{by} ·{" "}
          <button
            type="button"
            disabled={busy}
            className="underline underline-offset-2 hover:text-foreground"
            onClick={() => {
              setBusy(true)
              api.decideApp(run, "ask").catch((e: Error) => toast.error(e.message)).finally(() => setBusy(false))
            }}
          >
            Ask again
          </button>
        </p>
      )
  }
}
