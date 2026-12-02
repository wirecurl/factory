// Placement and limits: the defaults every machine follows, each with its
// current value. The values lead to the pages that change them; this box
// edits nothing itself.

import type { ReactNode } from "react"
import { Link } from "wouter"
import { ChevronRightIcon, SlidersHorizontalIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import type { ImagesView, Settings } from "@/lib/api"
import { duration, sleepAfter } from "@/lib/machines"

import { Box, BoxHead, SettingRow } from "./bits"

function Value({ href, children }: { href: string; children: ReactNode }) {
  return (
    <Button variant="secondary" asChild className="max-w-64 gap-1 pr-2.5">
      <Link href={href}>
        <span className="min-w-0 truncate">{children}</span>
        <ChevronRightIcon className="size-3.5 text-muted-foreground" />
      </Link>
    </Button>
  )
}

export function LimitsBox({ settings, images }: { settings?: Settings; images?: ImagesView }) {
  const lifetimes = "/settings/lifetimes"
  const image = images?.server.image.name
  return (
    <Box className="gap-2 p-4.5">
      <BoxHead icon={<SlidersHorizontalIcon />} title="Placement and limits" note="applies to every machine" />
      {settings && (
        <div className="flex flex-col gap-1 pt-1">
          <SettingRow label="Sleep when idle" note="Stops the sandbox and keeps the work">
            <Value href={lifetimes}>{sleepAfter(settings.idleTimeout)}</Value>
          </SettingRow>
          <SettingRow label="Keep work after the last turn" note="Then the work state of a run is removed">
            <Value href={lifetimes}>{duration(settings.keep)}</Value>
          </SettingRow>
          <SettingRow label="Longest turn" note="A turn that runs longer is stopped">
            <Value href={lifetimes}>{duration(settings.maxTurnRuntime)}</Value>
          </SettingRow>
          {settings.maxLifetime && (
            <SettingRow label="Longest life" note="A sandbox is replaced after this long">
              <Value href={lifetimes}>{duration(settings.maxLifetime)}</Value>
            </SettingRow>
          )}
          {images && (
            <SettingRow label="Sandbox image" note={images.server.present ? "Every machine loads it" : "Not built yet"}>
              <Value href="/settings/image">{image || "Build it"}</Value>
            </SettingRow>
          )}
        </div>
      )}
    </Box>
  )
}
