import { createContext } from "react"

// PageActions is the place in the toolbar for the open page's own actions,
// between the path and search. A phone has no toolbar, and no such place.
export const PageActions = createContext<HTMLElement | null>(null)
