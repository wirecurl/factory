import { useEffect, useLayoutEffect, useRef, useState, type CSSProperties, type ReactNode, type TouchEvent } from "react"
import { Link, useLocation } from "wouter"
import { useTheme } from "next-themes"
import {
  BrushCleaningIcon, ChevronLeftIcon, ChevronRightIcon, ClockIcon, EllipsisIcon, ExternalLinkIcon, PlugIcon,
  SearchIcon, ServerCogIcon, ShieldIcon, SquarePenIcon, UserRoundIcon,
} from "lucide-react"

import { Button } from "@/components/ui/button"
import { useAuth } from "@/hooks/use-auth"
import { useHosts } from "@/hooks/use-hosts"
import { useStandalone } from "@/hooks/use-media"
import { usePolled, useRuns } from "@/hooks/use-run"
import { api } from "@/lib/api"
import { areaOf, pageTitle, parentOf, stepBetween, tabOf, tabs, type AreaId, type Step, type Tab } from "@/lib/nav"
import { settingsNav } from "@/lib/settings-nav"
import { bucket, viewState } from "@/lib/states"
import { cn } from "@/lib/utils"

import { areaIcons } from "./area-icon"
import { Avatar, IconButton, Segmented } from "./bits"
import { runTitle } from "./format"
import { StateGlyph } from "./glyph"
import { useCounts } from "./sidebar"
import { newRun, Search } from "./toolbar"
import { VersionButton } from "./version"

// The phone layout. There is room for one column only, so the navigations
// give way to what a phone app has: a bar at the top with the way back and
// the page's name, the page, and tabs at the bottom. A list leads to its
// objects as a stack, and each tab keeps the page that was open in it.

const tabIcons: Record<Tab, (typeof areaIcons)[AreaId]> = {
  overview: areaIcons.overview,
  runs: areaIcons.runs,
  machines: areaIcons.machines,
  profiles: areaIcons.profiles,
  more: EllipsisIcon,
}

// useKeyboard tells whether the on-screen keyboard is up: something that
// takes text has the focus, and the visible part of the page has shrunk.
// The tabs then make way, as they do in a phone's own apps.
function useKeyboard(): boolean {
  const [up, setUp] = useState(false)
  useEffect(() => {
    const vv = window.visualViewport
    let tallest = vv?.height ?? window.innerHeight
    const typing = () => {
      const el = document.activeElement as HTMLElement | null
      if (!el) return false
      if (el.isContentEditable || el.tagName === "TEXTAREA") return true
      return el.tagName === "INPUT" && !["checkbox", "radio", "button", "submit", "range", "file", "color"].includes((el as HTMLInputElement).type)
    }
    const check = () => {
      const h = vv?.height ?? window.innerHeight
      tallest = Math.max(tallest, h)
      setUp(typing() && h < tallest - 120)
    }
    // Focus moves from one field to the next through nothing; wait for it.
    let timer: ReturnType<typeof setTimeout> | undefined
    const left = () => {
      clearTimeout(timer)
      timer = setTimeout(check, 50)
    }
    vv?.addEventListener("resize", check)
    window.addEventListener("resize", check)
    document.addEventListener("focusin", check)
    document.addEventListener("focusout", left)
    return () => {
      clearTimeout(timer)
      vv?.removeEventListener("resize", check)
      window.removeEventListener("resize", check)
      document.removeEventListener("focusin", check)
      document.removeEventListener("focusout", left)
    }
  }, [])
  return up
}

// TopBar leads back to the list the page belongs to and names the page.
// A page that carries its title large at its top lets the bar show it only
// once that title has scrolled away.
function TopBar({ scrolled, onBack }: { scrolled: boolean; onBack?: () => void }) {
  const [location, navigate] = useLocation()
  const { data: runs } = useRuns()
  const { snapshot } = useHosts()
  const onProfile = /^\/settings\/profiles\/[^/]+$/.test(location)
  const { data: profiles } = usePolled(() => (onProfile ? api.profiles() : Promise.resolve(undefined)), 30000, [onProfile])
  const [searching, setSearching] = useState(false)
  const all = runs ?? []
  const runId = /^\/runs\/([^/]+)/.exec(location)?.[1]
  const run = runId ? all.find((r) => r.id === runId) : undefined
  const names = (id: string) => {
    const r = all.find((x) => x.id === id)
    return r ? runTitle(r) : (snapshot?.hosts.find((h) => h.id === id)?.name ?? profiles?.profiles.find((p) => p.id === id)?.name)
  }
  const title = pageTitle(location, names)
  // A run has no large title of its own on a phone; its bar names it.
  const named = !!runId || scrolled
  return (
    <header
      className={cn(
        "sticky top-0 z-30 flex shrink-0 select-none items-center gap-1 pt-safe pr-2 transition-colors duration-(--duration-base)",
        onBack ? "pl-1" : "pl-4",
        scrolled ? "bg-nav2" : "bg-background",
      )}
    >
      <div className="flex h-13 min-w-0 flex-1 items-center gap-1">
        {onBack && (
          <IconButton label="Back" className="size-10 shrink-0 rounded-full [&_svg]:size-5.5" onClick={onBack}>
            <ChevronLeftIcon />
          </IconButton>
        )}
        <div
          aria-hidden={!named}
          className={cn(
            "flex min-w-0 flex-1 items-center gap-2 transition-opacity duration-(--duration-base)",
            named ? "opacity-100" : "opacity-0",
          )}
        >
          {run && <StateGlyph state={viewState(run)} />}
          <span className="truncate font-semibold text-[17px] tracking-[-.01em]">{title}</span>
        </div>
        <IconButton label="Search" className="size-10 shrink-0 rounded-full [&_svg]:size-5" onClick={() => setSearching(true)}>
          <SearchIcon />
        </IconButton>
        {location !== "/" && !runId && (
          <Button size="icon" aria-label="New run" className="ml-1 size-9 shrink-0 rounded-full" onClick={() => newRun(navigate)}>
            <SquarePenIcon />
          </Button>
        )}
      </div>
      <Search open={searching} onOpenChange={setSearching} runs={all.slice().sort((a, b) => b.updated.localeCompare(a.updated))} />
    </header>
  )
}

// TabBar holds the areas used on the go and More. A tab goes back to the
// page that was open in it; tapped again, to its own page. Runs carries a
// dot while a run waits for an answer.
function TabBar({ last }: { last: Partial<Record<Tab, string>> }) {
  const [location] = useLocation()
  const { data: runs } = useRuns()
  const current = tabOf(location)
  const waiting = (runs ?? []).some((r) => bucket(r) === "needs-you")
  return (
    <nav aria-label="Tabs" className="sticky bottom-0 z-30 grid h-(--dock) shrink-0 select-none grid-cols-5 bg-sidebar px-1 pb-safe text-sidebar-foreground">
      {tabs.map((t) => {
        const on = current === t.id
        const Icon = tabIcons[t.id]
        const href = on ? t.href : (last[t.id] ?? t.href)
        return (
          <Link
            key={t.id}
            href={href}
            aria-current={on ? "page" : undefined}
            aria-label={t.id === "runs" && waiting ? "Runs, a run needs you" : t.title}
            className={cn(
              "group/tab flex h-14 flex-col items-center justify-center gap-1 text-[10.5px] leading-none transition-colors duration-(--duration-quick)",
              on ? "font-semibold text-foreground" : "font-medium text-dim",
            )}
          >
            <span
              className={cn(
                "relative flex h-7 w-14 items-center justify-center rounded-full transition-[background-color,scale] duration-(--duration-quick) group-active/tab:scale-90",
                on && "bg-sidebar-accent",
              )}
            >
              <Icon className="size-5.5" />
              {t.id === "runs" && waiting && (
                <span aria-hidden className="absolute top-0.5 right-3 size-2 rounded-full bg-foreground shadow-[0_0_0_2px_var(--sidebar)]" />
              )}
            </span>
            {t.title}
          </Link>
        )
      })}
    </nav>
  )
}

// The marks of the settings pages that are no area of their own.
const pageIcons: Record<string, (typeof areaIcons)[AreaId]> = {
  "/settings/lifetimes": ClockIcon,
  "/settings/cleanup": BrushCleaningIcon,
  "/settings/domains": ShieldIcon,
  "/settings/integrations": PlugIcon,
  "/settings/server": ServerCogIcon,
  "/settings/account": UserRoundIcon,
}

function MoreRow({ href, title, icon, count, external }: { href: string; title: string; icon?: ReactNode; count?: number; external?: boolean }) {
  const className = "flex min-h-12 items-center gap-3.5 px-4 py-2.5 transition-colors duration-(--duration-quick) active:bg-accent"
  const body = (
    <>
      {icon && <span aria-hidden className="flex shrink-0 text-muted-foreground [&_svg]:size-5">{icon}</span>}
      <span className="min-w-0 flex-1 truncate">{title}</span>
      {count !== undefined && <span className="text-dim text-sm tnum">{count}</span>}
      {external ? <ExternalLinkIcon aria-hidden className="size-4 shrink-0 text-dim" /> : <ChevronRightIcon aria-hidden className="size-4.5 shrink-0 text-dim" />}
    </>
  )
  if (external) return <a href={href} target="_blank" rel="noreferrer" className={className}>{body}</a>
  return <Link href={href} className={className}>{body}</Link>
}

function MoreGroup({ label, children }: { label?: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-1.5">
      {label && <h2 className="label px-4">{label}</h2>}
      <div className="flex flex-col overflow-hidden rounded-box bg-card py-1">{children}</div>
    </section>
  )
}

// MorePage is the last tab: who is signed in, every page that has no tab of
// its own, the appearance, and which Factory this is.
export function MorePage() {
  const { user, signOut } = useAuth()
  const { theme, setTheme } = useTheme()
  const { connected } = useHosts()
  const admin = user?.role === "admin"
  const counts = useCounts(admin)
  const owner = user?.name ?? ""
  const tabbed = new Set(tabs.map((t) => t.href))
  const groups = settingsNav(admin)
    .map((g) => ({ ...g, links: g.links.filter((l) => !tabbed.has(l.href)) }))
    .filter((g) => g.links.length > 0)
  return (
    <div className="flex flex-1 flex-col">
      <div className="mx-auto flex w-full max-w-xl flex-col gap-6 px-4 pt-1 pb-8">
        <h1 className="px-1 font-semibold text-[28px] leading-9 tracking-[-.01em]">More</h1>
        <Link href="/settings/account" className="flex items-center gap-3.5 rounded-box bg-card px-4 py-3.5 transition-colors duration-(--duration-quick) active:bg-accent">
          <Avatar name={owner} className="size-11 bg-secondary text-sm" />
          <span className="flex min-w-0 flex-1 flex-col">
            <span className="truncate font-semibold text-[17px]">{owner}</span>
            <span className="truncate text-muted-foreground text-sm">{admin ? "Admin" : "Member"} · Passkeys and API keys</span>
          </span>
          <ChevronRightIcon aria-hidden className="size-4.5 shrink-0 text-dim" />
        </Link>
        {groups.map((g) => (
          <MoreGroup key={g.label} label={g.label}>
            {g.links.map((l) => {
              const area = areaOf(l.href)
              const Icon = area !== "settings" && area !== "overview" ? areaIcons[area] : pageIcons[l.href]
              return <MoreRow key={l.href} href={l.href} title={l.title} icon={Icon && <Icon />} count={area !== "settings" ? counts[area] : undefined} />
            })}
          </MoreGroup>
        ))}
        <MoreGroup label="Help">
          <MoreRow href="/docs/" external title="Documentation" />
        </MoreGroup>
        <section className="flex flex-col gap-2">
          <h2 className="label px-4">Appearance</h2>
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
        </section>
        <div className="flex flex-col items-center gap-3 pt-2">
          <Button variant="secondary" size="lg" className="w-full" onClick={signOut}>Sign out</Button>
          <p className={cn("flex items-center gap-2 text-xs text-dim tnum", !connected && "font-semibold text-foreground")}>
            <span aria-hidden className={cn("size-1.5 rounded-full", connected ? "bg-dim" : "shadow-[inset_0_0_0_1px_currentColor]")} />
            {connected ? "Connected to" : "Not connected to"} {window.location.host}
            <span>·</span>
            <VersionButton />
          </p>
        </div>
      </div>
    </div>
  )
}

// PhoneShell lays the app out for a phone: the bar at the top, the page,
// and the tabs. A run is a conversation, which has its composer at the
// bottom, so it covers the tabs, as do the keyboard and its text field.
export function PhoneShell({ page, children }: { page: string; children: ReactNode }) {
  const [location, navigate] = useLocation()
  const standalone = useStandalone()
  const keyboard = useKeyboard()
  const [scrolled, setScrolled] = useState(false)
  // The page that was open in each tab, for the tab to return to.
  const [last, setLast] = useState<Partial<Record<Tab, string>>>({})
  // Where one came from, and so how the page comes in: a page deeper in
  // the same tab slides in from the right, one higher from the left, and
  // another tab only fades in.
  const [nav, setNav] = useState<{ at: string; previous?: string; step: Step }>({ at: location, step: "switch" })
  if (nav.at !== location) {
    setNav({ at: location, previous: nav.at, step: stepBetween(nav.at, location) })
    setScrolled(false)
    setLast({ ...last, [tabOf(location)]: location })
  }

  const parent = parentOf(location)
  // Back returns to where one came from when that is the list; from a link
  // that led straight here, it opens the list.
  const back = parent
    ? () => (nav.previous === parent ? window.history.back() : navigate(parent))
    : undefined

  // A conversation keeps the screen's height: it scrolls inside, held to
  // its newest message, above the composer. Every other page scrolls as the
  // document, so that the browser can tuck its own bars away as one reads.
  const conversation = location.startsWith("/runs/")

  // The bar shows the page's name once its large title has scrolled away.
  // Where one was on each page is kept: going back, or to another tab,
  // returns there, and a page one goes deeper to starts at its top.
  const positions = useRef(new Map<string, number>())
  useLayoutEffect(() => {
    window.scrollTo(0, nav.step === "push" ? 0 : (positions.current.get(location) ?? 0))
  }, [location, nav.step])
  useEffect(() => {
    const onScroll = () => {
      positions.current.set(location, window.scrollY)
      setScrolled(window.scrollY > 44)
    }
    window.addEventListener("scroll", onScroll, { passive: true })
    return () => window.removeEventListener("scroll", onScroll)
  }, [location])

  // Installed to the home screen there is no browser to swipe back with,
  // so a swipe from the left edge does it.
  const swipe = useRef<{ x: number; y: number } | null>(null)
  const onTouchStart = (e: TouchEvent) => {
    const t = e.touches[0]
    swipe.current = standalone && back && t.clientX < 24 ? { x: t.clientX, y: t.clientY } : null
  }
  const onTouchEnd = (e: TouchEvent) => {
    const start = swipe.current
    swipe.current = null
    const t = e.changedTouches[0]
    if (start && back && t.clientX - start.x > 72 && Math.abs(t.clientY - start.y) < 60) back()
  }

  const docked = !conversation && !keyboard
  return (
    <div
      className={cn("flex flex-col bg-background text-foreground", conversation ? "h-dvh overflow-hidden" : "min-h-dvh")}
      // The tabs' height, for what stays in view above them, such as a SaveBar.
      style={{ "--dock": docked ? "calc(3.5rem + env(safe-area-inset-bottom))" : "0px" } as CSSProperties}
    >
      <TopBar scrolled={scrolled} onBack={back} />
      <main
        className={cn("relative flex-1", conversation ? "min-h-0 overflow-hidden" : "flex flex-col overflow-x-clip")}
        onTouchStart={onTouchStart}
        onTouchEnd={onTouchEnd}
      >
        <div
          key={page}
          className={cn(
            conversation ? "h-full" : "flex flex-1 flex-col",
            nav.step === "switch" && "animate-fade",
            nav.step === "push" && "animate-in fade-in-0 slide-in-from-right-12 duration-(--duration-base) ease-out",
            nav.step === "pop" && "animate-in fade-in-0 slide-in-from-left-12 duration-(--duration-base) ease-out",
          )}
        >
          {children}
        </div>
      </main>
      {docked && <TabBar last={last} />}
    </div>
  )
}
