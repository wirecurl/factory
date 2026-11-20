import { createContext, createElement, useContext, useEffect, useRef, useState, type ReactNode } from "react"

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

interface RunsState {
  data?: Run[]
  error?: string
  refresh: () => void
}

const RunsContext = createContext<RunsState>({ refresh: () => {} })

// RunsProvider polls the list of runs once for the whole interface.
export function RunsProvider({ children }: { children: ReactNode }) {
  return createElement(RunsContext.Provider, { value: usePolled<Run[]>(api.runs, 3000) }, children)
}

export function useRuns(): RunsState {
  return useContext(RunsContext)
}

// useNow re-renders at an interval, for anything that ticks.
export function useNow(intervalMs = 1000): number {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), intervalMs)
    return () => clearInterval(t)
  }, [intervalMs])
  return now
}

export function useRun(id: string) {
  return usePolled<Run>(() => api.run(id), 2000, [id])
}

const ownerKey = "factory.owner"
const ownerEvent = "factory:owner"

// The person using this page. There is no sign-in yet; the name is what
// Factory records as the one who triggered a run or answered a request.
// Every user of the hook sees a change at once.
export function useOwner(): [string, (name: string) => void] {
  const [owner, setOwner] = useState(() => localStorage.getItem(ownerKey) ?? "")
  useEffect(() => {
    const sync = () => setOwner(localStorage.getItem(ownerKey) ?? "")
    window.addEventListener(ownerEvent, sync)
    window.addEventListener("storage", sync)
    return () => {
      window.removeEventListener(ownerEvent, sync)
      window.removeEventListener("storage", sync)
    }
  }, [])
  return [
    owner,
    (name: string) => {
      localStorage.setItem(ownerKey, name)
      window.dispatchEvent(new Event(ownerEvent))
    },
  ]
}
