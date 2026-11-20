// Passkeys in the browser. The server sends WebAuthn options as JSON with
// base64url strings for the binary parts; the browser wants ArrayBuffers,
// and its answer goes back as JSON the same way.

function fromB64(s: string): ArrayBuffer {
  const pad = s.replace(/-/g, "+").replace(/_/g, "/") + "===".slice((s.length + 3) % 4)
  const bin = atob(pad)
  const out = new Uint8Array(bin.length)
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i)
  return out.buffer
}

function toB64(b: ArrayBuffer | null | undefined): string | undefined {
  if (!b) return undefined
  const bytes = new Uint8Array(b)
  let s = ""
  for (const x of bytes) s += String.fromCharCode(x)
  return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "")
}

type Json = Record<string, any>

export function passkeysAvailable(): boolean {
  return typeof window !== "undefined" && !!window.PublicKeyCredential && window.isSecureContext
}

function describe(e: unknown): Error {
  if (e instanceof DOMException) {
    if (e.name === "NotAllowedError") return new Error("Cancelled, or no passkey was chosen.")
    if (e.name === "InvalidStateError") return new Error("This device already has a passkey for you here.")
    if (e.name === "SecurityError") return new Error("The browser refused: open Factory at its domain over HTTPS, or at localhost.")
  }
  return e instanceof Error ? e : new Error(String(e))
}

// createPasskey answers the server's registration options.
export async function createPasskey(options: Json): Promise<Json> {
  const o = options.publicKey
  const publicKey: PublicKeyCredentialCreationOptions = {
    ...o,
    challenge: fromB64(o.challenge),
    user: { ...o.user, id: fromB64(o.user.id) },
    excludeCredentials: (o.excludeCredentials ?? []).map((c: Json) => ({ ...c, id: fromB64(c.id) })),
  }
  let cred: PublicKeyCredential
  try {
    cred = (await navigator.credentials.create({ publicKey })) as PublicKeyCredential
  } catch (e) {
    throw describe(e)
  }
  const r = cred.response as AuthenticatorAttestationResponse
  return {
    id: cred.id,
    rawId: toB64(cred.rawId),
    type: cred.type,
    authenticatorAttachment: cred.authenticatorAttachment ?? undefined,
    response: {
      clientDataJSON: toB64(r.clientDataJSON),
      attestationObject: toB64(r.attestationObject),
      transports: r.getTransports?.() ?? [],
    },
    clientExtensionResults: cred.getClientExtensionResults(),
  }
}

// getPasskey answers the server's sign-in options.
export async function getPasskey(options: Json): Promise<Json> {
  const o = options.publicKey
  const publicKey: PublicKeyCredentialRequestOptions = {
    ...o,
    challenge: fromB64(o.challenge),
    allowCredentials: (o.allowCredentials ?? []).map((c: Json) => ({ ...c, id: fromB64(c.id) })),
  }
  let cred: PublicKeyCredential
  try {
    cred = (await navigator.credentials.get({ publicKey, mediation: "optional" })) as PublicKeyCredential
  } catch (e) {
    throw describe(e)
  }
  const r = cred.response as AuthenticatorAssertionResponse
  return {
    id: cred.id,
    rawId: toB64(cred.rawId),
    type: cred.type,
    authenticatorAttachment: cred.authenticatorAttachment ?? undefined,
    response: {
      clientDataJSON: toB64(r.clientDataJSON),
      authenticatorData: toB64(r.authenticatorData),
      signature: toB64(r.signature),
      userHandle: toB64(r.userHandle),
    },
    clientExtensionResults: cred.getClientExtensionResults(),
  }
}
