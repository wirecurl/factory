import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from "react"

import { api, type AuthState, type UserView } from "@/lib/api"

interface Auth {
  state?: AuthState
  user?: UserView
  refresh: () => Promise<void>
  signOut: () => Promise<void>
}

const AuthContext = createContext<Auth>({ refresh: async () => {}, signOut: async () => {} })

// The signed-in person's name is who triggers runs and answers requests;
// the pages that record it read it from here.
export const signedInName = { current: "" }

export function AuthProvider({ children }: { children: ReactNode }) {
  const [state, setState] = useState<AuthState>()
  const refresh = useCallback(async () => {
    try {
      const s = await api.authState()
      signedInName.current = s.user?.name ?? ""
      setState(s)
    } catch {
      setState({ needsSetup: false })
    }
  }, [])
  useEffect(() => {
    refresh()
    const onSignedOut = () => refresh()
    window.addEventListener("factory:signed-out", onSignedOut)
    return () => window.removeEventListener("factory:signed-out", onSignedOut)
  }, [refresh])
  const signOut = useCallback(async () => {
    await api.logout().catch(() => {})
    await refresh()
  }, [refresh])
  return <AuthContext.Provider value={{ state, user: state?.user, refresh, signOut }}>{children}</AuthContext.Provider>
}

export function useAuth(): Auth {
  return useContext(AuthContext)
}
