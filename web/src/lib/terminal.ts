// A run's shell speaks over a WebSocket. Each message to it is a frame: a
// kind, then what it carries; the shell's output comes back as binary
// messages, and a text message says why no shell opened.

const input = 0
const size = 1

const encoder = new TextEncoder()

export function inputMessage(data: string): Uint8Array<ArrayBuffer> {
  const bytes = encoder.encode(data)
  const msg = new Uint8Array(bytes.length + 1)
  msg[0] = input
  msg.set(bytes, 1)
  return msg
}

// The window's columns and rows, two bytes each, as the shell's terminal
// takes them.
export function sizeMessage(cols: number, rows: number): Uint8Array<ArrayBuffer> {
  const msg = new Uint8Array(5)
  const view = new DataView(msg.buffer)
  msg[0] = size
  view.setUint16(1, clamp(cols))
  view.setUint16(3, clamp(rows))
  return msg
}

const clamp = (n: number) => Math.max(1, Math.min(0xffff, Math.floor(n)))

// ShellNote is why no shell opened. "asleep" and "starting" are a sandbox
// that is not awake yet.
export interface ShellNote {
  error: string
  code?: "asleep" | "starting"
}

export function noteOf(text: string): ShellNote {
  try {
    const n = JSON.parse(text) as Partial<ShellNote>
    if (typeof n.error === "string") return { error: n.error, code: n.code === "asleep" || n.code === "starting" ? n.code : undefined }
  } catch {
    // not a note from the server
  }
  return { error: text }
}

export function terminalURL(run: string, at: Pick<Location, "protocol" | "host"> = window.location): string {
  return `${at.protocol === "https:" ? "wss" : "ws"}://${at.host}/api/runs/${encodeURIComponent(run)}/terminal`
}
