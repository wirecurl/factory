// A person's run defaults: the worker profile and the model their new runs
// start with when nothing else is picked. The server applies them to runs
// started through the API too; Home shows them before the run starts.

import type { Profile, RunDefaults } from "./api.ts"

// The choices that stand for "nothing of my own" in a select, which takes
// no empty value.
export const serverProfile = "server"
export const profileModel = "profile"

export interface DefaultsDraft {
  profile: string
  model: string
}

// defaultsOf reads a person's saved defaults as the page's choices.
export function defaultsOf(defaults: RunDefaults | undefined, modelId: string | undefined): DefaultsDraft {
  return {
    profile: defaults?.profile || serverProfile,
    model: (modelId && defaults?.config?.[modelId]) || profileModel,
  }
}

// defaultsFrom turns the page's choices back into what the server keeps.
export function defaultsFrom(d: DefaultsDraft, modelId: string | undefined): RunDefaults {
  return {
    profile: d.profile === serverProfile ? undefined : d.profile,
    config: modelId && d.model !== profileModel ? { [modelId]: d.model } : undefined,
  }
}

export function defaultsChanged(a: DefaultsDraft, b: DefaultsDraft): boolean {
  return a.profile !== b.profile || a.model !== b.model
}

// profileChoice is the worker profile a choice means: the one named, or the
// server's default for none, or for one removed since.
export function profileChoice(workers: Profile[], id: string | undefined): Profile | undefined {
  return workers.find((p) => p.id === id) ?? workers.find((p) => p.default)
}

// personalStart is where a new run starts: the profile a project or the
// composer named, else the person's; and the person's options, which count
// only for a run that starts from their profile. As the server decides, a
// profile removed since gives way.
export function personalStart(workers: Profile[], named: string | undefined, defaults: RunDefaults | undefined): { profile?: Profile; config: Record<string, string> } {
  const mine = profileChoice(workers, defaults?.profile)
  const profile = workers.find((p) => p.id === named) ?? mine
  return { profile, config: { ...profile?.config, ...(profile && profile.id === mine?.id ? defaults?.config : undefined) } }
}
