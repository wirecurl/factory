import { createContext, createElement, useCallback, useContext, useEffect, useState, type ReactNode } from "react"

import { useOwner } from "./use-run"

// Layout is what each person may size to taste. It is kept in this browser,
// per name, so two people sharing a browser keep their own.
export type Width = "narrow" | "wide" | "full"

export interface Layout {
  sidebar: number // px
  workspace?: number // px; unset means the default share of the run view
  workspaceOpen: boolean
  // how wide content columns are: the conversation, Home and list pages
  width: Width
}

export const layoutDefaults: Layout = { sidebar: 240, workspaceOpen: true, width: "wide" }

// Bounds keep every pane usable.
export const sidebarBounds = { min: 200, max: 400 }
export const workspaceBounds = { min: 360 }

// Column widths by choice. Narrow is the design's own measure (660px
// conversation, 720px Home, 860px pages); wide and full use more of the
// screen.
export const columns: Record<"conversation" | "home" | "page", Record<Width, string>> = {
  conversation: { narrow: "max-w-165", wide: "max-w-240", full: "max-w-none" },
  home: { narrow: "max-w-180", wide: "max-w-240", full: "max-w-320" },
  page: { narrow: "max-w-215", wide: "max-w-300", full: "max-w-none" },
}

interface LayoutState {
  layout: Layout
  set: (change: Partial<Layout>) => void
  reset: () => void
}

const LayoutContext = createContext<LayoutState>({ layout: layoutDefaults, set: () => {}, reset: () => {} })

// v3: content is wide by default, centered in a scroller that spans the panel.
const storageKey = (owner: string) => `factory.layout.v3${owner ? `.${owner.toLowerCase()}` : ""}`

function load(owner: string): Layout {
  try {
    const raw = localStorage.getItem(storageKey(owner)) ?? localStorage.getItem(storageKey(""))
    return raw ? { ...layoutDefaults, ...JSON.parse(raw) } : layoutDefaults
  } catch {
    return layoutDefaults
  }
}

export function LayoutProvider({ children }: { children: ReactNode }) {
  const [owner] = useOwner()
  const [layout, setLayout] = useState(() => load(owner))
  useEffect(() => setLayout(load(owner)), [owner])
  const save = useCallback(
    (next: Layout) => {
      setLayout(next)
      localStorage.setItem(storageKey(owner), JSON.stringify(next))
    },
    [owner],
  )
  const value: LayoutState = {
    layout,
    set: (change) => save({ ...layout, ...change }),
    reset: () => save(layoutDefaults),
  }
  return createElement(LayoutContext.Provider, { value }, children)
}

export function useLayout(): LayoutState {
  return useContext(LayoutContext)
}
