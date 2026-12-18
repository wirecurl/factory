import { useEffect, useState, type CSSProperties, type ReactNode } from "react"
import { Redirect, Route, Switch, useLocation } from "wouter"
import { useTheme } from "next-themes"

import iconDark from "@design/logo/app-icon-dark.svg?url"
import iconLight from "@design/logo/app-icon-light.svg?url"
import { HostPage, HostsPage } from "@/components/factory/hosts-page"
import { Home } from "@/components/factory/home"
import { RunPage } from "@/components/factory/run-page"
import { RunsPage } from "@/components/factory/runs-page"
import { CredentialsPage } from "@/components/factory/credentials-page"
import { NetworkPage } from "@/components/factory/network-page"
import { OperationPage } from "@/components/factory/operation-page"
import { LibraryPage } from "@/components/factory/library-page"
import { ProfilePage, ProfilesPage } from "@/components/factory/profiles-page"
import { DomainsPage } from "@/components/factory/domains-page"
import { AccountPage, PeoplePage } from "@/components/factory/account-page"
import { SignIn } from "@/components/factory/sign-in"
import { WakePage } from "@/components/factory/wake-page"
import { GitPage } from "@/components/factory/git-page"
import { ImagePage } from "@/components/factory/image-page"
import { IntegrationsPage } from "@/components/factory/integrations-page"
import { AuthProvider, useAuth } from "@/hooks/use-auth"
import { NeedsPage } from "@/components/factory/needs-page"
import { RunDefaultsPage } from "@/components/factory/run-defaults-page"
import { AppearancePage, SandboxesPage, ServerPage } from "@/components/factory/settings-page"
import { PhoneShell } from "@/components/factory/phone-shell"
import { ProjectPage, ProjectsPage } from "@/components/factory/project-page"
import { SettingsIndex, SettingsNav } from "@/components/factory/settings-nav"
import { NavHandle } from "@/components/factory/resize-handle"
import { Sidebar } from "@/components/factory/sidebar"
import { StatusBar } from "@/components/factory/status-bar"
import { PageActions } from "@/components/factory/page-actions"
import { Toolbar } from "@/components/factory/toolbar"
import { areaOf } from "@/lib/nav"
import { settingsHome } from "@/lib/settings-nav"
import { HostsProvider } from "@/hooks/use-hosts"
import { LayoutProvider, useLayout, type NavPane } from "@/hooks/use-layout"
import { usePhone } from "@/hooks/use-media"
import { RunsProvider, usePolled, useRuns } from "@/hooks/use-run"
import type { Catalog } from "@/lib/api"
import { api } from "@/lib/api"

// Favicon: the tile, inverted while a run needs someone.
function Favicon() {
  const { data: runs } = useRuns()
  const waiting = (runs ?? []).some((r) => r.state === "waiting")
  useEffect(() => {
    let link = document.querySelector<HTMLLinkElement>("link[rel=icon]")
    if (!link) {
      link = document.createElement("link")
      link.rel = "icon"
      link.type = "image/svg+xml"
      document.head.appendChild(link)
    }
    link.href = waiting ? iconLight : iconDark
  }, [waiting])
  return null
}

// The pages of Settings. A phone lists them on /settings; a wider screen
// has them in the navigation beside and opens the first.
function SettingsRoutes({ catalog, phone }: { catalog?: Catalog; phone: boolean }) {
  return (
    <Switch>
      <Route path="/settings">{phone ? <SettingsIndex /> : <Redirect to={settingsHome} replace />}</Route>
      <Route path="/settings/appearance"><AppearancePage /></Route>
      <Route path="/settings/defaults"><RunDefaultsPage catalog={catalog} /></Route>
      <Route path="/settings/hosts"><HostsPage /></Route>
      <Route path="/settings/hosts/:id">{(p) => <HostPage id={p.id} />}</Route>
      <Route path="/settings/sandboxes"><SandboxesPage /></Route>
      <Route path="/settings/cleanup"><Redirect to="/settings/sandboxes" replace /></Route>
      <Route path="/settings/lifetimes"><Redirect to="/settings/sandboxes" replace /></Route>
      <Route path="/settings/operation"><OperationPage catalog={catalog} /></Route>
      <Route path="/settings/server"><ServerPage /></Route>
      <Route path="/settings/domains"><DomainsPage /></Route>
      <Route path="/settings/account"><AccountPage /></Route>
      <Route path="/settings/image"><ImagePage /></Route>
      <Route path="/settings/git"><GitPage /></Route>
      <Route path="/settings/integrations"><IntegrationsPage /></Route>
      <Route path="/settings/people"><PeoplePage /></Route>
      <Route path="/settings/credentials"><CredentialsPage /></Route>
      <Route path="/settings/network"><NetworkPage /></Route>
      <Route path="/settings/profiles"><ProfilesPage /></Route>
      <Route path="/settings/profiles/new/:role">{(p) => <ProfilePage key={`new-${p.role}`} role={p.role === "advisor" ? "advisor" : "worker"} />}</Route>
      <Route path="/settings/profiles/:id">{(p) => <ProfilePage key={p.id} id={p.id} />}</Route>
      <Route path="/settings/library"><LibraryPage /></Route>
      <Route><Redirect to="/settings" replace /></Route>
    </Switch>
  )
}

// Pages is the content of the page that is open. On a phone the list of
// settings is a page of its own; on a wider screen it is a navigation.
function Pages({ catalog, phone }: { catalog?: Catalog; phone: boolean }) {
  return (
    <Switch>
      <Route path="/runs/:id">{(p) => <RunPage key={p.id} id={p.id} catalog={catalog} />}</Route>
      <Route path="/runs"><RunsPage /></Route>
      <Route path="/needs"><NeedsPage /></Route>
      <Route path="/projects"><ProjectsPage /></Route>
      <Route path="/projects/:id">{(p) => <ProjectPage key={p.id} id={p.id} catalog={catalog} />}</Route>
      <Route path="/more"><Redirect to="/settings" replace /></Route>
      <Route path="/wake/:key/:port">{(p) => <WakePage previewKey={p.key} port={p.port} />}</Route>
      <Route path="/setup"><Redirect to="/" /></Route>
      <Route path="/invite"><Redirect to="/" /></Route>
      <Route path="/hosts"><Redirect to="/settings/hosts" /></Route>
      <Route path="/new"><Redirect to="/" /></Route>
      <Route path="/settings"><SettingsRoutes catalog={catalog} phone={phone} /></Route>
      <Route path="/settings/*"><SettingsRoutes catalog={catalog} phone={phone} /></Route>
      <Route><Home catalog={catalog} /></Route>
    </Switch>
  )
}

// ThemeColor tints the browser's own bars, and the phone's status bar of
// the installed app, with the ground of the page.
function ThemeColor() {
  const { resolvedTheme } = useTheme()
  useEffect(() => {
    let meta = document.querySelector<HTMLMetaElement>("meta[name=theme-color]")
    if (!meta) {
      meta = document.createElement("meta")
      meta.name = "theme-color"
      document.head.appendChild(meta)
    }
    meta.content = getComputedStyle(document.documentElement).getPropertyValue("--background").trim()
  }, [resolvedTheme])
  return null
}

// Shell: the sidebar holds the work, the projects and their runs, the
// content shows what is open between a toolbar and a status bar. Settings is a mode of its
// own: its navigation takes the sidebar's place, with the way back to where
// one was. The columns are flush and told apart by their surfaces, not by
// lines. A phone gets a layout of its own.
function Shell({ catalog }: { catalog?: Catalog }) {
  const [location] = useLocation()
  const settings = areaOf(location) === "settings"
  // Where Settings was opened from, for its way back.
  const [away, setAway] = useState("/")
  if (!settings && away !== location) setAway(location)
  const { layout } = useLayout()
  const phone = usePhone()
  // A page fades in; within the run view only a new run counts as a new page.
  const page = location.startsWith("/runs/") ? location.split("/").slice(0, 3).join("/") : location
  // A navigation someone sized overrides the design's width; while it is
  // dragged, the width follows the pointer before it is kept.
  const [live, setLive] = useState<Partial<Record<NavPane, number>>>({})
  const [slot, setSlot] = useState<HTMLElement | null>(null)
  const width = (pane: NavPane) => {
    const px = live[pane] ?? layout[pane]
    return px === undefined ? undefined : `${px}px`
  }
  const sizer = (pane: NavPane, label: string) => (
    <NavHandle pane={pane} label={label} live={live[pane]} onLive={(w) => setLive((l) => ({ ...l, [pane]: w }))} />
  )
  if (phone) {
    return (
      <PhoneShell page={page}>
        <Pages catalog={catalog} phone />
      </PhoneShell>
    )
  }
  return (
    <div
      style={{ "--w-nav2": width("nav2") } as CSSProperties}
      className="flex h-dvh overflow-hidden bg-background text-foreground"
    >
      {layout.navOpen && (settings ? <SettingsNav back={away} /> : <Sidebar />)}
      {layout.navOpen && sizer("nav2", "Width of the sidebar")}
      <main className="flex min-w-0 flex-1 flex-col overflow-hidden bg-background">
        <Toolbar onSlot={setSlot} />
        <div key={page} className="min-h-0 flex-1 animate-fade">
          <PageActions value={slot}>
            <Pages catalog={catalog} phone={false} />
          </PageActions>
        </div>
        <StatusBar catalog={catalog} />
      </main>
    </div>
  )
}

export default function App() {
  return (
    <AuthProvider>
      <Gate />
    </AuthProvider>
  )
}

// Gate shows the sign-in screen until someone is signed in.
function Gate() {
  const { state, user } = useAuth()
  if (!state) return <div className="h-dvh bg-background" />
  if (!user) return <SignIn />
  return <SignedIn />
}

function SignedIn() {
  // What the host knows about its agent: models, modes, commands, limits.
  const { data: catalog } = usePolled(api.agent, 30000)
  return (
    <HostsProvider>
      <LayoutProvider>
        <ScopedRuns>
          <Favicon />
          <ThemeColor />
          <Shell catalog={catalog} />
        </ScopedRuns>
      </LayoutProvider>
    </HostsProvider>
  )
}

// ScopedRuns lists one's own runs; an admin may have it list every run.
function ScopedRuns({ children }: { children: ReactNode }) {
  const { user } = useAuth()
  const { layout } = useLayout()
  return <RunsProvider scope={user?.role === "admin" ? layout.scope : "mine"}>{children}</RunsProvider>
}
