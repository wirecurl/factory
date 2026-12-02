// Platform on the overview: the areas that configure Factory, each with its
// current state in one line, and the way to its page. It is as full on a
// quiet server as on a busy one, which keeps the overview from looking empty
// when little runs.

import type { ComponentType, ReactNode } from "react"
import { Link } from "wouter"
import { ChevronRightIcon, SlidersHorizontalIcon } from "lucide-react"

import { Box, BoxHead } from "./bits"

export interface PlatformArea {
  title: string
  href: string
  icon: ComponentType<{ className?: string }>
  // the current state in a few words; undefined while it loads
  line?: string
}

function Area({ area }: { area: PlatformArea }) {
  const Icon = area.icon
  return (
    <Link href={area.href} className="-mx-2 flex h-12.5 min-w-0 items-center gap-3 rounded-[14px] px-2 transition-colors duration-(--duration-quick) hover:bg-accent">
      <span aria-hidden className="flex size-8 shrink-0 items-center justify-center rounded-full bg-secondary text-muted-foreground">
        <Icon className="size-4" />
      </span>
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="truncate font-medium">{area.title}</span>
        {/* The line keeps its height while it loads, so nothing jumps. */}
        <span className="note truncate">{area.line ?? " "}</span>
      </span>
      <ChevronRightIcon aria-hidden className="size-4 shrink-0 text-dim" />
    </Link>
  )
}

export function Platform({ areas, note }: { areas: PlatformArea[]; note?: ReactNode }) {
  return (
    <Box className="gap-1.5">
      <BoxHead icon={<SlidersHorizontalIcon />} title="Platform" note={note} />
      <nav aria-label="Platform" className="flex flex-col">
        {areas.map((a) => <Area key={a.href} area={a} />)}
      </nav>
    </Box>
  )
}
