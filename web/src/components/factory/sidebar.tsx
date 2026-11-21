import { useEffect, useState, type ReactNode } from "react"
import { Link, useLocation, useRoute } from "wouter"
import { useTheme } from "next-themes"
import { CaretUpDownIcon, HouseIcon, ListIcon, MagnifyingGlassIcon, PlusIcon, SlidersHorizontalIcon } from "@phosphor-icons/react"

import { Command, CommandDialog, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "@/components/ui/command"
import { Button } from "@/components/ui/button"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { useLayout } from "@/hooks/use-layout"
import { useAuth } from "@/hooks/use-auth"
import { useRuns } from "@/hooks/use-run"
import type { Catalog, Run } from "@/lib/api"
import { bucket, viewState } from "@/lib/states"
import { cn } from "@/lib/utils"

import { Avatar, Count, Kbd, Ring, Segmented } from "./bits"
import { useUsage, type UsageWindow } from "./credentials-page"
import { resetsAt, runTitle } from "./format"
import { Mark, StateGlyph } from "./glyph"
import { VersionButton } from "./version"

const navRow =
  "flex h-(--row-h-compact) w-full cursor-pointer items-center gap-2.5 rounded-full px-3 font-medium text-muted-foreground transition-colors duration-(--duration-quick) hover:bg-sidebar-accent hover:text-sidebar-accent-foreground"
const navOn = "bg-sidebar-accent text-sidebar-accent-foreground"

function NavLink({ href, icon, label, active }: { href: string; icon: ReactNode; label: string; active: boolean }) {
  return (
    <Link href={href} className={cn(navRow, active && navOn)} aria-current={active ? "page" : undefined}>
      {icon}
      <span className="flex-1">{label}</span>
    </Link>
  )
}

function RunLink({ run, active }: { run: Run; active: boolean }) {
  return (
    <Link href={`/runs/${run.id}`} className={cn(navRow, "animate-enter font-normal", active && navOn)}>
      <StateGlyph state={viewState(run)} />
      <span className="flex-1 truncate text-sidebar-foreground">{runTitle(run)}</span>
    </Link>
  )
}

export function newRun(navigate: (to: string) => void) {
  navigate("/")
  // Home focuses its composer; it may already be open.
  requestAnimationFrame(() => window.dispatchEvent(new Event("factory:new-run")))
}

// Usage shows the subscription's windows, as on the home page.
function Usage({ catalog }: { catalog?: Catalog }) {
  const { five, week } = useUsage(catalog)
  const rows = [
    five && { label: "of 5 hours", ...five },
    week && { label: "of this week", ...week },
  ].filter(Boolean) as ({ label: string } & UsageWindow)[]
  if (rows.length === 0) return null
  return (
    <div className="flex animate-enter flex-col gap-2.5 rounded-lg bg-sidebar-accent p-3.5">
      {rows.map((r) => {
        const p = Math.round((r.utilization ?? 0) * 100)
        return (
          <div key={r.label} className="flex items-center gap-2.5">
            <Ring value={p} />
            <div className="flex min-w-0 flex-col">
              <span className="font-medium text-sm tnum">
                {p}% <span className="font-normal text-muted-foreground">{r.label}</span>
              </span>
              {(r.full || r.resetsAt) && (
                <span className="text-muted-foreground text-xs tnum">{[r.full && "used up", r.resetsAt && `resets ${resetsAt(r.resetsAt)}`].filter(Boolean).join(" · ")}</span>
              )}
            </div>
          </div>
        )
      })}
    </div>
  )
}

function UserMenu() {
  const { user, signOut } = useAuth()
  const owner = user?.name ?? ""
  const { theme, setTheme } = useTheme()
  const { layout, set, reset } = useLayout()
  return (
    <Popover>
      <PopoverTrigger asChild>
        <button type="button" className={cn(navRow, "-mt-2 h-10")}>
          <Avatar name={owner} />
          <span className="flex-1 truncate text-left text-sidebar-foreground">{owner}</span>
          <CaretUpDownIcon weight="bold" className="size-3.5" />
        </button>
      </PopoverTrigger>
      <PopoverContent side="top" align="start" className="w-72">
        <div className="flex items-center gap-2">
          <span className="min-w-0 flex-1 truncate text-sm">
            Signed in as <span className="font-medium">{owner}</span>
            {user?.role === "admin" && <span className="text-muted-foreground"> · admin</span>}
          </span>
          <Button variant="ghost" size="sm" asChild><Link href="/settings/account">Account</Link></Button>
          <Button variant="ghost" size="sm" onClick={signOut}>Sign out</Button>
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
        <div className="flex flex-col gap-1.5">
          <span className="font-medium text-muted-foreground text-sm">Content width</span>
          <Segmented
            label="Content width"
            value={layout.width}
            onChange={(width) => set({ width })}
            options={[
              { value: "narrow", label: "Narrow" },
              { value: "wide", label: "Wide" },
              { value: "full", label: "Full" },
            ]}
          />
        </div>
        <p className="text-muted-foreground text-xs">
          Drag the edges of the sidebar and the workspace to resize them. Saved in this browser for {owner || "you"}.
        </p>
        <Button variant="ghost" size="sm" className="-ml-3 self-start" onClick={reset}>Reset layout</Button>
      </PopoverContent>
    </Popover>
  )
}

function Search({ open, onOpenChange, runs }: { open: boolean; onOpenChange: (o: boolean) => void; runs: Run[] }) {
  const [, navigate] = useLocation()
  const go = (to: string) => {
    onOpenChange(false)
    navigate(to)
  }
  return (
    <CommandDialog open={open} onOpenChange={onOpenChange} title="Search" description="Find a run or a page">
      <Command>
        <CommandInput placeholder="Search runs and pages" />
        <CommandList>
          <CommandEmpty>Nothing found.</CommandEmpty>
          <CommandGroup heading="Runs">
            {runs.map((r) => (
              <CommandItem key={r.id} value={`${runTitle(r)} ${r.id} ${r.owner}`} onSelect={() => go(`/runs/${r.id}`)}>
                <StateGlyph state={viewState(r)} />
                <span className="truncate">{runTitle(r)}</span>
              </CommandItem>
            ))}
          </CommandGroup>
          <CommandGroup heading="Pages">
            <CommandItem onSelect={() => go("/")}>Home</CommandItem>
            <CommandItem onSelect={() => go("/runs")}>Runs</CommandItem>
            <CommandItem onSelect={() => go("/settings/hosts")}>Hosts</CommandItem>
            <CommandItem onSelect={() => go("/settings/sandboxes")}>Sandboxes and runs</CommandItem>
            <CommandItem onSelect={() => go("/settings/lifetimes")}>Lifetime defaults</CommandItem>
            <CommandItem onSelect={() => go("/settings/server")}>Server and network</CommandItem>
          </CommandGroup>
        </CommandList>
      </Command>
    </CommandDialog>
  )
}

// Sidebar: mark, search and new run; navigation; the runs that need the
// user; up to three working runs; usage and the user at the bottom.
// Resting and ended runs live on the Runs page.
export function Sidebar({ catalog, width }: { catalog?: Catalog; width: number }) {
  const { data: runs } = useRuns()
  const [location, navigate] = useLocation()
  const [, params] = useRoute("/runs/:id")
  const [searching, setSearching] = useState(false)
  const sorted = (runs ?? []).slice().sort((a, b) => b.updated.localeCompare(a.updated))
  const needs = sorted.filter((r) => bucket(r) === "needs-you")
  const working = sorted.filter((r) => bucket(r) === "working")

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault()
        setSearching((s) => !s)
      }
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  }, [])

  const section = (path: string) => (path === "/" ? location === "/" : location.startsWith(path))

  return (
    <aside aria-label="Primary" style={{ width }} className="flex shrink-0 flex-col gap-4.5 overflow-y-auto bg-sidebar pt-3.5 pr-0.5 pb-2.5 pl-2.5 text-sidebar-foreground">
      <div className="flex h-9 items-center gap-2 pl-2">
        <Link href="/" aria-label="Home" className="inline-flex shrink-0 rounded-full">
          <Mark />
        </Link>
        <button
          type="button"
          onClick={() => setSearching(true)}
          className="flex h-8 min-w-0 flex-1 cursor-pointer items-center gap-2 rounded-full bg-sidebar-accent pr-2 pl-3 text-muted-foreground hover:text-sidebar-accent-foreground"
        >
          <MagnifyingGlassIcon weight="bold" className="size-3.5" />
          <span className="flex-1 text-left">Search</span>
          <Kbd>⌘K</Kbd>
        </button>
        <button
          type="button"
          aria-label="New run"
          onClick={() => newRun(navigate)}
          className="inline-flex size-8 shrink-0 cursor-pointer items-center justify-center rounded-full bg-primary text-primary-foreground hover:opacity-88"
        >
          <PlusIcon weight="bold" className="size-4" />
        </button>
      </div>

      <nav className="flex flex-col gap-0.5">
        <NavLink href="/" label="Home" active={section("/")} icon={<HouseIcon weight="fill" className="size-4" />} />
        <NavLink href="/runs" label="Runs" active={location === "/runs"} icon={<ListIcon weight="bold" className="size-4" />} />
        <NavLink href="/settings" label="Settings" active={section("/settings")} icon={<SlidersHorizontalIcon weight="bold" className="size-4" />} />
      </nav>

      {needs.length > 0 && (
        <div className="flex flex-col gap-0.5">
          <div className="flex h-7 items-center gap-2 px-3">
            <span className="flex-1 font-medium text-muted-foreground text-sm">Needs you</span>
            <Count n={needs.length} />
          </div>
          {needs.map((r) => <RunLink key={r.id} run={r} active={params?.id === r.id} />)}
        </div>
      )}

      <div className="flex flex-col gap-0.5">
        {working.length > 0 && (
          <>
            <div className="flex h-7 items-center px-3">
              <span className="font-medium text-muted-foreground text-sm">Working</span>
            </div>
            {working.slice(0, 3).map((r) => <RunLink key={r.id} run={r} active={params?.id === r.id} />)}
          </>
        )}
        <Link href="/runs" className={cn(navRow, "font-normal")}>
          <span className="w-4" />
          <span className="flex-1">All runs</span>
          <span className="text-xs tnum">{runs?.length ?? ""}</span>
        </Link>
      </div>

      <span className="flex-1" />
      <Usage catalog={catalog} />
      <div className="flex items-center gap-1">
        <div className="min-w-0 flex-1">
          <UserMenu />
        </div>
        <VersionButton />
      </div>
      <Search open={searching} onOpenChange={setSearching} runs={sorted} />
    </aside>
  )
}
