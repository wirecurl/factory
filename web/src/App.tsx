import { Route, Switch } from "wouter"

import { HostsPage } from "@/components/factory/hosts-page"
import { NewRun } from "@/components/factory/new-run"
import { Overview } from "@/components/factory/overview"
import { RunPage } from "@/components/factory/run-page"
import { SettingsPage } from "@/components/factory/settings-page"
import { Sidebar } from "@/components/factory/sidebar"
import { HostsProvider } from "@/hooks/use-hosts"
import { usePolled } from "@/hooks/use-run"
import { api } from "@/lib/api"

export default function App() {
  // What the host knows about its agent: models, modes, commands.
  const { data: catalog } = usePolled(api.agent, 30000)
  return (
    <HostsProvider>
    <div className="flex h-dvh overflow-hidden bg-background text-foreground">
      <Sidebar />
      <main className="min-w-0 flex-1">
        <Switch>
          <Route path="/runs/:id">{(p) => <RunPage key={p.id} id={p.id} catalog={catalog} />}</Route>
          <Route path="/settings"><SettingsPage /></Route>
          <Route path="/hosts"><HostsPage /></Route>
          <Route path="/new"><NewRun catalog={catalog} /></Route>
          <Route><Overview /></Route>
        </Switch>
      </main>
    </div>
    </HostsProvider>
  )
}
