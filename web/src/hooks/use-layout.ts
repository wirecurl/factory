import { createContext, createElement, useCallback, useContext, useEffect, useState, type ReactNode } from "react"

import type { RunScope } from "@/lib/api"
import type { GroupBy } from "@/lib/run-groups"

import { useOwner } from "./use-run"

// Layout is what each person may size and sort to taste. It is kept in this
// browser, per name, so two people sharing a browser keep their own.
export interface Layout {
  workspace?: number // px; unset means the default share of the run view
  workspaceOpen: boolean
  // whether the workspace takes the whole width, the conversation aside
  workspaceMax: boolean
  codeTree?: number // px; the tree beside the code in the workspace
  // px; unset means the width the design gives each navigation
  nav?: number
  nav2?: number
  // whether the two navigations show; hidden, the content has the window
  navOpen: boolean
  // whether the primary navigation is collapsed to a rail of icons
  rail: boolean
  // the runs the second navigation lists, and how it groups them; only
  // admins may list all
  scope: RunScope
  groupBy: GroupBy
}

export const layoutDefaults: Layout = { workspaceOpen: true, workspaceMax: false, navOpen: true, rail: false, scope: "mine", groupBy: "status" }

// Bounds keep every pane usable.
export const workspaceBounds = { min: 360 }
// The tree of the code tab, beside the file it shows.
export const codeTreeBounds = { min: 180, max: 480, initial: 256 }

// The primary navigation may be dragged wider, never narrower than the
// design's width for ordinary windows (design/tokens.css: --w-nav); for less
// it collapses to a rail. The second one may lose some of its width, as far
// as its lines still read.
export const navBounds = {
  nav: { min: 200, max: 320 },
  nav2: { min: 240, max: 560 },
} as const

export type NavPane = keyof typeof navBounds

// Widths that are set only once someone drags them.
const sized = ["workspace", "nav", "nav2", "codeTree"]

// Column widths. Text keeps a measure that reads well; tables may use more
// of the screen. Nobody has to choose a width: the columns stop growing on
// their own.
export const columns = {
  conversation: "max-w-205", // 820px
  home: "max-w-195", // 780px
  page: "max-w-215", // 860px
  list: "max-w-250", // 1000px, a table with few columns
  table: "max-w-320", // 1280px
} as const

interface LayoutState {
  layout: Layout
  set: (change: Partial<Layout>) => void
  reset: () => void
}

const LayoutContext = createContext<LayoutState>({ layout: layoutDefaults, set: () => {}, reset: () => {} })

const storageKey = (owner: string) => `factory.layout.v3${owner ? `.${owner.toLowerCase()}` : ""}`

function load(owner: string): Layout {
  try {
    const raw = localStorage.getItem(storageKey(owner)) ?? localStorage.getItem(storageKey(""))
    if (!raw) return layoutDefaults
    // Only what is still a choice is read; older versions kept more.
    const kept = JSON.parse(raw) as Partial<Layout>
    const known = Object.fromEntries(Object.entries(kept).filter(([k]) => k in layoutDefaults || sized.includes(k)))
    // "everyone" was the scope before the server kept runs apart.
    if (kept.scope !== "all") delete known.scope
    return { ...layoutDefaults, ...known }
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
