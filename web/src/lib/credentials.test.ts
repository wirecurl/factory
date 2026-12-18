import assert from "node:assert/strict"
import { test } from "node:test"

import type { Credential, CredentialKindInfo } from "./api.ts"
import { lendable, startCredential } from "./credentials.ts"

const kinds = [
  { kind: "claude-subscription", personal: true },
  { kind: "anthropic-api-key" },
] as CredentialKindInfo[]
const cred = (id: string, kind: string, more: Partial<Credential> = {}) => ({ id, name: id, kind, default: false, ...more }) as Credential

test("a new run may pick the shared key and its owner's own subscriptions, not one given to nobody", () => {
  const all = [
    cred("ada-max", "claude-subscription", { owner: "u1", ownerName: "Ada" }),
    cred("bob-max", "claude-subscription", { owner: "u2", ownerName: "Bob" }),
    cred("old", "claude-subscription"),
    cred("team", "anthropic-api-key", { default: true }),
  ]
  assert.deepEqual(lendable(all, kinds, "Ada").map((c) => c.id), ["ada-max", "team"])
  assert.deepEqual(lendable(all, kinds, "Cy").map((c) => c.id), ["team"])
})

test("without a pick a new run gets the profile's credential, else the default", () => {
  const choices = [cred("ada-max", "claude-subscription"), cred("team", "anthropic-api-key", { default: true })]
  assert.equal(startCredential(choices, "ada-max")?.id, "ada-max")
  assert.equal(startCredential(choices)?.id, "team")
  // A profile's credential the owner may not use falls back to the default.
  assert.equal(startCredential(choices, "bob-max")?.id, "team")
  assert.equal(startCredential([]), undefined)
})

test("when the default is not the owner's to use, their own subscription goes before a shared key", () => {
  const choices = [cred("team", "anthropic-api-key"), cred("ada-max", "claude-subscription", { owner: "u1", ownerName: "Ada" })]
  assert.equal(startCredential(choices)?.id, "ada-max")
  assert.equal(startCredential([cred("team", "anthropic-api-key"), cred("other", "anthropic-api-key")])?.id, "team")
})
