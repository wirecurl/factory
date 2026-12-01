import { useMemo, useState, type ReactNode } from "react"
import { toast } from "sonner"
import { Link, useLocation } from "wouter"

import { useHosts } from "@/hooks/use-hosts"
import { columns } from "@/hooks/use-layout"
import { useOwner, usePolled, useRuns, useRunView } from "@/hooks/use-run"
import { api, type Catalog, type Run } from "@/lib/api"
import { healthy, hostLoad, plural } from "@/lib/hosts"
import { agentName, bucket, viewState } from "@/lib/states"
import { cn } from "@/lib/utils"

import { Count, Meter, MiniMeter, SectionLabel } from "./bits"
import { choiceLabel, Composer, selectOptions } from "./composer"
import { useCredentialChoice } from "./credential-switch"
import { age, resetsAt, runTitle } from "./format"
import { useUsage } from "./credentials-page"
import { withConfig } from "./profiles-page"
import { StateGlyph } from "./glyph"
import { GettingStarted } from "./getting-started"
import { RepoPicker, useRepoChoice } from "./repo-picker"
import { openRequest, RequestCard } from "./requests"
import { useConfigChoices } from "./run-page"

function NewRun({ catalog }: { catalog?: Catalog }) {
  const { data: creds } = usePolled(api.credentials, 30000)
  const [, navigate] = useLocation()
  const [owner] = useOwner()
  const { data: profileData } = usePolled(api.profiles, 30000)
  const workers = (profileData?.profiles ?? []).filter((p) => p.role === "worker")
  const advisors = (profileData?.profiles ?? []).filter((p) => p.role === "advisor")
  const [picked, setPicked] = useState<string>()
  // The advisor follows its setting until it is picked here.
  const [advisorPick, setAdvisorPick] = useState<string>()
  const advisorDefault = profileData?.roles.advisor?.on ? (advisors.find((p) => p.default)?.id ?? "off") : "off"
  const advisor = advisorPick ?? advisorDefault
  const advisorProfile = advisors.find((p) => p.id === advisor)
  const current = workers.find((p) => p.id === picked) ?? workers.find((p) => p.default)
  // The credential follows the profile until it is picked here.
  const cred = useCredentialChoice(owner, current?.credential)
  // The run starts with the profile's choices; what is picked here goes on top.
  const base = useMemo(() => withConfig(catalog?.options ?? [], current?.config), [catalog?.options, current?.id, current?.updated])
  const config = useConfigChoices(base, undefined)
  const { snapshot } = useHosts()
  const hosts = (snapshot?.hosts ?? []).filter((h) => !h.removed)
  const [host, setHost] = useState("auto")
  const [repo, setRepo] = useRepoChoice()
  const model = selectOptions(config.options).find((o) => o.category === "model")
  const profile = [
    current?.name ?? agentName(catalog?.agent.name),
    model && choiceLabel(model),
    cred.name,
    advisorProfile && `with ${advisorProfile.name}`,
  ].filter(Boolean).join(" · ")
  // What is shown is what the run gets: the host's last values, or what was
  // picked here. A new session would otherwise start with the agent's
  // defaults.
  const chosen = () => Object.fromEntries(config.options.map((o) => [o.id, o.currentValue]))
  return (
    <section aria-label="New run" className="mt-7">
      <Composer
        variant="home"
        autoFocus
        options={config.options}
        commands={catalog?.commands ?? []}
        profile={profile}
        placeholder={owner ? "Describe a task. Paste screenshots if they help." : "Tell us your name first, at the bottom left"}
        disabled={!owner}
        extra={<RepoPicker value={repo} onChange={setRepo} disabled={!owner} />}
        groupsFirst={(workers.length > 1 ? [{
          id: "profile",
          label: "Profile",
          value: current?.id ?? "",
          onChange: (v: string) => { setPicked(v); config.reset() },
          choices: workers.map((p) => ({ value: p.id, name: p.name })),
        }] : []).concat(cred.group ?? [])}
        groups={[...(advisors.length > 0 ? [{
          id: "advisor",
          label: "Advisor",
          value: advisor,
          onChange: setAdvisorPick,
          choices: [{ value: "off", name: "None" }, ...advisors.map((p) => ({ value: p.id, name: p.name }))],
        }] : []), ...(hosts.length > 1 ? [{
          id: "host",
          label: "Machine",
          value: host,
          onChange: setHost,
          choices: [
            { value: "auto", name: "Any machine, the least busy" },
            ...hosts.map((h) => ({ value: h.id, name: h.connected ? h.name : `${h.name} · offline`, disabled: !h.connected })),
          ],
        }] : [])]}
        onSubmit={async (prompt, images) => {
          try {
            const run = await api.start({ prompt, images, owner, config: chosen(), profile: current?.id, credential: cred.picked,
              roles: advisors.length > 0 ? { advisor: advisor === "off" ? "" : advisor } : undefined, host: host === "auto" ? undefined : host,
              repo: repo.repo || undefined, base: repo.repo && repo.base ? repo.base : undefined })
            navigate(`/runs/${run.id}`)
          } catch (e: any) {
            toast.error(e.message)
            throw e
          }
        }}
        onConfig={config.set}
      />
      {creds && creds.credentials.length === 0 ? (
        <p className="mt-3 text-center font-medium text-xs">
          No credential is connected yet, so runs cannot start. <Link href="/settings/credentials" className="underline underline-offset-2">Connect one</Link>
        </p>
      ) : (
        <p className="mt-3 text-center text-muted-foreground text-xs">Every run works in its own sandbox on your machines.</p>
      )}
    </section>
  )
}

// WaitingCard follows a blocked run's events to show what it asks.
function WaitingCard({ run }: { run: Run }) {
  const { view } = useRunView(run.id)
  const [owner] = useOwner()
  const item = openRequest(view)
  if (!item) {
    return (
      <article className="flex flex-col gap-3 rounded-box bg-card p-4">
        <Link href={`/runs/${run.id}`} className="flex min-w-0 items-center gap-2 text-muted-foreground text-sm hover:text-foreground">
          <StateGlyph state="waiting" />
          <span className="truncate">{runTitle(run)} · {age(run.updated)}</span>
        </Link>
        <h3 className="font-semibold text-md">{view.lastSeq < 0 ? "Loading the question" : "Waits for your answer"}</h3>
      </article>
    )
  }
  return <RequestCard run={run.id} title={runTitle(run)} owner={owner} item={item} />
}

// Panel is one of the three answers to "is everything running": a figure
// with its unit, which leads to the page behind it, and a few lines under it.
// Nothing opens; what there is to see is there.
function Panel({ href, figure, unit, children }: { href: string; figure: ReactNode; unit: string; children: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col gap-2.5 rounded-box bg-card p-3.5">
      <Link href={href} className="group flex items-baseline gap-1.5 self-start text-muted-foreground text-sm">
        <span className="font-semibold text-foreground text-xl tracking-[-.01em] tnum">{figure}</span>
        <span className="underline-offset-3 group-hover:underline">{unit}</span>
      </Link>
      <div className="flex min-w-0 flex-col gap-1.5 text-sm">{children}</div>
    </div>
  )
}

const shownRows = 4

function RightNow({ runs, catalog }: { runs: Run[]; catalog?: Catalog }) {
  const { snapshot } = useHosts()
  const hosts = (snapshot?.hosts ?? []).filter((h) => !h.removed)
  const online = hosts.filter((h) => h.connected)
  const working = runs.filter((r) => bucket(r) === "working")
  const { five, week } = useUsage(catalog)
  const fivePct = Math.round((five?.utilization ?? 0) * 100)

  return (
    <section className="mt-10 flex flex-col gap-3">
      <SectionLabel>Right now</SectionLabel>
      <div className="grid grid-cols-[repeat(auto-fit,minmax(min(220px,100%),1fr))] gap-3">
        <Panel href="/runs" figure={working.length} unit={working.length === 1 ? "agent working" : "agents working"}>
          {working.length === 0 && (
            // Nothing works: the panel leads back to what was last worked on.
            runs.length === 0 ? <span className="text-muted-foreground">Nobody is working right now.</span> : (
              <>
                <span className="text-muted-foreground text-xs">Last worked on</span>
                {runs.slice(0, shownRows - 1).map((r) => (
                  <Link key={r.id} href={`/runs/${r.id}`} className="flex min-w-0 items-center gap-2 text-muted-foreground hover:text-foreground hover:underline hover:underline-offset-3">
                    <StateGlyph state={viewState(r)} size={14} />
                    <span className="min-w-0 flex-1 truncate">{runTitle(r)}</span>
                    <span className="shrink-0 text-xs tnum">{age(r.updated)}</span>
                  </Link>
                ))}
              </>
            )
          )}
          {working.slice(0, shownRows).map((r) => (
            <Link key={r.id} href={`/runs/${r.id}`} className="flex min-w-0 items-center gap-2 hover:underline hover:underline-offset-3">
              <StateGlyph state={viewState(r)} size={14} />
              <span className="min-w-0 flex-1 truncate">{runTitle(r)}</span>
              <span className="shrink-0 text-muted-foreground text-xs tnum">{age(r.updated)}</span>
            </Link>
          ))}
          {working.length > shownRows && <Link href="/runs" className="text-muted-foreground text-xs hover:text-foreground">and {working.length - shownRows} more</Link>}
        </Panel>

        <Panel href="/settings/hosts" figure={online.length} unit={online.length === 1 ? "machine online" : "machines online"}>
          {hosts.length === 0 && <span className="text-muted-foreground">No machines yet.</span>}
          {hosts.slice(0, shownRows).map((h) => {
            const load = hostLoad(h)
            const busiest = load ? Math.max(load.cpu, load.memory) : 0
            const well = healthy(h)
            return (
              <Link
                key={h.id}
                href={`/settings/hosts/${h.id}`}
                title={load && h.connected ? `CPU ${Math.round(load.cpu)}% · memory ${Math.round(load.memory)}% · disk ${Math.round(load.disk)}% · ${plural(h.info?.sandboxes ?? 0, "sandbox", "sandboxes")}` : undefined}
                className="flex min-w-0 items-center gap-2 hover:underline hover:underline-offset-3"
              >
                <span className={cn("w-20 shrink-0 truncate", !well && "font-medium")}>{h.name}</span>
                {h.connected && load ? (
                  <>
                    <MiniMeter value={busiest} className="min-w-0 flex-1" />
                    <span className="w-8 shrink-0 text-right text-muted-foreground text-xs tnum">{Math.round(busiest)}%</span>
                  </>
                ) : (
                  <span className="min-w-0 flex-1 truncate text-right text-xs">{h.connected ? "no figures yet" : "not connected"}</span>
                )}
              </Link>
            )
          })}
          {hosts.length > shownRows && <Link href="/settings/hosts" className="text-muted-foreground text-xs hover:text-foreground">and {hosts.length - shownRows} more</Link>}
        </Panel>

        {five && (
          <Panel href="/settings/credentials" figure={`${fivePct}%`} unit="of 5 hours">
            <Meter value={fivePct} />
            <span className="text-muted-foreground text-xs tnum">
              {[five.full && "Used up", five.resetsAt && `${five.full ? "resets" : "Resets"} ${resetsAt(five.resetsAt)}`].filter(Boolean).join(" · ") || "The window has not started"}
            </span>
            {week && (
              <span className="flex items-center gap-2">
                <span className="flex-1 text-muted-foreground">This week</span>
                <span className={cn("tnum", (week.utilization ?? 0) >= 0.9 && "font-medium")}>{Math.round((week.utilization ?? 0) * 100)}%</span>
              </span>
            )}
          </Panel>
        )}
      </div>
    </section>
  )
}

// Home answers three questions: what should happen, does anything need me,
// is everything running. Nothing else is here, and nothing of it hides
// behind a click.
export function Home({ catalog }: { catalog?: Catalog }) {
  const { data: runs } = useRuns()
  const all = (runs ?? []).slice().sort((a, b) => b.updated.localeCompare(a.updated))
  const waiting = all.filter((r) => bucket(r) === "needs-you")
  return (
    <div className="h-full overflow-y-auto">
      {/* The page sits in the middle of its area, a little above it, at any
          window height; when it is longer than the window it starts at the top. */}
      <div className={cn("mx-auto flex min-h-full w-full flex-col justify-center px-8 pt-12 pb-[max(4rem,14vh)]", columns.home)}>
        <h1 className="text-balance text-center font-semibold text-2xl tracking-[-.015em]">What should we work on?</h1>
        <NewRun catalog={catalog} />
        <GettingStarted hasRuns={all.length > 0} />
        {waiting.length > 0 && (
          <section className="mt-12 flex animate-enter flex-col gap-3">
            <div className="flex items-baseline gap-1.5 text-sm">
              <SectionLabel>Needs you</SectionLabel>
              <Count n={waiting.length} />
            </div>
            <div className="grid grid-cols-[repeat(auto-fit,minmax(min(300px,100%),1fr))] gap-3">
              {waiting.map((r) => <WaitingCard key={r.id} run={r} />)}
            </div>
          </section>
        )}
        <RightNow runs={all} catalog={catalog} />
      </div>
    </div>
  )
}
