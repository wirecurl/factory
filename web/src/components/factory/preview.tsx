import { useState } from "react"
import { toast } from "sonner"
import { CopyIcon, ExternalLinkIcon, RotateCwIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import type { Port } from "@/lib/api"

function Empty({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <div className="flex h-full items-center justify-center p-8">
      <div className="max-w-md space-y-2 text-center">
        <h2 className="font-medium">{title}</h2>
        <p className="text-muted-foreground text-sm">{children}</p>
      </div>
    </div>
  )
}

// Preview shows what servers in the sandbox serve, at the address anyone
// with the link can open.
export function Preview({ ports, awake }: { ports: Port[]; awake: boolean }) {
  const [chosen, setChosen] = useState<number>()
  const [reload, setReload] = useState(0)
  const current = ports.find((p) => p.port === chosen) ?? ports[0]

  if (!awake) {
    return (
      <Empty title="The sandbox is asleep">
        Servers end when the sandbox goes to sleep. Wake it and start the server again, or ask the agent to.
      </Empty>
    )
  }
  if (!current) {
    return (
      <Empty title="Nothing is listening yet">
        When a server in the sandbox listens on a port, it shows up here with an address of its own. Ask the agent,
        for example: “Start the dev server.”
      </Empty>
    )
  }
  if (!current.url) {
    return (
      <Empty title={`Port ${current.port} is open, but not published`}>
        This host does not publish ports. Start factory serve with --preview-addr.
      </Empty>
    )
  }
  const url = current.url
  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex items-center gap-2 border-b px-3 py-2">
        <div className="flex shrink-0 gap-1">
          {ports.map((p) => (
            <Button
              key={p.port}
              size="sm"
              variant={p.port === current.port ? "secondary" : "ghost"}
              className="h-8 font-mono text-xs"
              onClick={() => setChosen(p.port)}
            >
              :{p.port}
            </Button>
          ))}
        </div>
        <Input readOnly value={url} className="h-8 font-mono text-xs" onFocus={(e) => e.currentTarget.select()} />
        <Button
          size="icon-sm"
          variant="ghost"
          aria-label="Copy the address"
          onClick={() => navigator.clipboard.writeText(url).then(() => toast.success("Address copied"), () => toast.error("Could not copy"))}
        >
          <CopyIcon />
        </Button>
        <Button size="icon-sm" variant="ghost" aria-label="Reload" onClick={() => setReload((n) => n + 1)}>
          <RotateCwIcon />
        </Button>
        <Button size="icon-sm" variant="ghost" aria-label="Open in a new tab" asChild>
          <a href={url} target="_blank" rel="noreferrer">
            <ExternalLinkIcon />
          </a>
        </Button>
      </div>
      <iframe
        key={`${current.port}-${reload}`}
        src={url}
        title={`Preview of port ${current.port}`}
        className="min-h-0 w-full flex-1 bg-white"
        sandbox="allow-scripts allow-same-origin allow-forms allow-popups allow-modals allow-downloads"
      />
    </div>
  )
}
