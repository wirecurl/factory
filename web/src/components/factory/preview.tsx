import { useState } from "react"
import { ArrowClockwiseIcon, ArrowSquareOutIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import type { Port } from "@/lib/api"
import { cn } from "@/lib/utils"

import { Empty, Segmented, Tag } from "./bits"

// Preview shows what servers in the sandbox serve, at the address anyone
// with the link can open.
export function Preview({ ports, awake }: { ports: Port[]; awake: boolean }) {
  const [chosen, setChosen] = useState<number>()
  const [reload, setReload] = useState(0)
  const [frame, setFrame] = useState<"desktop" | "phone">("desktop")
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
        When a server in the sandbox listens on a port, it shows up here with an address of its own. Ask the agent, for
        example: “Start the dev server.”
      </Empty>
    )
  }
  const url = current.url
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex flex-wrap items-center gap-1.5 px-3 pb-2.5">
        {ports.map((p) => (
          <Tag key={p.port} selected={p.port === current.port} onClick={() => setChosen(p.port)}>
            Port <span className="tnum">{p.port}</span>
            {!p.url && <span className="opacity-70">· sandbox only</span>}
          </Tag>
        ))}
      </div>
      {!url ? (
        <Empty title={`Port ${current.port} is open, but not published`}>
          This server does not publish ports. Start factory serve with --preview-addr and set a preview domain.
        </Empty>
      ) : (
        <>
          <div className="flex items-center gap-1.5 px-3 pb-2.5">
            <Button variant="ghost" size="icon" aria-label="Reload preview" onClick={() => setReload((n) => n + 1)}>
              <ArrowClockwiseIcon weight="bold" />
            </Button>
            <input
              readOnly
              value={url}
              aria-label="Address"
              onFocus={(e) => e.currentTarget.select()}
              className="mono h-8 min-w-0 flex-1 truncate rounded-full bg-muted px-3.5 text-muted-foreground outline-none"
            />
            <Segmented
              label="Frame"
              value={frame}
              onChange={setFrame}
              options={[
                { value: "desktop", label: "Desktop" },
                { value: "phone", label: "Phone" },
              ]}
            />
            <Button variant="ghost" size="icon" aria-label="Open in a new tab" asChild>
              <a href={url} target="_blank" rel="noreferrer">
                <ArrowSquareOutIcon weight="bold" />
              </a>
            </Button>
          </div>
          <div className="flex min-h-0 flex-1 justify-center px-3 pb-3">
            <iframe
              key={`${current.port}-${reload}`}
              src={url}
              title={`Preview of port ${current.port}`}
              className={cn("h-full min-h-140 rounded-sm bg-white", frame === "phone" ? "w-97.5 max-w-full" : "w-full")}
              sandbox="allow-scripts allow-same-origin allow-forms allow-popups allow-modals allow-downloads"
            />
          </div>
        </>
      )}
    </div>
  )
}
