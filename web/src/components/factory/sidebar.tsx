import { Link, useLocation } from "wouter"
import { useTheme } from "next-themes"
import { SlidersHorizontalIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { useHosts } from "@/hooks/use-hosts"
import { useLayout } from "@/hooks/use-layout"
import { useAuth } from "@/hooks/use-auth"
import { usePolled, useRuns } from "@/hooks/use-run"
import { api } from "@/lib/api"
import { areaOf, primaryNav, type AreaId } from "@/lib/nav"
import { cn } from "@/lib/utils"

import { areaIcons } from "./area-icon"
import { Avatar, Segmented } from "./bits"
import { Mark } from "./glyph"

function UserMenu() {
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
          className="flex h-9 min-w-0 flex-1 cursor-pointer items-center gap-2.5 rounded-full pr-3 pl-1.5 text-left transition-colors duration-(--duration-quick) hover:bg-sidebar-accent aria-expanded:bg-sidebar-accent"
        >
          <Avatar name={owner} className="size-6.5 bg-secondary text-[11px]" />
          <span className="min-w-0 flex-1 truncate text-sm">{owner}</span>
          <SlidersHorizontalIcon aria-hidden className="size-4 shrink-0 text-muted-foreground" />
        </button>
      </PopoverTrigger>
      <PopoverContent side="top" align="start" className="w-72">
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
function useCounts(admin: boolean): Partial<Record<AreaId, number>> {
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

// PrimaryNav picks an area: the mark, the areas in four groups, each with
// its icon and how many objects it holds, and the person signed in. The
// area that is open is filled and semibold, never inverted.
export function PrimaryNav() {
  const { user } = useAuth()
  const [location] = useLocation()
  const admin = user?.role === "admin"
  const counts = useCounts(admin)
  const open = areaOf(location)
  return (
    <aside aria-label="Primary" className="flex w-(--w-nav) shrink-0 flex-col bg-sidebar text-sidebar-foreground">
      <Link href="/" aria-label="Overview" className="flex h-14 shrink-0 items-center gap-2.5 px-4">
        <Mark className="size-5.5" />
        <span className="truncate font-semibold text-[15px]">Factory</span>
      </Link>

      <nav aria-label="Areas" className="flex min-h-0 flex-1 flex-col gap-4.5 overflow-y-auto px-2 py-1">
        {primaryNav(admin).map((g) => (
          <div key={g.label} className="flex flex-col gap-px">
            <h2 className="label px-3.5 py-1.5">{g.label}</h2>
            {g.areas.map((a) => {
              const Icon = areaIcons[a.id]
              const on = open === a.id
              const count = counts[a.id]
              return (
                <Link
                  key={a.id}
                  href={a.href}
                  aria-current={on ? "page" : undefined}
                  className={cn(
                    "flex h-8.5 items-center gap-2.5 rounded-full px-3.5 transition-colors duration-(--duration-quick) hover:bg-sidebar-accent",
                    on && "bg-sidebar-accent font-semibold",
                  )}
                >
                  <Icon className="size-4 shrink-0" />
                  <span className="min-w-0 flex-1 truncate">{a.title}</span>
                  {count !== undefined && <span className="font-normal text-[12.5px] text-dim tnum">{count}</span>}
                </Link>
              )
            })}
          </div>
        ))}
      </nav>

      <div className="flex shrink-0 px-2.5 py-3">
        <UserMenu />
      </div>
    </aside>
  )
}
