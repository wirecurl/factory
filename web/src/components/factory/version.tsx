import { useEffect, useState } from "react"
import { ArrowUpCircleIcon, RefreshCwIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { useUpdate } from "@/hooks/use-update"
import { api } from "@/lib/api"
import { useStaleBuild } from "@/lib/build"
import { cn } from "@/lib/utils"

import { UpdatePanel } from "./update"

// VersionButton sits at the end of the status bar: which Factory this is,
// in full ink when the server runs a newer interface than this page, and
// when a new release is out, which admins update to from here.
export function VersionButton() {
  const stale = useStaleBuild()
  const [info, setInfo] = useState<{ version: string; build: string }>()
  const [error, setError] = useState<string>()
  const update = useUpdate()
  const available = !stale && !!update.state?.newer
  const load = () => api.version().then((v) => { setInfo(v); setError(undefined) }, (e) => setError(e.message))
  useEffect(() => {
    load()
  }, [stale])
  return (
    <Popover onOpenChange={(open) => open && load()}>
      <PopoverTrigger asChild>
        <button
          type="button"
          aria-label={stale ? "A new version of Factory is ready" : available ? "A new version of Factory is out" : "About this Factory"}
          className={cn("flex shrink-0 cursor-pointer items-center gap-1.5 rounded-sm transition-colors duration-(--duration-quick) hover:text-foreground", (stale || available) && "font-semibold text-foreground")}
        >
          {stale && <RefreshCwIcon className="size-3" />}
          {available && <ArrowUpCircleIcon className="size-3" />}
          {stale ? "New version, reload" : available ? `${update.state?.latest?.version} is out` : info?.version ?? "Factory"}
        </button>
      </PopoverTrigger>
      <PopoverContent side="top" align="end" className="w-72 font-sans text-foreground">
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
          <div className="text-sm">
            <UpdatePanel update={update} compact />
          </div>
        )}
      </PopoverContent>
    </Popover>
  )
}
