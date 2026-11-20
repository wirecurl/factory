import { useEffect, useState, type ReactNode } from "react"
import { toast } from "sonner"
import { CheckCircleIcon, CircleNotchIcon, ClockIcon, WarningCircleIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { usePolled } from "@/hooks/use-run"
import { api, type CertStatus, type DomainsCheck, type DomainsRequest, type DomainsView } from "@/lib/api"
import { cn } from "@/lib/utils"

import { ListCard, Page, PageHeader, Row, RowText, Segmented, SectionLabel } from "./bits"
import { ago, until } from "./format"
import { BackToSettings } from "./settings-page"

function draftOf(v: DomainsView): DomainsRequest {
  return {
    https: v.web.https,
    domain: v.web.domain,
    previewDomain: v.previewDomain,
    previewScheme: v.previewScheme,
    email: v.web.email,
    staging: v.web.staging,
    dnsProvider: v.dns?.provider ?? "",
    dnsToken: "",
  }
}

function Status({ ok, busy, children }: { ok?: boolean; busy?: boolean; children: ReactNode }) {
  const Icon = busy ? CircleNotchIcon : ok === undefined ? ClockIcon : ok ? CheckCircleIcon : WarningCircleIcon
  return (
    <span className={cn("inline-flex items-center gap-1.5 text-sm", ok === false ? "text-state-failed" : ok ? "text-state-running" : "text-muted-foreground")}>
      <Icon weight="bold" className={cn("size-4 shrink-0", busy && "animate-spin")} />
      {children}
    </span>
  )
}

const stateText: Record<CertStatus["state"], string> = {
  valid: "valid",
  obtaining: "getting it",
  failed: "failed",
  waiting: "waiting",
}

function certSub(c: CertStatus): string {
  if (c.state === "valid" && c.notAfter) {
    const parts = [`Valid until ${new Date(c.notAfter).toLocaleDateString()}`]
    if (c.renewFrom) parts.push(new Date(c.renewFrom) > new Date() ? `renews ${until(c.renewFrom)}` : "renewing")
    if (c.issuer) parts.push(c.issuer)
    return parts.join(" · ")
  }
  if (c.state === "obtaining") return `Proving the domain ${c.proof === "dns" ? "with a TXT record" : "over HTTP"}, started ${ago(c.attempted)}`
  if (c.state === "failed") return c.attempted ? `Last try ${ago(c.attempted)}; it tries again by itself` : "It tries again by itself"
  return "Starts in a moment"
}

// DomainsPage sets how Factory is reached from outside: its own HTTPS, the
// interface's domain, the preview domain with the DNS token its wildcard
// certificate needs, and shows certificates, ports and DNS as they are.
export function DomainsPage() {
  const { data, refresh } = usePolled(api.domains, 3000)
  const [draft, setDraft] = useState<DomainsRequest>()
  const [saving, setSaving] = useState(false)
  const [check, setCheck] = useState<DomainsCheck>()
  const [checking, setChecking] = useState(false)
  useEffect(() => {
    if (data && !draft) setDraft(draftOf(data))
  }, [data, draft])
  const changed = !!data && !!draft && JSON.stringify(draft) !== JSON.stringify(draftOf(data))
  const runCheck = () => {
    setChecking(true)
    api.checkDomains().then(setCheck, (e) => toast.error(e.message)).finally(() => setChecking(false))
  }
  const save = () => {
    if (!draft) return
    setSaving(true)
    api.saveDomains(draft).then(
      (v) => {
        setDraft(draftOf(v))
        refresh()
        toast.success(v.web.https ? "Saved. Certificates are requested in the background." : "Saved.")
        if (v.web.domain || v.previewDomain) runCheck()
      },
      (e) => toast.error(e.message),
    ).finally(() => setSaving(false))
  }
  const provider = data?.providers.find((p) => p.id === draft?.dnsProvider)
  const serverAddrs = data?.server.length ? data.server.join(" and ") : "this server's public address"
  const linkHost = data?.linkPublic.slice(0, data.linkPublic.lastIndexOf(":"))
  const linkPort = data?.linkPublic.slice(data.linkPublic.lastIndexOf(":") + 1)
  const previewsServed = !!data && (data.plainPreviews || !!draft?.https)

  return (
    <Page>
      <PageHeader
        back={<BackToSettings />}
        title="Domains and HTTPS"
        sub="How the interface and the previews are reached from outside. Factory gets its certificates from Let's Encrypt and renews them by itself; no proxy in front is needed."
        action={draft && <Button size="lg" onClick={save} disabled={!changed || saving}>{saving ? "Saving…" : "Save"}</Button>}
      />

      {data && data.warnings.length > 0 && (
        <div className="flex flex-col gap-1.5 rounded-lg border border-state-failed/40 bg-card px-4 py-3 text-sm shadow-card">
          {data.warnings.map((w) => <Status key={w} ok={false}>{w}</Status>)}
        </div>
      )}

      {data && draft && (
        <>
          <ListCard>
            <label className="flex min-h-(--row-h) items-center gap-3 px-4 py-2.5">
              <RowText title="HTTPS from Factory" sub={<span className="whitespace-normal">Opens ports 443 and 80 on this server; both must be reachable from the internet. Port 80 answers the certificate checks and sends visitors on to HTTPS.</span>} />
              <Switch checked={draft.https} onCheckedChange={(https) => setDraft({ ...draft, https })} aria-label="HTTPS from Factory" />
            </label>
            <Row className="flex-wrap">
              <RowText className="basis-64" title={<label htmlFor="email">Email for Let's Encrypt</label>} sub={<span className="whitespace-normal">Optional. Let's Encrypt writes only about problems with the account.</span>} />
              <Input id="email" type="email" className="w-72" value={draft.email} placeholder="optional" onChange={(e) => setDraft({ ...draft, email: e.target.value })} />
            </Row>
            <label className="flex min-h-(--row-h) items-center gap-3 px-4 py-2.5">
              <RowText title="Test certificates" sub={<span className="whitespace-normal">From Let's Encrypt's staging service, which browsers do not trust but which allows many tries. Turn off once everything works.</span>} />
              <Switch checked={draft.staging} onCheckedChange={(staging) => setDraft({ ...draft, staging })} aria-label="Test certificates" />
            </label>
          </ListCard>

          <section className="flex flex-col gap-2.5">
            <SectionLabel className="px-1">Interface</SectionLabel>
            <ListCard>
              <Row className="flex-wrap">
                <RowText
                  className="basis-64"
                  title={<label htmlFor="domain">Domain</label>}
                  sub={<span className="whitespace-normal">Point an A record at {serverAddrs}. Until sign-in exists, this address shows only the documentation; use the interface through an SSH tunnel.</span>}
                />
                <Input id="domain" className="mono w-72" value={draft.domain} placeholder="factory.example.com" onChange={(e) => setDraft({ ...draft, domain: e.target.value })} />
              </Row>
              {data.web.domain && linkHost !== data.web.domain && (
                <Row className="flex-wrap">
                  <RowText className="basis-64" title="Address hosts connect to" sub={<span className="whitespace-normal">Now {data.linkPublic}. With the domain, join commands keep working when the address changes.</span>} />
                  <Button
                    variant="secondary"
                    onClick={() =>
                      api.saveServerConfig({ linkPublic: `${data.web.domain}:${linkPort}`, previewDomain: data.previewDomain, previewScheme: data.previewScheme }).then(
                        () => { refresh(); toast.success("Join commands use the domain now.") },
                        (e) => toast.error(e.message),
                      )
                    }
                  >
                    Use {data.web.domain}:{linkPort}
                  </Button>
                </Row>
              )}
            </ListCard>
          </section>

          <section className="flex flex-col gap-2.5">
            <SectionLabel className="px-1">Previews</SectionLabel>
            <ListCard>
              <Row className="flex-wrap">
                <RowText
                  className="basis-64"
                  title={<label htmlFor="previewDomain">Domain</label>}
                  sub={<span className="whitespace-normal">Ports are published at port-key.this-domain. Use a domain of its own, not one the interface shares, and a wildcard record *.domain pointing at {serverAddrs}.</span>}
                />
                <Input id="previewDomain" className="mono w-72" value={draft.previewDomain} placeholder={previewsServed ? "preview.example.net" : "Previews off"} disabled={!previewsServed}
                  onChange={(e) => setDraft({ ...draft, previewDomain: e.target.value })} />
              </Row>
              <div className="flex flex-col gap-3 px-4 py-3">
                <RowText title="DNS provider" sub={<span className="whitespace-normal">HTTPS for previews needs a wildcard certificate, which Let's Encrypt gives only when a TXT record proves the domain. Factory sets it with the provider's API. The token stays on this server; agents never see it.</span>} />
                <Segmented
                  label="DNS provider"
                  value={draft.dnsProvider || "none"}
                  onChange={(v) => setDraft({ ...draft, dnsProvider: v === "none" ? "" : v, dnsToken: "" })}
                  options={[{ value: "none", label: "None, previews over HTTP" }, ...data.providers.map((p) => ({ value: p.id, label: p.label }))]}
                  className="self-start"
                />
                {provider && (
                  <>
                    <p className="text-muted-foreground text-sm">{provider.help}</p>
                    <Input
                      type="password"
                      autoComplete="off"
                      aria-label="API token"
                      className="mono max-w-md"
                      value={draft.dnsToken}
                      placeholder={data.dns?.provider === provider.id ? `Stored, ends in …${data.dns.hint}. Paste a new one to replace it.` : "API token"}
                      onChange={(e) => setDraft({ ...draft, dnsToken: e.target.value })}
                    />
                  </>
                )}
              </div>
              {!draft.https && data.plainPreviews && (
                <Row className="flex-wrap">
                  <RowText className="basis-64" title="Scheme" sub={<span className="whitespace-normal">Without HTTPS from Factory: https only when a TLS proxy of your own is in front.</span>} />
                  <Select value={draft.previewScheme} onValueChange={(v) => setDraft({ ...draft, previewScheme: v as "http" | "https" })}>
                    <SelectTrigger className="w-72"><SelectValue /></SelectTrigger>
                    <SelectContent>
                      <SelectItem value="http">http</SelectItem>
                      <SelectItem value="https">https, behind a proxy</SelectItem>
                    </SelectContent>
                  </Select>
                </Row>
              )}
              <Row>
                <RowText strong={false} title="Published at" className="basis-56 shrink-0 grow-0" />
                <span className="mono min-w-0 flex-1 truncate text-right text-sm">{data.previews || "nowhere yet"}</span>
              </Row>
            </ListCard>
          </section>

          <section className="flex flex-col gap-2.5">
            <div className="flex items-center gap-3 px-1">
              <SectionLabel className="flex-1">Certificates and ports, live</SectionLabel>
              <Button variant="ghost" onClick={runCheck} disabled={checking || (!data.web.domain && !data.previewDomain)}>
                {checking ? "Checking…" : "Check DNS"}
              </Button>
            </div>
            <ListCard>
              {data.certificates.length === 0 && (
                <Row><RowText strong={false} title={data.web.https ? "No certificate is wanted yet: set a domain." : "HTTPS from Factory is off."} /></Row>
              )}
              {data.certificates.map((c) => (
                <div key={c.name} className="flex flex-col gap-1 px-4 py-2.5">
                  <div className="flex flex-wrap items-center gap-3">
                    <RowText title={<span className="mono">{c.name}</span>} sub={`For the ${c.for}${c.staging ? " · test certificate" : ""}`} />
                    <Status ok={c.state === "valid" ? true : c.state === "failed" ? false : undefined} busy={c.state === "obtaining"}>{stateText[c.state]}</Status>
                  </div>
                  <span className="text-muted-foreground text-sm">{certSub(c)}</span>
                  {c.error && <span className="whitespace-pre-wrap break-words text-sm text-state-failed">{c.error}</span>}
                </div>
              ))}
              {data.ports.filter(() => data.web.https).map((p) => (
                <Row key={p.addr} className="flex-wrap">
                  <RowText title={<span className="mono">{p.addr}</span>} sub={p.for} />
                  <Status ok={p.open ? true : p.error ? false : undefined}>{p.open ? "open" : p.error ?? "closed"}</Status>
                </Row>
              ))}
            </ListCard>
            {check && (
              <ListCard>
                {check.lookups.map((l) => (
                  <div key={l.name} className="flex flex-col gap-1 px-4 py-2.5">
                    <div className="flex flex-wrap items-center gap-3">
                      <RowText title={<span className="mono">{l.name}</span>} sub={`DNS for the ${l.for}${l.addrs.length ? ` · ${l.addrs.join(", ")}` : ""}`} />
                      <Status ok={l.ok}>{l.ok ? "fine" : "needs a change"}</Status>
                    </div>
                    <span className={cn("text-sm", l.ok ? "text-muted-foreground" : "text-state-failed")}>{l.text}</span>
                  </div>
                ))}
                {check.token && (
                  <div className="flex flex-col gap-1 px-4 py-2.5">
                    <div className="flex flex-wrap items-center gap-3">
                      <RowText title="DNS provider token" sub={data.dns ? `${data.providers.find((p) => p.id === data.dns!.provider)?.label} · ends in …${data.dns.hint}` : ""} />
                      <Status ok={check.token.ok}>{check.token.ok ? "accepted" : "refused"}</Status>
                    </div>
                    <span className={cn("text-sm", check.token.ok ? "text-muted-foreground" : "text-state-failed")}>{check.token.text}</span>
                  </div>
                )}
              </ListCard>
            )}
          </section>
        </>
      )}
    </Page>
  )
}
