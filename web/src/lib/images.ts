// Prepares pictures for a prompt. The agent takes PNG, JPEG, GIF and WebP up
// to 5 MB, and sees no more than about 2000 pixels on the long edge, so
// larger pictures, such as screenshots from a high-density screen, are
// scaled down here. Anything else the browser can decode becomes a PNG.

import type { ImageUpload } from "./api"

const maxEdge = 2000
const maxBytes = 4.5 * 1024 * 1024
const accepted = ["image/png", "image/jpeg", "image/gif", "image/webp"]

function toBase64(blob: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const r = new FileReader()
    r.onload = () => resolve(String(r.result).replace(/^data:[^,]*,/, ""))
    r.onerror = () => reject(r.error)
    r.readAsDataURL(blob)
  })
}

export async function prepareImage(file: { url: string; mediaType?: string; filename?: string }): Promise<ImageUpload> {
  const name = file.filename || "picture"
  const blob = await (await fetch(file.url)).blob()
  const type = blob.type || file.mediaType || ""
  let bitmap: ImageBitmap
  try {
    bitmap = await createImageBitmap(blob)
  } catch {
    throw new Error(`${name} is not a picture this browser can read`)
  }
  const scale = Math.min(1, maxEdge / Math.max(bitmap.width, bitmap.height))
  if (accepted.includes(type) && scale === 1 && blob.size <= maxBytes) {
    bitmap.close()
    return { name, mimeType: type, data: await toBase64(blob) }
  }
  const w = Math.max(1, Math.round(bitmap.width * scale))
  const h = Math.max(1, Math.round(bitmap.height * scale))
  const canvas = new OffscreenCanvas(w, h)
  canvas.getContext("2d")!.drawImage(bitmap, 0, 0, w, h)
  bitmap.close()
  let out = await canvas.convertToBlob({ type: "image/png" })
  if (out.size > maxBytes) out = await canvas.convertToBlob({ type: "image/jpeg", quality: 0.85 })
  if (out.size > maxBytes) throw new Error(`${name} is too large, even scaled down`)
  return { name, mimeType: out.type, data: await toBase64(out) }
}
