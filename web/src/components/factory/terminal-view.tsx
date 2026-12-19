import { useEffect, useRef, useState } from "react"
import { toast } from "sonner"
import { FitAddon } from "@xterm/addon-fit"
import { type ITheme, Terminal } from "@xterm/xterm"
import "@xterm/xterm/css/xterm.css"

import { Button } from "@/components/ui/button"
import { api } from "@/lib/api"
import { shortcut } from "@/lib/keys"
import { inputMessage, noteOf, type ShellNote, sizeMessage, terminalURL } from "@/lib/terminal"
import { Empty } from "./bits"

// The default colours are made for a dark ground; on a light one yellow and
// white would not show.
const lightColors: ITheme = {
  black: "#24292f", red: "#cf222e", green: "#116329", yellow: "#7d4e00", blue: "#0969da", magenta: "#8250df", cyan: "#1b7c83", white: "#6e7781",
  brightBlack: "#57606a", brightRed: "#a40e26", brightGreen: "#1a7f37", brightYellow: "#633c01", brightBlue: "#218bff", brightMagenta: "#a475f9", brightCyan: "#3192aa", brightWhite: "#8c959f",
}

function themeOf(el: Element): ITheme {
  const css = getComputedStyle(el)
  const v = (name: string) => css.getPropertyValue(name).trim()
  const colors = document.documentElement.classList.contains("dark") ? {} : lightColors
  // The workspace's ground: a card beside the conversation, the page on a phone.
  const ground = v("--ws-bg") || v("--card")
  return { ...colors, background: ground, foreground: v("--foreground"), cursor: v("--foreground"), cursorAccent: ground, selectionBackground: v("--accent") }
}

type Shell = { state: "connecting" | "open" } | ({ state: "ended" } & Partial<ShellNote>)

// TerminalView is a shell in the run's sandbox. It opens when the view
// does and ends when it goes; while the sandbox sleeps it offers to wake
// it.
export function TerminalView({ run, expired, awake, active, onChange }: { run: string; expired: boolean; awake: boolean; active: boolean; onChange: () => void }) {
  const box = useRef<HTMLDivElement>(null)
  const term = useRef<Terminal>(null)
  const [shell, setShell] = useState<Shell>({ state: "connecting" })
  // Raised to open a new shell after one ended.
  const [attempt, setAttempt] = useState(0)
  const [waking, setWaking] = useState(false)

  useEffect(() => {
    const el = box.current
    if (!awake || !el) return
    setShell({ state: "connecting" })
    const t = new Terminal({ fontFamily: '"Fira Code", ui-monospace, monospace', fontSize: 13, lineHeight: 1.2, cursorBlink: true, scrollback: 5000, theme: themeOf(el) })
    const fit = new FitAddon()
    t.loadAddon(fit)
    t.open(el)
    term.current = t
    // ⌘J leaves the terminal rather than reaching the shell.
    t.attachCustomKeyEventHandler((e) => shortcut(e) !== "j")

    const ws = new WebSocket(terminalURL(run))
    ws.binaryType = "arraybuffer"
    let note: ShellNote | undefined
    const send = (msg: Uint8Array<ArrayBuffer>) => ws.readyState === WebSocket.OPEN && ws.send(msg)
    ws.onopen = () => {
      fit.fit()
      send(sizeMessage(t.cols, t.rows))
      setShell({ state: "open" })
      t.focus()
    }
    ws.onmessage = (m) => {
      if (typeof m.data === "string") note = noteOf(m.data)
      else t.write(new Uint8Array(m.data as ArrayBuffer))
    }
    ws.onclose = () => setShell({ state: "ended", ...note })
    const typed = t.onData((d) => send(inputMessage(d)))
    const resized = t.onResize(({ cols, rows }) => send(sizeMessage(cols, rows)))
    // Hidden, the box has no size and fitting leaves the terminal as it is.
    const sized = new ResizeObserver(() => fit.fit())
    sized.observe(el)
    const themed = new MutationObserver(() => (t.options.theme = themeOf(el)))
    themed.observe(document.documentElement, { attributes: true, attributeFilter: ["class"] })
    return () => {
      themed.disconnect()
      sized.disconnect()
      typed.dispose()
      resized.dispose()
      // A socket that closes late must not end the shell that follows it.
      ws.onopen = ws.onmessage = ws.onclose = null
      ws.close()
      t.dispose()
      term.current = null
    }
  }, [awake, run, attempt])

  // A sandbox that was starting is asked again shortly.
  const starting = shell.state === "ended" && shell.code === "starting"
  useEffect(() => {
    if (!starting) return
    const timer = setTimeout(() => setAttempt((a) => a + 1), 2000)
    return () => clearTimeout(timer)
  }, [starting])

  useEffect(() => {
    if (active && shell.state === "open") term.current?.focus()
  }, [active, shell.state])

  const wake = () => {
    setWaking(true)
    api.wake(run).then(
      () => { onChange(); setAttempt((a) => a + 1) },
      (e) => toast.error(e.message),
    ).finally(() => setWaking(false))
  }

  if (!awake) {
    return (
      <div className="flex flex-col items-center gap-3 py-6">
        <Empty title={expired ? "The work state is gone" : "The sandbox is asleep"}>
          {expired ? "This run's work state was removed after its retention." : "A terminal needs the sandbox awake. Waking it starts no turn of the agent."}
        </Empty>
        {!expired && <Button onClick={wake} disabled={waking}>Wake the sandbox</Button>}
      </div>
    )
  }
  return (
    <div className="relative flex min-h-0 flex-1 flex-col px-3 pb-3">
      <div ref={box} data-shell aria-label="Terminal" className="min-h-0 flex-1" />
      {shell.state === "ended" && !starting && (
        <div className="absolute inset-x-3 bottom-3 flex items-center justify-between gap-3 rounded-lg bg-background/95 px-3 py-2 text-sm shadow-sm">
          <span className="text-muted-foreground">{shell.error ? `The terminal closed: ${shell.error}` : "The shell ended."}</span>
          <Button size="sm" onClick={() => setAttempt((a) => a + 1)}>Open a new one</Button>
        </div>
      )}
    </div>
  )
}
