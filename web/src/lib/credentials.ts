import type { Credential, CredentialKindInfo } from "./api"

// lendable are the credentials a run of owner may use: shared ones and the
// owner's own subscriptions. The providers forbid sharing a subscription,
// so one given to nobody is no run's to use; the server refuses both too.
export function lendable(creds: Credential[], kinds: CredentialKindInfo[], owner: string): Credential[] {
  const personal = new Set(kinds.filter((k) => k.personal).map((k) => k.kind))
  return creds.filter((c) => !personal.has(c.kind) || (!!c.owner && c.ownerName === owner))
}

// startCredential is the credential a new run gets of choices, as lendable
// gives them, unless one is picked. As the server does: the profile's, else
// the default, else the owner's own subscription, else the oldest.
export function startCredential(choices: Credential[], profileCredential?: string): Credential | undefined {
  return choices.find((c) => c.id === profileCredential) ?? choices.find((c) => c.default) ?? choices.find((c) => c.owner) ?? choices[0]
}
