import { useState } from "react"
import { ArrowClockwiseIcon, InfoIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { api } from "@/lib/api"
import { useStaleBuild } from "@/lib/build"
import { cn } from "@/lib/utils"

// VersionButton sits at the bottom of the sidebar: which Factory this is,
// and a mark when the server runs a newer interface than this page. Later it
// is also where new releases and updates show.
export function VersionButton() {
  const stale = useStaleBuild()
  const [info, setInfo] = useState<{ version: string; build: string }>()
  const [error, setError] = useState<string>()
  const load = (open: boolean) => {
    if (open) api.version().then((v) => { setInfo(v); setError(undefined) }, (e) => setError(e.message))
  }
  return (
    <Popover onOpenChange={load}>
      <PopoverTrigger asChild>
        <Button
          variant="ghost"
          size="icon"
          className={cn("relative -mt-2 shrink-0", stale ? "text-foreground" : "text-muted-foreground")}
          aria-label={stale ? "A new version of Factory is ready" : "About this Factory"}
          title={stale ? "A new version of Factory is ready" : "About this Factory"}
        >
          {stale ? <ArrowClockwiseIcon weight="bold" /> : <InfoIcon weight="bold" />}
          {stale && <span aria-hidden className="absolute top-1.5 right-1.5 size-2 rounded-full bg-signal" />}
        </Button>
      </PopoverTrigger>
      <PopoverContent side="top" align="end" className="w-72">
        <div className="flex flex-col gap-1">
          <span className="font-semibold">Factory</span>
          <span className="text-muted-foreground text-sm">
            {info ? <>Version <span className="mono">{info.version}</span></> : error ?? "…"}
          </span>
        </div>
        {stale ? (
          <div className="flex flex-col gap-2.5">
            <p className="text-sm">
              The server was updated. This page still runs the previous interface; reload it to use the new one. Text you have not sent yet is lost.
            </p>
            <Button onClick={() => window.location.reload()}>Reload</Button>
          </div>
        ) : (
          <p className="text-muted-foreground text-sm">This page runs the interface the server has.</p>
        )}
      </PopoverContent>
    </Popover>
  )
}
