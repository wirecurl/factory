// The app's shortcuts take ⌘ on Apple's systems and Ctrl elsewhere, so that
// Ctrl keeps its meaning in text fields on a Mac.
export const apple = typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform)

// Characters some keyboards type only with Option or AltGr, such as [ and ]
// on a German one. AltGr reaches the browser as Ctrl and Alt.
const typedWithAlt = new Set(["[", "]", "\\", "|"])

type Press = Pick<KeyboardEvent, "metaKey" | "ctrlKey" | "altKey" | "shiftKey" | "key">

// shortcut names a key press as the app's shortcuts are written, such as
// "k", "[" or "shift+\\", or is undefined without the app's modifier. For
// these characters the character decides, not Shift, which some keyboards
// need to type them: "|" is the backslash key with Shift, as on an American
// keyboard.
export function shortcut(e: Press, mac = apple): string | undefined {
  const typed = typedWithAlt.has(e.key)
  if (mac ? !e.metaKey || e.ctrlKey : !e.ctrlKey || e.metaKey) return undefined
  if (e.altKey && !typed) return undefined
  const shift = typed ? e.key === "|" : e.shiftKey
  return (shift ? "shift+" : "") + (e.key === "|" ? "\\" : e.key.toLowerCase())
}
