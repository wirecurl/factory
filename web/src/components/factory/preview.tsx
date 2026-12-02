import { useState } from "react"
import { toast } from "sonner"
import { ExternalLinkIcon, PencilIcon, RotateCwIcon } from "lucide-react"
import { Link } from "wouter"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Switch } from "@/components/ui/switch"
import { usePolled } from "@/hooks/use-run"
import { api, type Port, type Run, type Service } from "@/lib/api"
import { cn } from "@/lib/utils"

import { Empty, Segmented, Tag } from "./bits"
import { PreviewLogs } from "./preview-logs"

// Preview shows what servers in the sandbox serve, at the address anyone
// with the link can open. It also keeps how each server is started, so the
// preview works again after the sandbox slept.
export function Preview({ ports, awake, run, onChange }: { ports: Port[]; awake: boolean; run?: Run; onChange: () => void }) {
  const [chosen, setChosen] = useState<number>()
  const [reload, setReload] = useState(0)
  const [frame, setFrame] = useState<"desktop" | "phone">("desktop")
  const [waking, setWaking] = useState(false)
  // Logs shows what the servers print in place of the page.
  const [logs, setLogs] = useState(false)
  const current = ports.find((p) => p.port === chosen) ?? ports[0]
  const services = run?.services ?? []
  const expired = run?.state === "expired"

  const wake = () => {
    if (!run) return
    setWaking(true)
    api.wake(run.id, true).then(
      () => { toast.success(services.length ? "The sandbox is awake and its servers are starting" : "The sandbox is awake"); onChange() },
      (e) => toast.error(e.message),
    ).finally(() => setWaking(false))
  }

  if (!awake) {
    return (
      <div className="flex flex-col">
        <Empty title={expired ? "The work state is gone" : "The sandbox is asleep"}>
          {expired
            ? "The run's files were removed, so its servers cannot start again."
            : services.length
              ? "Its servers ended when it went to sleep. Waking it starts them again with the commands below."
              : "Its servers ended when it went to sleep. Wake it and start the server again, or ask the agent to."}
        </Empty>
        {run && !expired && (
          <div className="flex flex-col gap-3 px-3 pb-3">
            <div className="flex justify-center">
              <Button onClick={wake} disabled={waking}>{services.length ? "Wake and start servers" : "Wake"}</Button>
            </div>
            {services.length > 0 && <ServiceList run={run} services={services} onChange={onChange} />}
            <WakeOnVisit run={run} onChange={onChange} />
          </div>
        )}
      </div>
    )
  }
  if (!current) {
    return (
      <div className="flex flex-col">
        <Empty title="Nothing is listening yet">
          When a server in the sandbox listens on a port, it shows up here with an address of its own. Ask the agent, for
          example: “Start the dev server.”
        </Empty>
        {run && services.length > 0 && (
          <div className="flex flex-col gap-3 px-3 pb-3">
            <div className="flex justify-center">
              <Button variant="secondary" onClick={wake} disabled={waking}>Start servers</Button>
            </div>
            <ServiceList run={run} services={services} onChange={onChange} />
          </div>
        )}
        {run && <PreviewLogs run={run.id} quiet />}
      </div>
    )
  }
  const url = current.url
  const service = services.find((s) => s.port === current.port)
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex flex-wrap items-center gap-1.5 px-3 pb-2.5">
        {ports.map((p) => (
          <Tag key={p.port} selected={!logs && p.port === current.port} onClick={() => { setChosen(p.port); setLogs(false) }}>
            Port <span className="tnum">{p.port}</span>
            {!p.url && <span className="opacity-70">· sandbox only</span>}
          </Tag>
        ))}
        {run && <Tag selected={logs} onClick={() => setLogs(!logs)}>Logs</Tag>}
      </div>
      {logs && run ? (
        <PreviewLogs run={run.id} prefer={`port:${current.port}`} />
      ) : !url ? (
        <Empty title={`Port ${current.port} is open, but not published`}>
          This server does not publish ports. Start factory serve with --preview-addr and set a preview domain.
        </Empty>
      ) : (
        <>
          <div className="flex items-center gap-1.5 px-3 pb-2.5">
            <Button variant="ghost" size="icon" aria-label="Reload preview" onClick={() => setReload((n) => n + 1)}>
              <RotateCwIcon />
            </Button>
            <input
              readOnly
              value={url}
              aria-label="Address"
              onFocus={(e) => e.currentTarget.select()}
              className="mono h-8 min-w-0 flex-1 truncate rounded-md bg-muted px-3.5 text-muted-foreground outline-none"
            />
            <Segmented
              label="Frame"
              value={frame}
              onChange={setFrame}
              options={[
                { value: "desktop", label: "Desktop" },
                { value: "phone", label: "Phone" },
              ]}
            />
            <Button variant="ghost" size="icon" aria-label="Open in a new tab" asChild>
              <a href={url} target="_blank" rel="noreferrer">
                <ExternalLinkIcon />
              </a>
            </Button>
          </div>
          {run && (
            <div className="px-3 pb-2.5">
              <StartCommand run={run} port={current} service={service} services={services} onChange={onChange} />
            </div>
          )}
          {blocked(url) ? (
            <Empty title="The browser does not show plain HTTP inside this page">
              This page is served over HTTPS and the preview only over HTTP, so the browser blocks the frame. Open the
              preview in a new tab, or give previews a domain of their own with a DNS token in{" "}
              <Link href="/settings/domains" className="underline underline-offset-2">Domains</Link> so they get HTTPS too.
              <span className="mt-3 flex justify-center">
                <Button variant="secondary" asChild>
                  <a href={url} target="_blank" rel="noreferrer">
                    <ExternalLinkIcon />
                    Open in a new tab
                  </a>
                </Button>
              </span>
            </Empty>
          ) : (
            <div className="flex min-h-0 flex-1 justify-center px-3 pb-3">
              <iframe
                key={`${current.port}-${reload}`}
                src={url}
                title={`Preview of port ${current.port}`}
                className={cn("h-full min-h-140 rounded-sm bg-white", frame === "phone" ? "w-97.5 max-w-full" : "w-full")}
                sandbox="allow-scripts allow-same-origin allow-forms allow-popups allow-modals allow-downloads"
              />
            </div>
          )}
        </>
      )}
    </div>
  )
}

// blocked tells whether the browser refuses to frame url: a page served
// over HTTPS may not show plain HTTP content in a frame.
function blocked(url: string) {
  return window.location.protocol === "https:" && url.startsWith("http:")
}

// saveServices stores the run's services with one changed or removed.
function saveServices(run: Run, services: Service[], port: number, next: Service | undefined, onChange: () => void) {
  const rest = services.filter((s) => s.port !== port)
  return api.update(run.id, { services: next ? [...rest, next] : rest }).then(
    () => { onChange() },
    (e) => { toast.error(e.message); throw e },
  )
}

// StartCommand shows and edits how the server on one port starts again.
function StartCommand({ run, port, service, services, onChange }: {
  run: Run
  port: Port
  service?: Service
  services: Service[]
  onChange: () => void
}) {
  const [editing, setEditing] = useState(false)
  const [open, setOpen] = useState(false)
  if (editing) {
    return (
      <ServiceForm
        initial={service ?? { port: port.port, command: port.command ?? "", dir: port.dir }}
        onCancel={() => setEditing(false)}
        onSave={(next) => saveServices(run, services, port.port, next, onChange).then(() => setEditing(false))}
        onRemove={service ? () => saveServices(run, services, port.port, undefined, onChange).then(() => setEditing(false)) : undefined}
      />
    )
  }
  return (
    <div className="flex flex-col gap-2 rounded-box bg-card px-3.5 py-2.5 text-sm">
      <div className="flex items-center gap-2">
        <span className="min-w-0 flex-1">
          {service ? (
            <>
              <span className="text-muted-foreground">Starts again after sleep with </span>
              <span className="mono break-all">{service.command}</span>
              {service.dir && <span className="text-muted-foreground"> in <span className="mono">{service.dir}</span></span>}
              {service.detected && <span className="text-muted-foreground"> · seen when it started</span>}
            </>
          ) : port.docker ? (
            <span className="text-muted-foreground">The sandbox's Docker publishes this port; it comes back with the Compose services after sleep.</span>
          ) : (
            <span className="text-muted-foreground">Factory could not tell how this server was started. Set a command so it can start again after sleep.</span>
          )}
        </span>
        <Button variant="ghost" size="sm" onClick={() => setEditing(true)}>
          <PencilIcon />
          {service ? "Edit" : "Set command"}
        </Button>
        <Button variant="ghost" size="sm" aria-expanded={open} onClick={() => setOpen((o) => !o)}>After sleep</Button>
      </div>
      {open && <WakeOnVisit run={run} onChange={onChange} />}
    </div>
  )
}

// ServiceList shows every remembered service, for a sleeping sandbox.
function ServiceList({ run, services, onChange }: { run: Run; services: Service[]; onChange: () => void }) {
  const [editing, setEditing] = useState<number>()
  return (
    <ul className="flex flex-col gap-1.5">
      {services.map((s) =>
        editing === s.port ? (
          <li key={s.port}>
            <ServiceForm
              initial={s}
              onCancel={() => setEditing(undefined)}
              onSave={(next) => saveServices(run, services, s.port, next, onChange).then(() => setEditing(undefined))}
              onRemove={() => saveServices(run, services, s.port, undefined, onChange).then(() => setEditing(undefined))}
            />
          </li>
        ) : (
          <li key={s.port} className="flex items-center gap-2 rounded-box bg-card px-3.5 py-2 text-sm">
            <span className="shrink-0 text-muted-foreground">Port <span className="tnum">{s.port}</span></span>
            <span className="mono min-w-0 flex-1 truncate" title={s.dir ? `${s.command} (in ${s.dir})` : s.command}>{s.command}</span>
            <Button variant="ghost" size="sm" onClick={() => setEditing(s.port)}><PencilIcon />Edit</Button>
          </li>
        ),
      )}
    </ul>
  )
}

function ServiceForm({ initial, onSave, onCancel, onRemove }: {
  initial: Service
  onSave: (s: Service) => Promise<unknown>
  onCancel: () => void
  onRemove?: () => Promise<unknown>
}) {
  const [command, setCommand] = useState(initial.command)
  const [dir, setDir] = useState(initial.dir ?? "")
  const [busy, setBusy] = useState(false)
  const run = (p: () => Promise<unknown>) => {
    setBusy(true)
    p().catch(() => {}).finally(() => setBusy(false))
  }
  const save = () => command.trim() && run(() => onSave({ port: initial.port, command: command.trim(), dir: dir.trim() || undefined }))
  return (
    <div className="flex flex-col gap-2 rounded-box bg-card px-3.5 py-3 text-sm">
      <span className="font-medium">Start command for port <span className="tnum">{initial.port}</span></span>
      <Input
        autoFocus
        className="mono"
        placeholder="npm run dev"
        aria-label="Command"
        value={command}
        onChange={(e) => setCommand(e.target.value)}
        onKeyDown={(e) => e.key === "Enter" && save()}
      />
      <Input
        className="mono"
        placeholder="/work (the work directory)"
        aria-label="Directory"
        value={dir}
        onChange={(e) => setDir(e.target.value)}
        onKeyDown={(e) => e.key === "Enter" && save()}
      />
      <span className="text-muted-foreground">
        Runs in the background with the agent's environment. Put variables in front, for example <span className="mono">PORT=3000 npm start</span>.
      </span>
      <div className="flex flex-wrap gap-1.5">
        <Button size="sm" onClick={save} disabled={busy || !command.trim()}>Save</Button>
        <Button size="sm" variant="secondary" onClick={onCancel} disabled={busy}>Cancel</Button>
        <span className="flex-1" />
        {onRemove && <Button size="sm" variant="outline" onClick={() => run(onRemove)} disabled={busy}>Forget</Button>}
      </div>
    </div>
  )
}

// WakeOnVisit lets opening the preview wake the sleeping sandbox.
function WakeOnVisit({ run, onChange }: { run: Run; onChange: () => void }) {
  const { data: settings } = usePolled(api.settings, 60000)
  const hostDefault = settings?.wakeOnVisit ?? false
  const on = run.wakeOnVisit ?? hostDefault
  const set = (v: boolean | "default") => api.update(run.id, { wakeOnVisit: v }).then(onChange, (e) => toast.error(e.message))
  return (
    <div className="flex flex-col gap-1.5 rounded-box bg-card px-3.5 py-2.5 text-sm">
      <label className="flex items-center gap-3">
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="font-medium">Wake when someone opens the preview</span>
          <span className="text-muted-foreground">
            Anyone with the address wakes the sandbox and starts its servers, at most once a minute.
            {run.wakeOnVisit === undefined ? ` Host default: ${hostDefault ? "on" : "off"}.` : ""}
          </span>
        </span>
        <Switch checked={on} onCheckedChange={(v) => set(v)} aria-label="Wake when someone opens the preview" />
      </label>
      {run.wakeOnVisit !== undefined && (
        <button type="button" className="self-start text-muted-foreground underline-offset-2 hover:text-foreground hover:underline" onClick={() => set("default")}>
          Use the host default ({hostDefault ? "on" : "off"})
        </button>
      )}
    </div>
  )
}
