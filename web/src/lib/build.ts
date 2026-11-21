import { useSyncExternalStore } from "react"

// The server names the build of the web interface it embeds on every API
// answer. The first one this page sees is the build it was loaded from; a
// different one later means the server was updated, and this page runs old
// code until it is reloaded.

export const buildHeader = "X-Factory-Build"

let loaded: string | undefined
let latest: string | undefined
const listeners = new Set<() => void>()

export function noteBuild(build: string | null) {
  if (!build || build === latest) return
  loaded ??= build
  latest = build
  listeners.forEach((l) => l())
}

function subscribe(l: () => void) {
  listeners.add(l)
  return () => listeners.delete(l)
}

// useStaleBuild tells whether the server now has another interface than
// the one this page runs.
export function useStaleBuild(): boolean {
  return useSyncExternalStore(subscribe, () => loaded !== undefined && latest !== loaded)
}
