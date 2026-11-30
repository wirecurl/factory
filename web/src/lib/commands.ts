// Which of the agent's slash commands fit what is typed after the "/", best
// first: names that start with it, then names with a word that starts with
// it, then names that contain it, then commands whose description mentions it.

import type { AgentCommand } from "./api.ts"

function tier(c: AgentCommand, q: string): number {
  const name = c.name.toLowerCase()
  if (name.startsWith(q)) return 0
  if (name.split(/[-_:/.\s]+/).some((w) => w.startsWith(q))) return 1
  if (name.includes(q)) return 2
  if (c.description?.toLowerCase().includes(q)) return 3
  return -1
}

export function matchCommands(commands: AgentCommand[], query: string): AgentCommand[] {
  const q = query.trim().toLowerCase()
  if (q === "") return commands
  return commands
    .map((c, i) => ({ c, i, t: tier(c, q) }))
    .filter((m) => m.t >= 0)
    .sort((a, b) => a.t - b.t || a.i - b.i)
    .map((m) => m.c)
}
