import { useEffect, useState } from "react"
import { Redirect, Route, Switch, useLocation } from "wouter"

import iconDark from "@design/logo/app-icon-dark.svg?url"
import iconLight from "@design/logo/app-icon-light.svg?url"
import { HostPage, HostsPage } from "@/components/factory/hosts-page"
import { Home } from "@/components/factory/home"
import { RunPage } from "@/components/factory/run-page"
import { RunsPage } from "@/components/factory/runs-page"
import { CredentialsPage } from "@/components/factory/credentials-page"
import { NetworkPage } from "@/components/factory/network-page"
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
import { LifetimesPage, SandboxesPage, ServerPage, SettingsPage } from "@/components/factory/settings-page"
import { Sidebar } from "@/components/factory/sidebar"
import { ResizeHandle } from "@/components/factory/resize-handle"
import { HostsProvider } from "@/hooks/use-hosts"
import { LayoutProvider, layoutDefaults, sidebarBounds, useLayout } from "@/hooks/use-layout"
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

// Shell: the sidebar, a handle to size it, and the content panel.
function Shell({ catalog }: { catalog?: Catalog }) {
  const { layout, set } = useLayout()
  const [live, setLive] = useState<number>()
  const [location] = useLocation()
  // A page fades in; within the run view only a new run counts as a new page.
  const page = location.startsWith("/runs/") ? location.split("/").slice(0, 3).join("/") : location
  return (
    <div className="flex h-dvh overflow-hidden bg-sidebar text-foreground">
      <Sidebar catalog={catalog} width={live ?? layout.sidebar} />
      <ResizeHandle
        label="Sidebar width"
        value={live ?? layout.sidebar}
        min={sidebarBounds.min}
        max={sidebarBounds.max}
        direction={1}
        onChange={(w, done) => {
          if (done) {
            setLive(undefined)
            set({ sidebar: w })
          } else setLive(w)
        }}
        onReset={() => set({ sidebar: layoutDefaults.sidebar })}
      />
      <main className="my-2 mr-2 min-w-0 flex-1 overflow-hidden rounded-xl border bg-background">
        <div key={page} className="h-full animate-fade">
        <Switch>
          <Route path="/runs/:id">{(p) => <RunPage key={p.id} id={p.id} catalog={catalog} />}</Route>
          <Route path="/runs"><RunsPage /></Route>
          <Route path="/wake/:key/:port">{(p) => <WakePage previewKey={p.key} port={p.port} />}</Route>
          <Route path="/settings"><SettingsPage /></Route>
          <Route path="/settings/hosts"><HostsPage /></Route>
          <Route path="/settings/hosts/:id">{(p) => <HostPage id={p.id} />}</Route>
          <Route path="/settings/sandboxes"><SandboxesPage /></Route>
          <Route path="/settings/lifetimes"><LifetimesPage /></Route>
          <Route path="/settings/server"><ServerPage /></Route>
          <Route path="/settings/domains"><DomainsPage /></Route>
          <Route path="/settings/account"><AccountPage /></Route>
          <Route path="/settings/image"><ImagePage /></Route>
          <Route path="/settings/git"><GitPage /></Route>
          <Route path="/settings/integrations"><IntegrationsPage /></Route>
          <Route path="/settings/people"><PeoplePage /></Route>
          <Route path="/setup"><Redirect to="/" /></Route>
          <Route path="/invite"><Redirect to="/" /></Route>
          <Route path="/settings/credentials"><CredentialsPage /></Route>
          <Route path="/settings/network"><NetworkPage /></Route>
          <Route path="/settings/profiles"><ProfilesPage /></Route>
          <Route path="/settings/profiles/new/:role">{(p) => <ProfilePage key={`new-${p.role}`} role={p.role === "advisor" ? "advisor" : "worker"} />}</Route>
          <Route path="/settings/profiles/:id">{(p) => <ProfilePage key={p.id} id={p.id} />}</Route>
          <Route path="/settings/library"><LibraryPage /></Route>
          <Route path="/hosts"><Redirect to="/settings/hosts" /></Route>
          <Route path="/new"><Redirect to="/" /></Route>
          <Route><Home catalog={catalog} /></Route>
        </Switch>
        </div>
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
  if (!state) return <div className="h-dvh bg-sidebar" />
  if (!user) return <SignIn />
  return <SignedIn />
}

function SignedIn() {
  // What the host knows about its agent: models, modes, commands, limits.
  const { data: catalog } = usePolled(api.agent, 30000)
  return (
    <HostsProvider>
      <RunsProvider>
        <LayoutProvider>
          <Favicon />
          <Shell catalog={catalog} />
        </LayoutProvider>
      </RunsProvider>
    </HostsProvider>
  )
}
