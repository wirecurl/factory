import { toast } from "sonner"
import { useLocation } from "wouter"

import type { Catalog } from "@/lib/api"
import { api } from "@/lib/api"
import { useOwner } from "@/hooks/use-run"

import { Composer } from "./composer"
import { useConfigChoices } from "./run-page"

export function NewRun({ catalog }: { catalog?: Catalog }) {
  const [, navigate] = useLocation()
  const [owner] = useOwner()
  const config = useConfigChoices(catalog?.options ?? [], undefined)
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
              const run = await api.start({ prompt, images, owner, config: chosen() })
              navigate(`/runs/${run.id}`)
            } catch (e: any) {
              toast.error(e.message)
              throw e
            }
          }}
          onConfig={config.set}
        />
        {!catalog?.options.length && (
          <p className="text-muted-foreground text-xs">
            Model and mode can be chosen once the host has started its first sandbox.
          </p>
        )}
      </div>
    </div>
  )
}
