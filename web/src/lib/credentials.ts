import type { Credential, CredentialKindInfo } from "./api"

// lendable are the credentials a run of owner may use: shared ones,
// subscriptions given to nobody, and the owner's own subscriptions. Using
// someone else's subscription to get around one's limits is what the
// providers forbid, and the server refuses it too.
export function lendable(creds: Credential[], kinds: CredentialKindInfo[], owner: string): Credential[] {
  const personal = new Set(kinds.filter((k) => k.personal).map((k) => k.kind))
  return creds.filter((c) => !personal.has(c.kind) || !c.owner || c.ownerName === owner)
}
