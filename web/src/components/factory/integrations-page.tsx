import { useState } from "react"
import { toast } from "sonner"
import { CopyIcon, TrashIcon } from "@phosphor-icons/react"
import { Link } from "wouter"

import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Input } from "@/components/ui/input"
import { Switch } from "@/components/ui/switch"
import { useAuth } from "@/hooks/use-auth"
import { usePolled } from "@/hooks/use-run"
import { api } from "@/lib/api"
import { cn } from "@/lib/utils"

import { ListCard, Page, PageHeader, Row, RowText, SectionLabel } from "./bits"
import { clock } from "./format"
import { BackToSettings } from "./settings-page"

function copy(text: string, what: string) {
  navigator.clipboard.writeText(text).then(() => toast.success(`${what} copied.`), () => toast.error("Copying did not work; select it by hand."))
}

function Code({ text, label }: { text: string; label: string }) {
  return (
    <div className="relative">
      <pre className="mono overflow-auto rounded-lg border bg-card p-3 pr-12 text-xs leading-relaxed shadow-card">{text}</pre>
      <Button variant="ghost" size="icon" aria-label={`Copy ${label}`} className="absolute top-1.5 right-1.5" onClick={() => copy(text, label)}>
        <CopyIcon weight="bold" />
      </Button>
    </div>
  )
}

const tools = [
  ["start_run", "Start an agent on a task, optionally in a GitHub repository, with the advisor and the ticket it comes from"],
  ["wait_for_run", "Wait until it is done or needs an answer"],
  ["get_run", "State, last message, open requests, the advisor's notes"],
  ["answer_request", "Answer a permission or a question"],
  ["send_message", "Follow up, correct, add detail"],
  ["get_changes", "The diff of what it changed"],
  ["open_pull_request", "Push the run's branch and open a pull request"],
  ["list_runs, list_profiles, cancel_run", ""],
]

// IntegrationsPage connects Factory to other systems: agents use it as an
// MCP server, and webhooks tell ticket systems and chats what runs do.
export function IntegrationsPage() {
  const { user } = useAuth()
  const admin = user?.role === "admin"
  const { data, refresh } = usePolled(() => (admin ? api.webhooks() : Promise.resolve(undefined)), 5000, [admin])
  const [name, setName] = useState("")
  const [url, setURL] = useState("")
  const [events, setEvents] = useState<string[]>(["run.waiting", "turn.completed", "turn.failed"])
  const [secret, setSecret] = useState<string>()
  const endpoint = `${window.location.origin}/mcp`
  const add = () =>
    api.addWebhook({ name, url, events }).then((h) => { setSecret(h.secret); setName(""); setURL(""); refresh() }, (e) => toast.error(e.message))
  const names = new Map((data?.hooks ?? []).map((h) => [h.id, h.name]))
  return (
    <Page>
      <PageHeader back={<BackToSettings />} title="Integrations" sub="Other agents use Factory as a tool over MCP; webhooks tell other systems what runs do." />

      <section className="flex flex-col gap-2.5">
        <SectionLabel className="px-1">MCP server</SectionLabel>
        <p className="px-1 text-muted-foreground text-sm">
          Claude Code, Codex and other MCP clients can start runs here and follow them. Make an API key under{" "}
          <Link href="/settings/account" className="underline underline-offset-2">Your account</Link>, then add the server, for example in Claude Code:
        </p>
        <Code label="Command" text={`claude mcp add --transport http factory ${endpoint} \\\n  --header "Authorization: Bearer fx_…"`} />
        <ListCard>
          {tools.map(([t, d]) => (
            <Row key={t}>
              <RowText title={<span className="mono text-sm">{t}</span>} sub={d || undefined} />
            </Row>
          ))}
        </ListCard>
        <p className="px-1 text-muted-foreground text-sm">
          A ticket system can pass <span className="mono">source</span> (name, ref, url) with start_run or <span className="mono">POST /api/runs</span>; it shows on the run and comes back in every webhook.
        </p>
      </section>

      {admin && data && (
        <section className="flex flex-col gap-2.5">
          <SectionLabel className="px-1">Webhooks</SectionLabel>
          <ListCard>
            {data.hooks.map((h) => (
              <div key={h.id} className="flex flex-col gap-1.5 px-4 py-2.5">
                <div className="flex flex-wrap items-center gap-3">
                  <RowText title={h.name} sub={<span className="mono">{h.url}</span>} />
                  <Button variant="ghost" size="sm" onClick={() => api.testWebhook(h.id).then((d) => { refresh(); d.error ? toast.error(`Test failed: ${d.error}`) : toast.success(`Answered ${d.status} in ${d.ms} ms.`) }, (e) => toast.error(e.message))}>Send a test</Button>
                  <Switch checked={h.active} aria-label={`${h.name} active`} onCheckedChange={(active) => api.updateWebhook(h.id, { active }).then(refresh, (e) => toast.error(e.message))} />
                  <Button variant="ghost" size="icon" aria-label={`Remove ${h.name}`} onClick={() => api.removeWebhook(h.id).then(refresh, (e) => toast.error(e.message))}><TrashIcon weight="bold" /></Button>
                </div>
                <div className="flex flex-wrap gap-x-4 gap-y-1">
                  {data.events.map((ev) => (
                    <label key={ev.id} className="flex items-center gap-1.5 text-sm">
                      <Checkbox checked={h.events.includes(ev.id)} onCheckedChange={(on) => {
                        const next = on ? [...h.events, ev.id] : h.events.filter((x) => x !== ev.id)
                        api.updateWebhook(h.id, { events: next }).then(refresh, (e) => toast.error(e.message))
                      }} />
                      <span className="mono text-xs">{ev.id}</span>
                    </label>
                  ))}
                </div>
              </div>
            ))}
            <form className="flex flex-col gap-3 px-4 py-3" onSubmit={(e) => { e.preventDefault(); add() }}>
              <div className="flex flex-wrap gap-2">
                <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="Name, e.g. Tickets" aria-label="Name" className="w-48" />
                <Input value={url} onChange={(e) => setURL(e.target.value)} placeholder="https://…" aria-label="Address" className="mono min-w-64 flex-1" />
                <Button type="submit" variant="secondary" disabled={!url.trim() || events.length === 0}>Add webhook</Button>
              </div>
              <div className="flex flex-col gap-1.5">
                {data.events.map((ev) => (
                  <label key={ev.id} className="flex items-center gap-2 text-sm">
                    <Checkbox checked={events.includes(ev.id)} onCheckedChange={(on) => setEvents(on ? [...events, ev.id] : events.filter((x) => x !== ev.id))} />
                    <span className="mono text-xs">{ev.id}</span>
                    <span className="text-muted-foreground">{ev.text}</span>
                  </label>
                ))}
              </div>
            </form>
          </ListCard>
          {secret && (
            <div className="flex flex-col gap-2 rounded-lg border bg-card p-4 shadow-card">
              <span className="font-medium text-sm">Signing secret</span>
              <Code label="Secret" text={secret} />
              <p className="text-muted-foreground text-sm">
                Shown this once. Each delivery carries <span className="mono">X-Factory-Signature: sha256=…</span>, the HMAC-SHA256 of the body with this secret; check it before trusting a delivery.
              </p>
            </div>
          )}
          <p className="px-1 text-muted-foreground text-sm">Deliveries go to public addresses only, are retried three times when the receiver fails, and are listed here.</p>
          {data.deliveries.length > 0 && (
            <ListCard>
              {data.deliveries.slice(0, 30).map((d) => (
                <Row key={d.id + d.attempt} className="flex-wrap">
                  <RowText
                    strong={false}
                    title={<span><span className="mono text-xs">{d.event}</span> to {names.get(d.hook) ?? d.hook}{d.attempt > 1 ? ` · attempt ${d.attempt}` : ""}</span>}
                    sub={d.error ?? `${d.ms} ms${d.run ? ` · run ${d.run}` : ""}`}
                  />
                  <span className={cn("text-sm tnum", d.error ? "text-state-failed" : "text-muted-foreground")}>{d.status || "–"} · {clock(d.at)}</span>
                </Row>
              ))}
            </ListCard>
          )}
          {data.hooks.length === 0 && <p className="px-1 text-muted-foreground text-sm">No webhooks yet.</p>}
        </section>
      )}
    </Page>
  )
}
