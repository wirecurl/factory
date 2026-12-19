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

// appKey is the app's shortcut a key press makes, if any. Where Ctrl is the
// app's modifier, a shell with the keyboard keeps Ctrl's keys (Ctrl+E,
// Ctrl+K and the like) for itself; only ⌘J, which leaves it, stays the
// app's.
export function appKey(e: Press & { target: unknown }, mac = apple): string | undefined {
  const key = shortcut(e, mac)
  if (key === undefined || key === "j" || mac) return key
  const target = e.target as { closest?: (selector: string) => unknown } | null
  return target?.closest?.("[data-shell]") ? undefined : key
}
