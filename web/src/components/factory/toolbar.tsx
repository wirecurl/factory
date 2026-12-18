import { useEffect, useState } from "react"
import { Link, useLocation } from "wouter"
import { BellIcon, ChevronLeftIcon, ChevronRightIcon, FoldersIcon, PanelLeftIcon, SearchIcon, SquarePenIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Command, CommandDialog, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "@/components/ui/command"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { useAuth } from "@/hooks/use-auth"
import { useHosts } from "@/hooks/use-hosts"
import { useLayout } from "@/hooks/use-layout"
import { usePolled, useProjects, useRuns } from "@/hooks/use-run"
import { api, type Run } from "@/lib/api"
import { mod } from "@/lib/keys"
import { listedIn } from "@/lib/run-groups"
import { newRun } from "@/lib/intents"
import { crumbs, needsHref, noProjectHref, type Crumb } from "@/lib/nav"
import { settingsNav } from "@/lib/settings-nav"
import { since } from "@/lib/since"
import { bucket, viewState } from "@/lib/states"
import { cn } from "@/lib/utils"

import { areaIcons } from "./area-icon"
import { IconButton } from "./bits"
import { runTitle } from "./format"
import { StateGlyph, StateMark } from "./glyph"

// typing says whether a key goes into something that takes text.
function typing(e: KeyboardEvent): boolean {
  const el = e.target as HTMLElement | null
  return !!el && (el.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(el.tagName))
}

export function Search({ open, onOpenChange, runs }: { open: boolean; onOpenChange: (o: boolean) => void; runs: Run[] }) {
  const [, navigate] = useLocation()
  const { data: projects } = useProjects()
  const { user } = useAuth()
  const go = (to: string) => {
    onOpenChange(false)
    navigate(to)
  }
  return (
    <CommandDialog open={open} onOpenChange={onOpenChange} title="Search" description="Find a run, a project or a page">
      <Command>
        <CommandInput placeholder="Search runs, projects and pages" />
        <CommandList>
          <CommandEmpty>Nothing found.</CommandEmpty>
          <CommandGroup heading="Runs">
            {runs.map((r) => (
              <CommandItem key={r.id} value={`${runTitle(r)} ${r.id} ${r.owner} ${r.repo?.name ?? ""}`} onSelect={() => go(`/runs/${r.id}`)}>
                <StateGlyph state={viewState(r)} />
                <span className="truncate">{runTitle(r)}</span>
              </CommandItem>
            ))}
          </CommandGroup>
          <CommandGroup heading="Projects">
            {(projects ?? []).map((p) => (
              <CommandItem key={p.id} value={`${p.name} ${p.id} ${p.repo?.name ?? ""}`} onSelect={() => go(`/projects/${p.id}`)}>
                <FoldersIcon />
                <span className="truncate">{p.name}</span>
              </CommandItem>
            ))}
            <CommandItem value="No project" onSelect={() => go(noProjectHref)}>No project</CommandItem>
          </CommandGroup>
          <CommandGroup heading="Pages">
            <CommandItem onSelect={() => go("/")}>Home</CommandItem>
            <CommandItem onSelect={() => go(needsHref)}>Needs you</CommandItem>
            <CommandItem onSelect={() => go("/projects")}>Projects</CommandItem>
            <CommandItem value="All runs table" onSelect={() => go("/runs")}>All runs</CommandItem>
          </CommandGroup>
          {settingsNav(user?.role === "admin").map((g) => (
            <CommandGroup key={g.label} heading={`Settings · ${g.label}`}>
              {g.links.map((l) => (
                <CommandItem key={l.href} value={`${l.title} ${l.words ?? ""}`} onSelect={() => go(l.href)}>{l.title}</CommandItem>
              ))}
            </CommandGroup>
          ))}
        </CommandList>
      </Command>
    </CommandDialog>
  )
}

// Requests is the bell: the runs that wait for an answer, one click away
// from every page. It only shows while there are any, with a dot.
function Requests({ runs }: { runs: Run[] }) {
  const [open, setOpen] = useState(false)
  if (runs.length === 0) return null
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <IconButton label={`${runs.length} ${runs.length === 1 ? "run needs" : "runs need"} you`} className="relative">
          <BellIcon />
          <span aria-hidden className="absolute top-1 right-1 size-2 rounded-full bg-foreground shadow-[0_0_0_2px_var(--background)]" />
        </IconButton>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-80 gap-0 p-1.5">
        <span className="label px-3 pt-2 pb-1">Needs you</span>
        {runs.map((r) => (
          <Link key={r.id} href={`/runs/${r.id}`} onClick={() => setOpen(false)} className="flex items-start gap-2.5 rounded-[10px] px-3 py-1.75 hover:bg-accent">
            <StateMark state={viewState(r)} className="text-foreground" />
            <span className="min-w-0 flex-1 truncate font-semibold">{runTitle(r)}</span>
            <span className="shrink-0 text-dim text-xs leading-5 tnum">{since(r.updated)}</span>
          </Link>
        ))}
      </PopoverContent>
    </Popover>
  )
}

// Breadcrumb says where this page is: the area with its icon from the
// navigation, then the page or object, the current one in ink. The steps
// before it are links with a quiet hover; a run shows its state.
function Breadcrumb({ path, runs }: { path: Crumb[]; runs: Run[] }) {
  return (
    <nav aria-label="Breadcrumb" className="flex min-w-0 flex-1">
      <ol className="flex min-w-0 items-center gap-0.5 text-sm">
        {path.map((c, i) => {
          const last = i === path.length - 1
          const Icon = c.area && areaIcons[c.area]
          const run = c.id ? runs.find((r) => r.id === c.id) : undefined
          const body = (
            <>
              {Icon && <Icon className="size-4 shrink-0" />}
              {run && <StateGlyph state={viewState(run)} />}
              <span className="truncate">{c.title}</span>
            </>
          )
          const step = "flex h-7 min-w-0 items-center gap-1.5 rounded-lg px-2"
          return (
            <li key={i} className={cn("flex min-w-0 items-center gap-0.5", !last && "shrink-0 @max-3xl:hidden")}>
              {i > 0 && <ChevronRightIcon aria-hidden className="size-3.5 shrink-0 text-dim @max-3xl:hidden" />}
              {c.href && !last ? (
                <Link href={c.href} className={cn(step, "text-muted-foreground transition-colors duration-(--duration-quick) hover:bg-accent hover:text-foreground")}>
                  {body}
                </Link>
              ) : (
                <span aria-current={last ? "page" : undefined} className={cn(step, "font-medium text-foreground")}>
                  {body}
                </span>
              )}
            </li>
          )
        })}
      </ol>
    </nav>
  )
}

// Toolbar tops the content: hide the navigation, go back and forward, where
// this page is, the page's own actions, and on the right search, what waits
// for the user and the one filled button, a new run.
export function Toolbar({ onSlot }: { onSlot: (el: HTMLElement | null) => void }) {
  const { data: runs } = useRuns()
  const { data: projects } = useProjects()
  const [location, navigate] = useLocation()
  const { snapshot } = useHosts()
  // only asked for while a profile is open, to name it in the path
  const onProfile = /^\/settings\/profiles\/[^/]+$/.test(location)
  const { data: profiles } = usePolled(() => (onProfile ? api.profiles() : Promise.resolve(undefined)), 30000, [onProfile])
  const { layout, set } = useLayout()
  const [searching, setSearching] = useState(false)
  const all = runs ?? []

  useEffect(() => {
    const onSearch = () => setSearching(true)
    window.addEventListener("factory:search", onSearch)
    return () => window.removeEventListener("factory:search", onSearch)
  }, [])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key.toLowerCase() === "c" && !e.metaKey && !e.ctrlKey && !e.altKey && !e.shiftKey && !typing(e) && !document.querySelector("[role=dialog]")) {
        e.preventDefault()
        newRun(navigate, location)
        return
      }
      if (!mod(e) || e.altKey || e.shiftKey) return
      const key = e.key.toLowerCase()
      if (key === "k") {
        e.preventDefault()
        setSearching((s) => !s)
      } else if (key === "b") {
        e.preventDefault()
        set({ navOpen: !layout.navOpen })
      } else if (key === "[" || key === "]") {
        e.preventDefault()
        if (key === "[") window.history.back()
        else window.history.forward()
      }
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  }, [layout.navOpen, set, navigate, location])

  // The object that is open is named by what it is called, not by its id.
  const names = (id: string) => {
    const run = all.find((r) => r.id === id)
    return run
      ? runTitle(run)
      : (projects?.find((p) => p.id === id)?.name ?? snapshot?.hosts.find((h) => h.id === id)?.name ?? profiles?.profiles.find((p) => p.id === id)?.name)
  }
  const path = crumbs(location, names, (id) => {
    const run = all.find((r) => r.id === id)
    return run && listedIn(run, (p) => !!projects?.some((x) => x.id === p))
  })
  return (
    <header className="@container flex h-13 shrink-0 items-center gap-1 pr-4 pl-3">
      <IconButton label={layout.navOpen ? "Hide navigation" : "Show navigation"} keys="⌘B" onClick={() => set({ navOpen: !layout.navOpen })}><PanelLeftIcon /></IconButton>
      {/* A narrow toolbar keeps its room for the page's name and actions. */}
      <IconButton label="Back" keys="⌘[" className="@max-3xl:hidden" onClick={() => window.history.back()}><ChevronLeftIcon /></IconButton>
      <IconButton label="Forward" keys="⌘]" className="@max-3xl:hidden" onClick={() => window.history.forward()}><ChevronRightIcon /></IconButton>
      <span aria-hidden className="mx-2 h-4 w-px shrink-0 bg-border" />
      <Breadcrumb path={path} runs={all} />
      <div ref={onSlot} className="ml-2 flex shrink-0 items-center empty:hidden" />
      <span aria-hidden className="mx-2 h-4 w-px shrink-0 bg-border [div:empty+&]:hidden" />
      <IconButton label="Search" keys="⌘K" onClick={() => setSearching(true)}><SearchIcon /></IconButton>
      <Requests runs={all.filter((r) => bucket(r) === "needs-you").sort((a, b) => b.updated.localeCompare(a.updated))} />
      <Tooltip>
        <TooltipTrigger asChild>
          <Button size="icon" aria-label="New run" className="ml-1.5 rounded-full" onClick={() => newRun(navigate, location)}><SquarePenIcon /></Button>
        </TooltipTrigger>
        <TooltipContent sideOffset={6}>New run</TooltipContent>
      </Tooltip>
      <Search open={searching} onOpenChange={setSearching} runs={all.slice().sort((a, b) => b.updated.localeCompare(a.updated))} />
    </header>
  )
}
