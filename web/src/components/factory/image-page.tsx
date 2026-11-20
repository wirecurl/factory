import { useEffect, useRef, useState } from "react"
import { toast } from "sonner"
import { CheckCircleIcon, CircleNotchIcon, ClockIcon, WarningCircleIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { usePolled } from "@/hooks/use-run"
import { api, type ImageSync } from "@/lib/api"
import { cn } from "@/lib/utils"

import { ListCard, Page, PageHeader, Row, RowText, SectionLabel } from "./bits"
import { ago, bytes } from "./format"
import { BackToSettings } from "./settings-page"

const short = (id?: string) => (id ? id.replace(/^sha256:/, "").slice(0, 12) : "none")

function SyncState({ s, connected }: { s?: ImageSync; connected: boolean }) {
  const [Icon, text, tone] = !connected
    ? [ClockIcon, "offline", "text-muted-foreground"]
    : !s
      ? [ClockIcon, "not reported", "text-muted-foreground"]
      : s.state === "ok"
        ? [CheckCircleIcon, "same as the server", "text-state-running"]
        : s.state === "loading"
          ? [CircleNotchIcon, `loading ${bytes(s.bytes ?? 0)}${s.size ? ` of about ${bytes(s.size)}` : ""}`, "text-muted-foreground"]
          : s.state === "failed"
            ? [WarningCircleIcon, "failed", "text-state-failed"]
            : [CircleNotchIcon, "checking", "text-muted-foreground"]
  return (
    <span className={cn("inline-flex items-center gap-1.5 text-sm tnum", tone)}>
      <Icon weight="bold" className={cn("size-4", Icon === CircleNotchIcon && "animate-spin")} />
      {text}
    </span>
  )
}

// ImagePage is the sandbox image: the server builds it from the Dockerfile
// Factory ships and every host loads it from the server by itself.
export function ImagePage() {
  const { data, refresh } = usePolled(api.images, 2000)
  const [showFile, setShowFile] = useState(false)
  const log = useRef<HTMLPreElement>(null)
  const build = data?.server.build
  useEffect(() => {
    if (log.current) log.current.scrollTop = log.current.scrollHeight
  }, [build?.log.length])
  const start = () => api.buildImage().then(() => { refresh(); toast.success("Building. Hosts get the new image at their next check.") }, (e) => toast.error(e.message))
  const img = data?.server.image
  return (
    <Page>
      <PageHeader
        back={<BackToSettings />}
        title="Sandbox image"
        sub="What every sandbox starts from: Node.js, git, Claude Code's agent adapter and a headless Chromium. The server builds it; each host checks every ten minutes that it has the same one and loads it from the server over its own connection when not."
        action={<Button size="lg" onClick={start} disabled={!data || build?.running}>{build?.running ? "Building…" : data?.server.present ? "Rebuild" : "Build"}</Button>}
      />
      {data && (
        <>
          <ListCard>
            {([
              ["Image", img?.name ?? ""],
              ["On the server", data.server.present ? short(img?.id) : "not built yet"],
              ["Size", img?.size ? bytes(img.size) : "–"],
              ["Built", img?.created ? ago(img.created) : "–"],
            ] as [string, string][]).map(([k, v]) => (
              <Row key={k}>
                <RowText strong={false} title={k} className="basis-56 shrink-0 grow-0" />
                <span className="mono min-w-0 flex-1 truncate text-right text-sm">{v}</span>
              </Row>
            ))}
          </ListCard>

          {build && (build.running || build.log.length > 0) && (
            <section className="flex flex-col gap-2.5">
              <SectionLabel className="px-1">
                {build.running ? `Building, started ${ago(build.started)}` : build.error ? "Last build failed" : `Last build finished ${ago(build.finished)}`}
              </SectionLabel>
              {build.error && <p className="px-1 text-sm text-state-failed">{build.error}</p>}
              <pre ref={log} className="mono max-h-80 overflow-auto rounded-lg border bg-card p-3 text-xs leading-relaxed shadow-card">{build.log.join("\n")}</pre>
            </section>
          )}

          <section className="flex flex-col gap-2.5">
            <SectionLabel className="px-1">Hosts</SectionLabel>
            <ListCard>
              {data.hosts.map((h) => (
                <div key={h.id} className="flex flex-col gap-1 px-4 py-2.5">
                  <div className="flex flex-wrap items-center gap-3">
                    <RowText title={h.name} sub={h.sync ? `${short(h.sync.id)}${h.sync.checked ? ` · checked ${ago(h.sync.checked)}` : ""}` : ""} />
                    <SyncState s={h.sync} connected={h.connected} />
                    <Button variant="ghost" size="sm" disabled={!h.connected || h.sync?.state === "loading"}
                      onClick={() => api.syncHostImage(h.id).then(() => { toast.success(`${h.name} checks its image now.`); setTimeout(refresh, 800) }, (e) => toast.error(e.message))}>
                      Check now
                    </Button>
                  </div>
                  {h.sync?.error && <span className="text-sm text-state-failed">{h.sync.error}</span>}
                </div>
              ))}
            </ListCard>
          </section>

          <section className="flex flex-col gap-2.5">
            <button type="button" className="self-start px-1 text-muted-foreground text-sm underline-offset-2 hover:underline" onClick={() => setShowFile(!showFile)}>
              {showFile ? "Hide the Dockerfile" : "Show the Dockerfile"}
            </button>
            {showFile && <pre className="mono overflow-auto rounded-lg border bg-card p-3 text-xs leading-relaxed shadow-card">{data.server.dockerfile}</pre>}
          </section>
        </>
      )}
    </Page>
  )
}
