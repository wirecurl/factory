import { useMemo, useState, type ReactNode } from "react"
import { toast } from "sonner"
import { Link, useLocation } from "wouter"
import { CaretDownIcon } from "@phosphor-icons/react"

import { useHosts } from "@/hooks/use-hosts"
import { columns, useLayout } from "@/hooks/use-layout"
import { useOwner, usePolled, useRuns, useRunView } from "@/hooks/use-run"
import { api, type Catalog, type HostView, type Run } from "@/lib/api"
import { activity, agentName, bucket, isolationLabel, viewState } from "@/lib/states"
import { cn } from "@/lib/utils"

import { Avatar, Count, LabeledMeter, ListCard, Row, RowText, SectionLabel } from "./bits"
import { choiceLabel, Composer, selectOptions } from "./composer"
import { age, resetsAt, runTitle } from "./format"
import { usageOf } from "./credentials-page"
import { withConfig } from "./profiles-page"
import { StateGlyph } from "./glyph"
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
  // The run starts with the profile's choices; what is picked here goes on top.
  const base = useMemo(() => withConfig(catalog?.options ?? [], current?.config), [catalog?.options, current?.id, current?.updated])
  const config = useConfigChoices(base, undefined)
  const { snapshot } = useHosts()
  const hosts = (snapshot?.hosts ?? []).filter((h) => !h.removed)
  const [host, setHost] = useState("auto")
  const model = selectOptions(config.options).find((o) => o.category === "model")
  const profile = [
    current?.name ?? agentName(catalog?.agent.name),
    model && choiceLabel(model),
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
        groupsFirst={workers.length > 1 ? [{
          id: "profile",
          label: "Profile",
          value: current?.id ?? "",
          onChange: (v) => { setPicked(v); config.reset() },
          choices: workers.map((p) => ({ value: p.id, name: p.name })),
        }] : []}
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
            const run = await api.start({ prompt, images, owner, config: chosen(), profile: current?.id,
              roles: advisors.length > 0 ? { advisor: advisor === "off" ? "" : advisor } : undefined, host: host === "auto" ? undefined : host })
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
      <article className="flex flex-col gap-3 rounded-lg border bg-card p-4 shadow-card">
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

function Tile({ label, figure, unit, line, open, onClick }: {
  label: string
  figure: ReactNode
  unit: string
  line: ReactNode
  open: boolean
  onClick: () => void
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-expanded={open}
      className={cn(
        "flex min-w-0 cursor-pointer flex-col gap-2.5 rounded-lg border bg-card p-4 text-left shadow-card transition-[background-color,box-shadow,transform] duration-(--duration-base) ease-(--ease-out-soft) hover:bg-muted active:scale-[.99]",
        open && "shadow-[0_0_0_1.5px_var(--foreground)]",
      )}
    >
      <span className="flex items-center justify-between">
        <span className="font-medium text-muted-foreground text-sm">{label}</span>
        <CaretDownIcon weight="bold" className={cn("size-3.5 text-muted-foreground transition-transform duration-(--duration-base)", open && "rotate-180")} />
      </span>
      <span className="flex items-baseline gap-2">
        <span className="font-semibold text-2xl tracking-[-.015em] tnum">{figure}</span>
        <span className="text-muted-foreground">{unit}</span>
      </span>
      <span className="flex min-w-0 items-center gap-2 text-muted-foreground text-sm">{line}</span>
    </button>
  )
}

function healthy(h: HostView) {
  return h.connected && h.conns.length >= 3 && h.sync.state === "live" && (h.info?.imageReady ?? true) && !h.info?.egress?.problem
}

function hostLoad(h: HostView) {
  const i = h.info
  if (!i) return undefined
  return {
    cpu: i.cpus > 0 ? (i.load1 / i.cpus) * 100 : 0,
    memory: i.memTotal > 0 ? ((i.memTotal - i.memFree) / i.memTotal) * 100 : 0,
    disk: i.diskTotal > 0 ? ((i.diskTotal - i.diskFree) / i.diskTotal) * 100 : 0,
  }
}

function plural(n: number, one: string, many = `${one}s`) {
  return `${n} ${n === 1 ? one : many}`
}

type Detail = "working" | "machines" | "usage"

function RightNow({ runs, catalog }: { runs: Run[]; catalog?: Catalog }) {
  const [open, setOpen] = useState<Detail>()
  const { snapshot } = useHosts()
  const hosts = (snapshot?.hosts ?? []).filter((h) => !h.removed)
  const online = hosts.filter((h) => h.connected)
  const sandboxes = hosts.reduce((n, h) => n + (h.info?.sandboxes ?? 0), 0)
  const sick = hosts.filter((h) => !healthy(h))
  const working = runs.filter((r) => bucket(r) === "working")
  const { data: creds } = usePolled(api.credentials, 15000)
  const used = (creds?.credentials ?? []).map((c) => ({ c, u: usageOf(c) })).filter((x) => x.u)
  const main = used.find((x) => x.c.default) ?? used[0]
  const w = catalog?.limits?.unifiedWindows
  // The credentials' own figures come from every request; the agent's
  // report is the fallback.
  const five = main?.u?.five
    ? { utilization: main.u.five.used / 100, resetsAt: main.u.five.resets }
    : w?.five_hour
  const week = main?.u?.week ? { utilization: main.u.week.used / 100, resetsAt: main.u.week.resets } : w?.seven_day
  const toggle = (d: Detail) => setOpen((o) => (o === d ? undefined : d))

  return (
    <section className="mt-10 flex flex-col gap-3">
      <SectionLabel>Right now</SectionLabel>
      <div className="grid grid-cols-[repeat(auto-fit,minmax(min(200px,100%),1fr))] gap-3">
        <Tile
          label="Working"
          figure={working.length}
          unit={working.length === 1 ? "agent" : "agents"}
          open={open === "working"}
          onClick={() => toggle("working")}
          line={working[0] ? (
            <>
              <StateGlyph state={viewState(working[0])} size={14} label={false} />
              <span className="truncate">{runTitle(working[0])}</span>
            </>
          ) : <span className="truncate">Nobody is working right now</span>}
        />
        <Tile
          label="Machines"
          figure={online.length}
          unit="online"
          open={open === "machines"}
          onClick={() => toggle("machines")}
          line={<span className="truncate">{sick.length === 0 ? "All healthy" : `${plural(sick.length, "needs", "need")} a look`} · {plural(sandboxes, "sandbox", "sandboxes")}</span>}
        />
        {five && (
          <Tile
            label="Usage"
            figure={`${Math.round((five.utilization ?? 0) * 100)}%`}
            unit="of 5 hours"
            open={open === "usage"}
            onClick={() => toggle("usage")}
            line={<span className="truncate">{[five.resetsAt && `Resets ${resetsAt(five.resetsAt)}`, week && `week at ${Math.round((week.utilization ?? 0) * 100)}%`].filter(Boolean).join(" · ")}</span>}
          />
        )}
      </div>

      {open === "working" && (
        <ListCard className="animate-enter">
          {working.length === 0 && <Row className="justify-center text-muted-foreground">No agent is working right now.</Row>}
          {working.map((r) => (
            <Row key={r.id} href={`/runs/${r.id}`}>
              <StateGlyph state={viewState(r)} size={18} />
              <RowText title={runTitle(r)} sub={activity(r)} />
              <span className="text-muted-foreground text-sm tnum">{age(r.created)}</span>
              <Avatar name={r.owner} />
            </Row>
          ))}
          <Link href="/runs" className="flex min-h-11 items-center justify-center text-muted-foreground text-sm hover:bg-muted">
            See all {plural(runs.length, "run")}
          </Link>
        </ListCard>
      )}

      {open === "machines" && (
        <ListCard className="animate-enter">
          {hosts.length === 0 && <Row className="justify-center text-muted-foreground">No machines yet.</Row>}
          {hosts.map((h) => {
            const load = hostLoad(h)
            const iso = isolationLabel(h.info?.runtime)
            return (
              <Row key={h.id} href={`/settings/hosts/${h.id}`} className="flex-wrap">
                <RowText
                  className="basis-35"
                  title={h.name}
                  sub={h.connected ? `${plural(h.info?.sandboxes ?? 0, "sandbox", "sandboxes")} · ${iso.name}` : "Not connected"}
                />
                {load && h.connected && (
                  <>
                    <LabeledMeter label="CPU" value={load.cpu} className="w-24" />
                    <LabeledMeter label="Memory" value={load.memory} className="w-24" />
                    <LabeledMeter label="Disk" value={load.disk} className="w-24" />
                  </>
                )}
              </Row>
            )
          })}
        </ListCard>
      )}

      {open === "usage" && (
        <ListCard className="animate-enter">
          {used.map(({ c, u }) => (
            <Row key={c.id} href="/settings/credentials" className="flex-wrap items-start py-3.5">
              <RowText className="basis-35" title={c.name} sub={c.kind === "claude-subscription" ? "Claude subscription" : "API key"} />
              {u?.five && <LabeledMeter className="w-42" label="5 hours" value={u.five.used} note={u.five.resets ? `resets ${resetsAt(u.five.resets)}` : undefined} />}
              {u?.week && <LabeledMeter className="w-42" label="This week" value={u.week.used} note={u.week.resets ? `resets ${resetsAt(u.week.resets)}` : undefined} />}
            </Row>
          ))}
          {used.length === 0 && <Row className="flex-wrap items-start py-3.5">
            <RowText className="basis-35" title={agentName(catalog?.agent.name)} sub="Subscription" />
            {five && (
              <LabeledMeter className="w-42" label="5 hours" value={(five.utilization ?? 0) * 100} note={five.resetsAt ? `resets ${resetsAt(five.resetsAt)}` : undefined} />
            )}
            {week && (
              <LabeledMeter className="w-42" label="This week" value={(week.utilization ?? 0) * 100} note={week.resetsAt ? `resets ${resetsAt(week.resetsAt)}` : undefined} />
            )}
          </Row>}
        </ListCard>
      )}
    </section>
  )
}

// Home answers three questions: what should happen, does anything need me,
// is everything running. Nothing else is here.
export function Home({ catalog }: { catalog?: Catalog }) {
  const { data: runs } = useRuns()
  const all = (runs ?? []).slice().sort((a, b) => b.updated.localeCompare(a.updated))
  const waiting = all.filter((r) => bucket(r) === "needs-you")
  const { layout } = useLayout()
  return (
    <div className="h-full overflow-y-auto">
      <div className={cn("mx-auto flex w-full flex-col px-8 pt-18 pb-16", columns.home[layout.width])}>
        <h1 className="text-balance text-center font-semibold text-2xl tracking-[-.015em]">What should we work on?</h1>
        <NewRun catalog={catalog} />
        {waiting.length > 0 && (
          <section className="mt-12 flex animate-enter flex-col gap-3">
            <div className="flex items-center gap-2">
              <SectionLabel>Waiting for you</SectionLabel>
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
