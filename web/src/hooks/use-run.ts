import { useEffect, useRef, useState } from "react"

import { api, eventsURL, type FactoryEvent, type Run } from "@/lib/api"
import { apply, emptyView, type RunView } from "@/lib/run-view"

// useRunView follows a run's event stream and folds it into a view. The
// browser reconnects on its own and resumes after the last event it saw.
export function useRunView(id: string): { view: RunView; connected: boolean } {
  const [view, setView] = useState<RunView>(emptyView)
  const [connected, setConnected] = useState(false)
  const queue = useRef<FactoryEvent[]>([])
  const frame = useRef<number | null>(null)

  useEffect(() => {
    setView(emptyView)
    queue.current = []
    const source = new EventSource(eventsURL(id))
    const flush = () => {
      frame.current = null
      const batch = queue.current
      queue.current = []
      if (batch.length) setView((v) => apply(v, batch))
    }
    source.onopen = () => setConnected(true)
    source.onerror = () => setConnected(false)
    source.onmessage = (m) => {
      try {
        queue.current.push(JSON.parse(m.data))
      } catch {
        return
      }
      // Deltas arrive many per second; render at most once per frame.
      if (frame.current === null) frame.current = requestAnimationFrame(flush)
    }
    return () => {
      source.close()
      if (frame.current !== null) cancelAnimationFrame(frame.current)
      frame.current = null
    }
  }, [id])

  return { view, connected }
}

// usePolled loads a value and refreshes it at an interval and on demand.
export function usePolled<T>(load: () => Promise<T>, intervalMs: number, deps: unknown[] = []) {
  const [data, setData] = useState<T | undefined>(undefined)
  const [error, setError] = useState<string | undefined>(undefined)
  const [tick, setTick] = useState(0)
  useEffect(() => {
    let alive = true
    const run = () =>
      load().then(
        (d) => alive && (setData(d), setError(undefined)),
        (e) => alive && setError(String(e.message ?? e)),
      )
    run()
    const t = intervalMs > 0 ? setInterval(run, intervalMs) : undefined
    return () => {
      alive = false
      if (t) clearInterval(t)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [...deps, tick])
  return { data, error, refresh: () => setTick((n) => n + 1) }
}

export function useRuns() {
  return usePolled<Run[]>(api.runs, 3000)
}

export function useRun(id: string) {
  return usePolled<Run>(() => api.run(id), 2000, [id])
}

const ownerKey = "factory.owner"

// The person using this page. There is no sign-in yet; the name is what
// Factory records as the one who triggered a run or answered a request.
export function useOwner(): [string, (name: string) => void] {
  const [owner, setOwner] = useState(() => localStorage.getItem(ownerKey) ?? "")
  return [
    owner,
    (name: string) => {
      localStorage.setItem(ownerKey, name)
      setOwner(name)
    },
  ]
}
