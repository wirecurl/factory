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

// withSkills adds the skills of the run's profile to the agent's commands:
// Claude Code takes a skill as "/" and its name. Those the agent lists
// itself are marked as skills; the others follow its commands.
export function withSkills(commands: AgentCommand[], skills: { name: string; description: string }[]): AgentCommand[] {
  const names = new Set(skills.map((k) => k.name))
  const listed = new Set(commands.map((c) => c.name))
  return [
    ...commands.map((c) => (names.has(c.name) ? { ...c, skill: true } : c)),
    ...skills.filter((k) => !listed.has(k.name)).map((k) => ({ name: k.name, description: k.description, skill: true })),
  ]
}
