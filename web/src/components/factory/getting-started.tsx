import { useState, type ReactNode } from "react"
import { Link } from "wouter"
import { CircleAlertIcon, CircleCheckIcon, CircleIcon, LoaderCircleIcon, XIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import { useAuth } from "@/hooks/use-auth"
import { usePolled } from "@/hooks/use-run"
import { api } from "@/lib/api"
import { cn } from "@/lib/utils"

type StepState = "done" | "todo" | "busy" | "problem"

interface Step {
  title: string
  sub: ReactNode
  state: StepState
  href: string
  action?: string
  optional?: boolean
}

const icons: Record<StepState, typeof CircleCheckIcon> = {
  done: CircleCheckIcon,
  todo: CircleIcon,
  busy: LoaderCircleIcon,
  problem: CircleAlertIcon,
}

const dismissed = "factory.getting-started.hidden"

// GettingStarted guides a new server's admin through what it needs before
// the first run, and what makes it better. It goes away once the needed
// steps are done and the admin hides it.
export function GettingStarted({ hasRuns }: { hasRuns: boolean }) {
  const { user } = useAuth()
  const admin = user?.role === "admin"
  const [hidden, setHidden] = useState(() => localStorage.getItem(dismissed) === "1")
  const on = admin && !hidden
  const { data: creds } = usePolled(() => (on ? api.credentials() : Promise.resolve(undefined)), 15000, [on])
  const { data: images } = usePolled(() => (on ? api.images() : Promise.resolve(undefined)), 5000, [on])
  const { data: git } = usePolled(() => (on ? api.git() : Promise.resolve(undefined)), 30000, [on])
  const { data: domains } = usePolled(() => (on ? api.domains() : Promise.resolve(undefined)), 30000, [on])
  if (!on || !creds || !images || !git || !domains) return null

  const img = images.server
  const steps: Step[] = [
    {
      title: "Connect Claude",
      sub: "A subscription token from claude setup-token, or an API key. Agents borrow it; it never enters a sandbox.",
      state: creds.credentials.length > 0 ? "done" : "todo",
      href: "/settings/credentials",
      action: "Connect",
    },
    {
      title: "The sandbox image",
      sub: img.present
        ? "Ready. Hosts load it from this server by themselves."
        : img.build.running
          ? `Building, ${img.build.log.length} lines so far. This takes a few minutes the first time.`
          : img.build.error
            ? img.build.error
            : "Not built yet.",
      state: img.present ? "done" : img.build.running ? "busy" : img.build.error ? "problem" : "todo",
      href: "/settings/image",
      action: img.present ? undefined : img.build.running ? "Watch" : "Build",
    },
    {
      title: "Connect GitHub",
      sub: "So runs work in your repositories, on a branch of their own, and end in a pull request.",
      state: git.token ? "done" : "todo",
      href: "/settings/git",
      action: "Connect",
      optional: true,
    },
    {
      title: "A domain with HTTPS",
      sub: "To reach Factory without an SSH tunnel, and to share previews.",
      state: domains.web.https && domains.web.domain ? "done" : "todo",
      href: "/settings/domains",
      action: "Set up",
      optional: true,
    },
  ]
  // An interface on HTTPS cannot show previews on plain HTTP in its frame,
  // so they need a domain of their own with a wildcard certificate.
  if (domains.web.https && domains.web.domain && domains.previews.startsWith("http:")) {
    steps.push({
      title: "Previews with HTTPS",
      sub: "Previews are on plain HTTP now, so they open only in a new tab. A domain of their own and a DNS token give them HTTPS.",
      state: "todo",
      href: "/settings/domains",
      action: "Set up",
      optional: true,
    })
  }
  const needed = steps.filter((s) => !s.optional)
  const ready = needed.every((s) => s.state === "done")
  // Once everything is set up, or the server is in use and ready, there is
  // nothing to guide.
  if (steps.every((s) => s.state === "done") || (ready && hasRuns)) return null

  return (
    <section aria-label="Getting started" className="mt-10 flex animate-enter flex-col gap-3 rounded-box bg-card p-4">
      <div className="flex items-start gap-3">
        <div className="flex flex-1 flex-col gap-0.5">
          <h2 className="font-semibold text-md">{ready ? "Ready for the first run" : "Getting started"}</h2>
          <p className="text-muted-foreground text-sm">
            {ready ? "Describe a task above. These make Factory more useful:" : "A few things this server needs before agents can work."}
          </p>
        </div>
        {ready && (
          <Button variant="ghost" size="icon" aria-label="Hide" onClick={() => { localStorage.setItem(dismissed, "1"); setHidden(true) }}>
            <XIcon />
          </Button>
        )}
      </div>
      <ol className="flex flex-col">
        {steps.map((s) => {
          const Icon = icons[s.state]
          return (
            <li key={s.title} className="flex items-center gap-3 py-2.5">
              <Icon
                className={cn(
                  "size-5 shrink-0",
                  s.state === "done" ? "text-state-running" : s.state === "problem" ? "text-state-failed" : "text-muted-foreground",
                  s.state === "busy" && "animate-spin",
                )}
              />
              <div className="flex min-w-0 flex-1 flex-col">
                <span className={cn("font-medium text-sm", s.state === "done" && "text-muted-foreground line-through decoration-1")}>
                  {s.title}
                  {s.optional && s.state !== "done" && <span className="ml-1.5 font-normal text-muted-foreground text-xs">optional</span>}
                </span>
                {s.state !== "done" && <span className="text-muted-foreground text-xs">{s.sub}</span>}
              </div>
              {s.state !== "done" && s.action && (
                <Button asChild size="sm" variant={!s.optional && s.state === "todo" ? "default" : "secondary"}>
                  <Link href={s.href}>{s.action}</Link>
                </Button>
              )}
            </li>
          )
        })}
      </ol>
    </section>
  )
}
