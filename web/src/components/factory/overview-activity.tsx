// Activity on the overview: what happened on the server lately, newest
// first, one line each with a quieter line under it and its age.

import { Link } from "wouter"
import { SquareTerminalIcon } from "lucide-react"

import type { ActivityEntry } from "@/lib/overview"
import { since } from "@/lib/since"

import { Box, BoxHead } from "./bits"

const row = "-mx-2 flex h-12.5 min-w-0 items-center gap-3 rounded-[14px] px-2"

function Entry({ e }: { e: ActivityEntry }) {
  const inner = (
    <>
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="truncate font-medium">{e.title}</span>
        {e.sub && <span className="note truncate">{e.sub}</span>}
      </span>
      <span className="note shrink-0 tnum">{since(e.time)}</span>
    </>
  )
  return e.href ? (
    <Link href={e.href} className={`${row} transition-colors duration-(--duration-quick) hover:bg-accent`}>{inner}</Link>
  ) : (
    <div className={row}>{inner}</div>
  )
}

export function Activity({ entries }: { entries?: ActivityEntry[] }) {
  return (
    <Box className="gap-1.5">
      <BoxHead icon={<SquareTerminalIcon />} title="Activity" note="runs, hand-overs and configuration changes" />
      {entries && entries.length === 0 && <p className="py-2 text-muted-foreground">Nothing has happened here yet. Runs and changes to the setup show up here.</p>}
      {entries && entries.length > 0 && (
        <div className="flex flex-col">
          {entries.map((e) => <Entry key={e.key} e={e} />)}
        </div>
      )}
    </Box>
  )
}
