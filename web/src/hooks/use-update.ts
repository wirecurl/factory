import { useCallback, useEffect, useRef, useState } from "react"
import { toast } from "sonner"

import { api, type UpdateState } from "@/lib/api"

export interface Update {
  state?: UpdateState
  // the server does not look for releases
  off: boolean
  checking: boolean
  // an update started from this page runs
  following: boolean
  check: () => void
  start: () => void
}

// useUpdate follows the server's view of Factory's releases. While an
// update runs it asks every second; once the server answers with the new
// version, the page reloads into it.
export function useUpdate(): Update {
  const [state, setState] = useState<UpdateState>()
  const [off, setOff] = useState(false)
  const [checking, setChecking] = useState(false)
  // the version an update started from; set while one runs from this page
  const from = useRef<string>(undefined)
  const [following, setFollowing] = useState(false)

  const load = useCallback(
    () => api.release().then((s) => { setState(s); setOff(false) }, (e) => e.status === 404 && setOff(true)),
    [],
  )
  useEffect(() => {
    load()
    const t = setInterval(load, 30 * 60 * 1000)
    return () => clearInterval(t)
  }, [load])

  useEffect(() => {
    if (!following) return
    const t = setInterval(() => {
      api.version().then(
        (v) => {
          if (from.current && v.version !== from.current) {
            setFollowing(false)
            toast.success(`Updated to ${v.version}`)
            window.location.reload()
            return
          }
          api.release().then((s) => {
            setState(s)
            if (s.updating === "failed") setFollowing(false)
          }, () => {})
        },
        () => {}, // the server is restarting
      )
    }, 1000)
    return () => clearInterval(t)
  }, [following])

  const check = () => {
    setChecking(true)
    api.checkRelease().then(setState, (e) => toast.error(e.message)).finally(() => setChecking(false))
  }
  const start = () => {
    if (!state) return
    from.current = state.current
    api.updateServer().then(
      (s) => { setState(s); setFollowing(true) },
      (e) => toast.error(e.message),
    )
  }
  return { state, off, checking, following, check, start }
}
