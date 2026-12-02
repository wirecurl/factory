import { useSyncExternalStore } from "react"

// useMedia follows a media query, such as the width of the window.
export function useMedia(query: string): boolean {
  return useSyncExternalStore(
    (change) => {
      const list = window.matchMedia(query)
      list.addEventListener("change", change)
      return () => list.removeEventListener("change", change)
    },
    () => window.matchMedia(query).matches,
    () => false,
  )
}

// Below Tailwind's md breakpoint the interface is laid out for a phone: one
// column, a bar at the top and tabs at the bottom.
export const phoneQuery = "(max-width: 767.98px)"

export function usePhone(): boolean {
  return useMedia(phoneQuery)
}

// Installed to the home screen, the app has no browser around it, and no
// browser gesture to go back.
export function useStandalone(): boolean {
  return useMedia("(display-mode: standalone)")
}
