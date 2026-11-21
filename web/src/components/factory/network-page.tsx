import { useEffect, useMemo, useState } from "react"
import { toast } from "sonner"
import { Link } from "wouter"

import { Button } from "@/components/ui/button"
import { Textarea } from "@/components/ui/textarea"
import { useHosts } from "@/hooks/use-hosts"
import { usePolled, useRuns } from "@/hooks/use-run"
import { api, type EgressEntry, type EgressPolicy } from "@/lib/api"
import { cn } from "@/lib/utils"

import { Empty, ListCard, Page, PageHeader, Row, RowText, Segmented, SectionLabel } from "./bits"
import { bytes, clock, runTitle } from "./format"
import { BackToSettings } from "./settings-page"

type Filter = "all" | "denied" | "api" | "git"

function hostOf(target: string): string {
  const i = target.lastIndexOf(":")
  return i > 0 ? target.slice(0, i) : target
}

function took(ms: number): string {
  if (ms < 1000) return `${ms} ms`
  if (ms < 60000) return `${(ms / 1000).toFixed(1)} s`
  return `${Math.floor(ms / 60000)}m ${Math.round((ms % 60000) / 1000)}s`
}

function decisionText(e: EgressEntry): string {
  if (e.open) return "open"
  if (e.decision === "denied") return "refused"
  if (e.decision === "failed") return "failed"
  return e.status ? String(e.status) : "done"
}

// NetworkPage says where sandboxes may connect and shows what went out,
// live. Sandboxes have no other way out than through this server.
export function NetworkPage() {
  const { data, refresh } = usePolled(() => api.egress(undefined, 300), 2000)
  const { data: runs } = useRuns()
  const { snapshot } = useHosts()
  const [draft, setDraft] = useState<{ open: boolean; text: string }>()
  const [filter, setFilter] = useState<Filter>("all")
  const policy = data?.policy
  useEffect(() => {
    if (policy && !draft) setDraft({ open: policy.open, text: policy.allow.join("\n") })
  }, [policy, draft])
  const asPolicy = (d: { open: boolean; text: string }): EgressPolicy => ({
    open: d.open,
    allow: d.text.split(/[\s,]+/).map((s) => s.trim()).filter(Boolean),
  })
  const changed = !!policy && !!draft && JSON.stringify(asPolicy(draft)) !== JSON.stringify(policy)
  const save = (p: EgressPolicy) =>
    api.saveEgressPolicy(p).then(
      (v) => { setDraft({ open: v.policy.open, text: v.policy.allow.join("\n") }); refresh(); toast.success("Saved. It applies to the next connection.") },
      (e) => toast.error(e.message),
    )
  const allow = (host: string) => policy && save({ ...policy, allow: [...policy.allow, host] })

  const titles = useMemo(() => new Map((runs ?? []).map((r) => [r.id, runTitle(r)])), [runs])
  const hosts = new Map((snapshot?.hosts ?? []).map((h) => [h.id, h.name]))
  const entries = (data?.entries ?? []).filter((e) =>
    filter === "all" ? true : filter === "denied" ? e.decision === "denied" || e.decision === "failed" : e.kind === filter,
  )
  const t = data?.totals
  const gateways = (snapshot?.hosts ?? []).filter((h) => !h.removed && h.info?.egress)

  return (
    <Page>
      <PageHeader
        back={<BackToSettings />}
        title="Network"
        sub="Sandboxes have no direct way out. Everything goes through this server: it puts credentials into model requests and lets other traffic reach only the destinations below."
        action={draft && <Button size="lg" onClick={() => save(asPolicy(draft))} disabled={!changed}>Save</Button>}
      />

      {draft && data && (
        <section className="flex flex-col gap-2.5">
          <SectionLabel className="px-1">Destinations</SectionLabel>
          <div className="flex flex-col gap-3 rounded-lg border bg-card p-4 shadow-card">
            <Segmented
              label="Where sandboxes may connect"
              value={draft.open ? "open" : "list"}
              onChange={(v) => setDraft({ ...draft, open: v === "open" })}
              options={[{ value: "list", label: "Only the list" }, { value: "open", label: "Any public address" }]}
              className="self-start"
            />
            <p className="text-muted-foreground text-sm">
              {draft.open
                ? "Any public address on ports 80 and 443, plus the list for other ports. The server's own network and other private addresses stay closed."
                : "One per line: example.com, or *.example.com for its subdomains. Ports 80 and 443 unless given, as in db.example.com:5432. Model APIs are always reachable, with the credential added."}
            </p>
            <Textarea
              aria-label="Allowed destinations"
              className="mono min-h-48 text-sm"
              spellCheck={false}
              value={draft.text}
              onChange={(e) => setDraft({ ...draft, text: e.target.value })}
            />
            <div className="flex gap-2">
              <Button variant="ghost" onClick={() => setDraft({ ...draft, text: data.defaultAllow.join("\n") })}>Reset to the defaults</Button>
              {changed && <Button variant="ghost" onClick={() => setDraft({ open: policy!.open, text: policy!.allow.join("\n") })}>Undo changes</Button>}
            </div>
          </div>
        </section>
      )}

      {gateways.length > 0 && (
        <section className="flex flex-col gap-2.5">
          <SectionLabel className="px-1">Gateways on the hosts</SectionLabel>
          <ListCard>
            {gateways.map((h) => {
              const e = h.info!.egress!
              return (
                <Row key={h.id} href={`/settings/hosts/${h.id}`} className="flex-wrap">
                  <RowText
                    className="basis-56"
                    title={h.name}
                    sub={e.problem ? `No way out: ${e.problem}` : `${e.gateway} · firewall ${e.firewall}`}
                  />
                  {!e.problem && (
                    <span className="text-muted-foreground text-sm tnum">
                      {e.requests.toLocaleString()} requests · {e.denied} refused · {e.active} open
                    </span>
                  )}
                </Row>
              )
            })}
          </ListCard>
        </section>
      )}

      <section className="flex flex-col gap-2.5">
        <div className="flex flex-wrap items-center gap-3 px-1">
          <SectionLabel className="flex-1">Recent traffic, live</SectionLabel>
          {t && (
            <span className="text-muted-foreground text-sm tnum">
              {t.requests.toLocaleString()} since the server started · {t.denied} refused · {t.failed} failed · {bytes(t.up)} up · {bytes(t.down)} down
            </span>
          )}
        </div>
        <Segmented
          label="Show"
          value={filter}
          onChange={setFilter}
          options={[{ value: "all", label: "All" }, { value: "denied", label: "Refused and failed" }, { value: "api", label: "Model requests" }, { value: "git", label: "Git" }]}
          className="self-start"
        />
        <ListCard className="max-h-[36rem] overflow-y-auto">
          {data && entries.length === 0 && <Empty title="Nothing yet">Requests from sandboxes show up here as they happen.</Empty>}
          {entries.map((e) => {
            const bad = e.decision === "denied" || e.decision === "failed"
            const target = e.kind === "tunnel" ? hostOf(e.target) : e.target
            return (
              <div key={e.id} className="flex min-h-11 flex-wrap items-center gap-x-3 gap-y-0.5 px-4 py-2 text-sm">
                <span className="w-16 shrink-0 whitespace-nowrap text-muted-foreground tnum">{clock(e.time)}</span>
                <span className={cn("w-16 shrink-0 tnum", bad ? "font-medium" : "text-muted-foreground")}>{decisionText(e)}</span>
                <span className="flex min-w-48 flex-1 flex-col">
                  <span className={cn("mono truncate", bad && "font-medium")} title={e.target}>{e.target}</span>
                  <span className="truncate text-muted-foreground text-xs">
                    <Link href={`/runs/${e.run}`} className="hover:underline">{titles.get(e.run) ?? e.run}</Link>
                    {" · "}{hosts.get(e.host) ?? e.host}
                    {e.credential && ` · ${e.credential}`}
                    {e.note && ` · ${e.note}`}
                  </span>
                </span>
                <span className="w-36 shrink-0 text-right text-muted-foreground text-xs tnum">
                  {bytes(e.up)} up · {bytes(e.down)} down
                  <br />
                  {took(e.millis)}
                </span>
                {e.decision === "denied" && e.kind === "tunnel" && policy && !policy.allow.includes(target) && (
                  <Button size="sm" variant="secondary" onClick={() => allow(target)}>Allow</Button>
                )}
              </div>
            )
          })}
        </ListCard>
      </section>
    </Page>
  )
}
