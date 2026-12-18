import { Link, useLocation } from "wouter"
import { PanelLeftCloseIcon, PanelLeftOpenIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { useLayout } from "@/hooks/use-layout"
import { useMedia } from "@/hooks/use-media"
import { useAuth } from "@/hooks/use-auth"
import { useRuns } from "@/hooks/use-run"
import { areaOf, areas, settingsArea, type AreaId } from "@/lib/nav"
import { cn } from "@/lib/utils"

import { areaIcons } from "./area-icon"
import { Avatar, IconButton } from "./bits"
import { Mark } from "./glyph"

function UserMenu({ rail }: { rail: boolean }) {
  const { user, signOut } = useAuth()
  const owner = user?.name ?? ""
  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          aria-label={`Account of ${owner}`}
          className={cn(
            "flex h-9 min-w-0 cursor-pointer items-center gap-2.5 rounded-full text-left transition-colors duration-(--duration-quick) hover:bg-sidebar-accent aria-expanded:bg-sidebar-accent",
            rail ? "w-9 justify-center" : "flex-1 pr-3 pl-1.5",
          )}
        >
          <Avatar name={owner} className="size-6.5 bg-secondary text-[11px]" />
          {!rail && <span className="min-w-0 flex-1 truncate text-sm">{owner}</span>}
        </button>
      </PopoverTrigger>
      <PopoverContent side={rail ? "right" : "top"} align={rail ? "end" : "start"} className="w-72">
        <div className="flex flex-col gap-1">
          <span className="truncate text-sm">
            Signed in as <span className="font-medium">{owner}</span>
            {user?.role === "admin" && <span className="text-muted-foreground"> · admin</span>}
          </span>
          <div className="-ml-3 flex gap-1">
            <Button variant="ghost" size="sm" asChild><Link href="/settings/account">Account</Link></Button>
            <Button variant="ghost" size="sm" asChild><Link href="/settings/appearance">Appearance</Link></Button>
            <Button variant="ghost" size="sm" onClick={signOut}>Sign out</Button>
          </div>
        </div>
      </PopoverContent>
    </Popover>
  )
}

// AreaLink is one area of the primary navigation. In the rail only its icon
// shows; its name and count come up beside it on hover.
function AreaLink({ href, title, Icon, on, count, rail }: {
  href: string
  title: string
  Icon: (typeof areaIcons)[AreaId]
  on: boolean
  count?: number
  rail: boolean
}) {
  const link = (
    <Link
      href={href}
      aria-current={on ? "page" : undefined}
      aria-label={rail ? title : undefined}
      className={cn(
        "flex items-center gap-2.5 rounded-full transition-colors duration-(--duration-quick) hover:bg-sidebar-accent",
        rail ? "h-9 w-10 justify-center" : "h-8.5 px-3.5",
        on && "bg-sidebar-accent font-semibold",
      )}
    >
      <Icon className={cn("shrink-0", rail ? "size-[17px]" : "size-4")} />
      {!rail && <span className="min-w-0 flex-1 truncate">{title}</span>}
      {!rail && count !== undefined && <span className="font-normal text-[12.5px] text-dim tnum">{count}</span>}
    </Link>
  )
  if (!rail) return link
  return (
    <Tooltip>
      <TooltipTrigger asChild>{link}</TooltipTrigger>
      <TooltipContent side="right" sideOffset={8}>
        {title}
        {count !== undefined && <span className="tnum opacity-70">{count}</span>}
      </TooltipContent>
    </Tooltip>
  )
}

// useRail tells whether the primary navigation is a rail: as someone chose,
// and always on a tablet, where the content needs the room.
export function useRail(): boolean {
  const { layout } = useLayout()
  const wide = useMedia("(min-width: 1024px)")
  return layout.rail || !wide
}

// PrimaryNav holds the work: the mark, the overview and the runs with how
// many there are, and at its foot Settings and the person signed in. The
// area that is open is filled and semibold, never inverted. Collapsed, it
// is a rail of icons.
export function PrimaryNav() {
  const { set } = useLayout()
  const [location] = useLocation()
  const { data: runs } = useRuns()
  const counts: Partial<Record<AreaId, number>> = { runs: runs?.length }
  const open = areaOf(location)
  const rail = useRail()
  const wide = useMedia("(min-width: 1024px)")
  const toggle = (
    <IconButton
      label={rail ? "Expand navigation" : "Collapse to icons"}
      className="size-9 shrink-0 rounded-full text-muted-foreground hover:bg-sidebar-accent"
      onClick={() => set({ rail: !rail })}
    >
      {rail ? <PanelLeftOpenIcon className="size-[17px]" /> : <PanelLeftCloseIcon />}
    </IconButton>
  )
  return (
    <aside
      aria-label="Primary"
      className={cn("flex shrink-0 flex-col bg-sidebar text-sidebar-foreground", rail ? "w-(--w-rail) items-center" : "w-(--w-nav)")}
    >
      <Link href="/" aria-label="Overview" className={cn("flex h-14 shrink-0 items-center gap-2.5", rail ? "justify-center" : "px-4")}>
        <Mark className={rail ? "size-6.5" : "size-5.5"} />
        {!rail && <span className="truncate font-semibold text-[15px]">Factory</span>}
      </Link>

      <nav aria-label="Areas" className={cn("flex min-h-0 flex-1 flex-col overflow-y-auto", rail ? "items-center gap-3 px-1.5 pt-2.5 pb-1" : "gap-4.5 px-2 py-1")}>
        <div className="flex flex-col gap-px">
          {areas.map((a) => (
            <AreaLink key={a.id} href={a.href} title={a.title} Icon={areaIcons[a.id]} on={open === a.id} count={counts[a.id]} rail={rail} />
          ))}
        </div>
      </nav>

      <div className={cn("flex shrink-0 flex-col", rail ? "items-center px-1.5" : "px-2")}>
        <AreaLink href={settingsArea.href} title={settingsArea.title} Icon={areaIcons.settings} on={false} rail={rail} />
      </div>

      <div className={cn("flex shrink-0 gap-1 py-3", rail ? "flex-col items-center px-1.5" : "items-center px-2.5")}>
        {rail && wide && toggle}
        <UserMenu rail={rail} />
        {!rail && toggle}
      </div>
    </aside>
  )
}
