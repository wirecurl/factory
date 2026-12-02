import { Link, useLocation } from "wouter"
import { useTheme } from "next-themes"
import { PanelLeftCloseIcon, PanelLeftOpenIcon, SlidersHorizontalIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { useHosts } from "@/hooks/use-hosts"
import { useLayout } from "@/hooks/use-layout"
import { useMedia } from "@/hooks/use-media"
import { useAuth } from "@/hooks/use-auth"
import { usePolled, useRuns } from "@/hooks/use-run"
import { api } from "@/lib/api"
import { areaOf, primaryNav, type AreaId } from "@/lib/nav"
import { cn } from "@/lib/utils"

import { areaIcons } from "./area-icon"
import { Avatar, IconButton, Segmented } from "./bits"
import { Mark } from "./glyph"

function UserMenu({ rail }: { rail: boolean }) {
  const { user, signOut } = useAuth()
  const owner = user?.name ?? ""
  const { theme, setTheme } = useTheme()
  const { reset } = useLayout()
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
          {!rail && <SlidersHorizontalIcon aria-hidden className="size-4 shrink-0 text-muted-foreground" />}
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
            <Button variant="ghost" size="sm" onClick={signOut}>Sign out</Button>
          </div>
        </div>
        <div className="flex flex-col gap-1.5">
          <span className="font-medium text-muted-foreground text-sm">Appearance</span>
          <Segmented
            label="Appearance"
            value={(theme ?? "dark") as "dark" | "light" | "system"}
            onChange={setTheme}
            options={[
              { value: "dark", label: "Dark" },
              { value: "light", label: "Light" },
              { value: "system", label: "System" },
            ]}
          />
        </div>
        <p className="text-muted-foreground text-xs">
          Drag the edge of a navigation or of a run's result to resize it. Saved in this browser for {owner || "you"}.
        </p>
        <Button variant="ghost" size="sm" className="-ml-3 self-start" onClick={reset}>Reset layout</Button>
      </PopoverContent>
    </Popover>
  )
}

// useCounts is how many objects each area holds, for the plain figure
// beside its name. Runs and machines are followed live anyway; the rest is
// asked once a minute. An area whose count is not known shows none.
export function useCounts(admin: boolean): Partial<Record<AreaId, number>> {
  const { data: runs } = useRuns()
  const { snapshot } = useHosts()
  const { data: profiles } = usePolled(api.profiles, 60000)
  const { data: library } = usePolled(api.library, 60000)
  const { data: credentials } = usePolled(api.credentials, 60000)
  const { data: people } = usePolled(() => (admin ? api.users() : Promise.resolve(undefined)), 60000, [admin])
  return {
    runs: runs?.length,
    profiles: profiles?.profiles.length,
    skills: library?.skills.length,
    machines: snapshot?.hosts.filter((h) => !h.removed).length,
    credentials: credentials?.credentials.length,
    members: people?.users.length,
  }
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

// PrimaryNav picks an area: the mark, the areas in four groups, each with
// its icon and how many objects it holds, and the person signed in. The
// area that is open is filled and semibold, never inverted. Collapsed, it is
// a rail of icons; the groups are then told apart by space alone.
// useRail tells whether the primary navigation is a rail: as someone chose,
// and always on a tablet, where the content needs the room.
export function useRail(): boolean {
  const { layout } = useLayout()
  const wide = useMedia("(min-width: 1024px)")
  return layout.rail || !wide
}

export function PrimaryNav() {
  const { user } = useAuth()
  const { set } = useLayout()
  const [location] = useLocation()
  const admin = user?.role === "admin"
  const counts = useCounts(admin)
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
        {primaryNav(admin).map((g) => (
          <div key={g.label} role="group" aria-label={g.label} className="flex flex-col gap-px">
            {!rail && <h2 className="label px-3.5 py-1.5">{g.label}</h2>}
            {g.areas.map((a) => (
              <AreaLink key={a.id} href={a.href} title={a.title} Icon={areaIcons[a.id]} on={open === a.id} count={counts[a.id]} rail={rail} />
            ))}
          </div>
        ))}
      </nav>

      <div className={cn("flex shrink-0 gap-1 py-3", rail ? "flex-col items-center px-1.5" : "items-center px-2.5")}>
        {rail && wide && toggle}
        <UserMenu rail={rail} />
        {!rail && toggle}
      </div>
    </aside>
  )
}
