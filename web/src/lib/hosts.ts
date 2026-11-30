// What the interface reads off a host: whether it is well, and how loaded.

import type { HostView } from "./api.ts"

// healthy says whether a host is connected on all its connections, in sync,
// has its image and can reach the network.
export function healthy(h: HostView): boolean {
  return h.connected && h.conns.length >= 3 && h.sync.state === "live" && (h.info?.imageReady ?? true) && !h.info?.egress?.problem
}

// hostLoad is a host's load in percent of what it has.
export function hostLoad(h: HostView): { cpu: number; memory: number; disk: number } | undefined {
  const i = h.info
  if (!i) return undefined
  return {
    cpu: i.cpus > 0 ? (i.load1 / i.cpus) * 100 : 0,
    memory: i.memTotal > 0 ? ((i.memTotal - i.memFree) / i.memTotal) * 100 : 0,
    disk: i.diskTotal > 0 ? ((i.diskTotal - i.diskFree) / i.diskTotal) * 100 : 0,
  }
}

export function plural(n: number, one: string, many = `${one}s`): string {
  return `${n} ${n === 1 ? one : many}`
}
