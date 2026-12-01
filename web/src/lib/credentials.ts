import type { Credential, CredentialKindInfo } from "./api"

// lendable are the credentials a run of owner may use: shared ones,
// subscriptions given to nobody, and the owner's own subscriptions. Using
// someone else's subscription to get around one's limits is what the
// providers forbid, and the server refuses it too.
export function lendable(creds: Credential[], kinds: CredentialKindInfo[], owner: string): Credential[] {
  const personal = new Set(kinds.filter((k) => k.personal).map((k) => k.kind))
  return creds.filter((c) => !personal.has(c.kind) || !c.owner || c.ownerName === owner)
}

// startCredential is the credential a new run gets of choices unless one is
// picked: the profile's, else the default, as the server does.
export function startCredential(choices: Credential[], profileCredential?: string): Credential | undefined {
  return choices.find((c) => c.id === profileCredential) ?? choices.find((c) => c.default) ?? choices[0]
}
