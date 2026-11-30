import { ArrowUpRightIcon, RefreshCwIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import { useAuth } from "@/hooks/use-auth"
import type { Update } from "@/hooks/use-update"
import { since } from "@/lib/since"

import { IconButton } from "./bits"

// UpdatePanel says which version runs, whether a newer one is out, and for
// admins updates to it. The hosts follow the server by themselves.
export function UpdatePanel({ update, compact = false }: { update: Update; compact?: boolean }) {
  const { user } = useAuth()
  const admin = user?.role === "admin"
  const { state, off, checking, following, check, start } = update
  if (off) return compact ? null : <p className="text-muted-foreground text-sm">This server does not look for new versions.</p>
  if (!state) return null
  const latest = state.latest
  const dev = state.channel === "dev"
  // the running version is of the channel followed
  const release = dev ? state.current.startsWith("dev-") : !!state.current.match(/^v\d+\.\d+\.\d+$/)
  const busy = following || state.updating === "loading" || state.updating === "restarting"

  let line: string
  if (state.updating === "loading") line = `Loading ${latest?.version ?? "the new version"}…`
  else if (state.updating === "restarting" || (following && state.updating !== "failed")) line = "Restarting, the page reloads by itself…"
  else if (!latest) line = state.error ?? "Not checked yet."
  else if (state.newer) line = dev ? `A newer development build is out, ${latest.version}.` : `${latest.version} is out.`
  else if (release) line = dev ? "This is the latest development build." : "This is the latest version."
  else line = `A development build. The latest release is ${latest.version}.`

  return (
    <div className="flex flex-col gap-2.5">
      <div className="flex items-start gap-2">
        <div className="flex min-w-0 flex-1 flex-col gap-0.5">
          <span className={state.newer || busy ? "font-medium" : "text-muted-foreground"}>{line}</span>
          <span className="text-muted-foreground text-xs">
            {latest && (
              <a href={latest.url} target="_blank" rel="noreferrer" className="inline-flex items-center gap-0.5 hover:text-foreground">
                {dev ? "The build on GitHub" : `What is new in ${latest.version}`}
                <ArrowUpRightIcon className="size-3" />
              </a>
            )}
            {latest && state.checked && " · "}
            {state.checked && `checked ${since(state.checked) === "just now" ? "just now" : `${since(state.checked)} ago`}`}
            {latest && state.error && ` · last check failed: ${state.error}`}
            {state.auto && !state.manual && " · updates by itself between turns"}
          </span>
        </div>
        {admin && !busy && (
          <IconButton label="Look for a new version" onClick={check} disabled={checking}>
            <RefreshCwIcon className={checking ? "animate-spin" : undefined} />
          </IconButton>
        )}
      </div>
      {state.updating === "failed" && <p className="text-sm">The update failed: {state.updateError}</p>}
      {admin && latest && (state.newer || !release) && !busy && (
        state.manual ? (
          <p className="text-muted-foreground text-sm">{state.manual}</p>
        ) : (
          <div className="flex flex-col gap-1.5">
            <Button size={compact ? "default" : "lg"} className="self-start" onClick={start}>
              {state.updating === "failed" ? "Try again" : release ? `Update to ${latest.version}` : `Switch to ${latest.version}`}
            </Button>
            <span className="text-muted-foreground text-xs">
              The server restarts; sandboxes on its own machine stop and their runs go on with the next message. Other machines follow once their sandboxes are between turns.
            </span>
          </div>
        )
      )}
    </div>
  )
}
