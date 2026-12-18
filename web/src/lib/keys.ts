// The modifier of the app's shortcuts: ⌘ on Apple's systems and Ctrl
// elsewhere, so that Ctrl keeps its meaning in text fields on a Mac.
export const apple = typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform)

export function mod(e: Pick<KeyboardEvent, "metaKey" | "ctrlKey">, mac = apple): boolean {
  return mac ? e.metaKey && !e.ctrlKey : e.ctrlKey && !e.metaKey
}
