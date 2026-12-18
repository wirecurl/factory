import { createContext, createElement, useCallback, useContext, useEffect, useState, type ReactNode } from "react"

import type { RunScope } from "@/lib/api"

import { useOwner } from "./use-run"

// Layout is what each person may size and sort to taste. It is kept in this
// browser, per name, so two people sharing a browser keep their own.
export interface Layout {
  workspace?: number // px; unset means the default share of the run view
  workspaceOpen: boolean
  // whether the workspace takes the whole width, the conversation aside
  workspaceMax: boolean
  codeTree?: number // px; the tree beside the code in the workspace
  // px; unset means the width the design gives the sidebar
  nav2?: number
  // whether the sidebar shows; hidden, the content has the window
  navOpen: boolean
  // the runs and projects the sidebar lists; only admins may list all
  scope: RunScope
  // the projects whose runs the sidebar does not show, by id
  folded: string[]
  // the project Home starts new runs in, by id; "none" for none
  homeProject: string
}

export const layoutDefaults: Layout = { workspaceOpen: true, workspaceMax: false, navOpen: true, scope: "mine", folded: [], homeProject: "none" }

// Bounds keep every pane usable.
export const workspaceBounds = { min: 360 }
// The tree of the code tab, beside the file it shows.
export const codeTreeBounds = { min: 180, max: 480, initial: 256 }

// The sidebar may lose some of its width, as far as its lines still read.
export const navBounds = {
  nav2: { min: 240, max: 560 },
} as const

export type NavPane = keyof typeof navBounds

// Widths that are set only once someone drags them.
const sized = ["workspace", "nav2", "codeTree"]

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
    if (!Array.isArray(kept.folded)) delete known.folded
    if (typeof kept.homeProject !== "string") delete known.homeProject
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
