import { useState } from "react"
import { toast } from "sonner"
import { useLocation } from "wouter"

import type { Catalog } from "@/lib/api"
import { api } from "@/lib/api"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { useHosts } from "@/hooks/use-hosts"
import { useOwner } from "@/hooks/use-run"

import { Composer } from "./composer"
import { useConfigChoices } from "./run-page"

export function NewRun({ catalog }: { catalog?: Catalog }) {
  const [, navigate] = useLocation()
  const [owner] = useOwner()
  const config = useConfigChoices(catalog?.options ?? [], undefined)
  const { snapshot } = useHosts()
  const hosts = (snapshot?.hosts ?? []).filter((h) => !h.removed)
  const [host, setHost] = useState("auto")
  // What is shown is what the run gets: the host's last values, or what was
  // picked here. A new session would otherwise start with the agent's
  // defaults.
  const chosen = () => Object.fromEntries(config.options.map((o) => [o.id, o.currentValue]))
  return (
    <div className="flex h-full flex-col items-center justify-center px-4">
      <div className="w-full max-w-3xl space-y-4">
        <div className="space-y-1">
          <h1 className="font-semibold text-xl">What should the agent do?</h1>
          <p className="text-muted-foreground text-sm">
            A new run gets its own sandbox and work directory. It keeps both between messages.
          </p>
        </div>
        <Composer
          autoFocus
          options={config.options}
          commands={catalog?.commands ?? []}
          placeholder={owner ? "Describe the task" : "Enter your name at the bottom left first"}
          disabled={!owner}
          onSubmit={async (prompt, images) => {
            try {
              const run = await api.start({ prompt, images, owner, config: chosen(), host: host === "auto" ? undefined : host })
              navigate(`/runs/${run.id}`)
            } catch (e: any) {
              toast.error(e.message)
              throw e
            }
          }}
          onConfig={config.set}
        />
        {hosts.length > 1 && (
          <div className="flex items-center gap-2 text-sm">
            <span className="text-muted-foreground">Run on</span>
            <Select value={host} onValueChange={setHost}>
              <SelectTrigger className="h-8 w-64 text-xs"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value="auto">Any host (the least busy)</SelectItem>
                {hosts.map((h) => (
                  <SelectItem key={h.id} value={h.id} disabled={!h.connected}>
                    {h.name}{h.connected ? ` · ${h.info?.sandboxes ?? 0} awake` : " · offline"}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        )}
        {!catalog?.options.length && (
          <p className="text-muted-foreground text-xs">
            Model and mode can be chosen once the host has started its first sandbox.
          </p>
        )}
      </div>
    </div>
  )
}
