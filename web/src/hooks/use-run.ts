import { signedInName, useAuth } from "@/hooks/use-auth"
import { createContext, createElement, useContext, useEffect, useRef, useState, type ReactNode } from "react"

import { api, eventsURL, type FactoryEvent, type Project, type Run, type RunScope } from "@/lib/api"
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
  // set shows what a change answered at once, ahead of the next load.
  return { data, error, refresh: () => setTick((n) => n + 1), set: setData }
}

interface Listed<T> {
  data?: T[]
  error?: string
  refresh: () => void
  set: (data: T[]) => void
}

const RunsContext = createContext<Listed<Run>>({ refresh: () => {}, set: () => {} })
const ProjectsContext = createContext<Listed<Project>>({ refresh: () => {}, set: () => {} })

// RunsProvider polls the runs and the projects once for the whole
// interface: one's own, or with scope "all" every one, which the server
// allows admins only. Projects change seldom; a change made here refreshes
// them at once.
export function RunsProvider({ scope, children }: { scope: RunScope; children: ReactNode }) {
  const runs = usePolled<Run[]>(() => api.runs(scope), 3000, [scope])
  const projects = usePolled<Project[]>(() => api.projects(scope), 20000, [scope])
  return createElement(RunsContext.Provider, { value: runs }, createElement(ProjectsContext.Provider, { value: projects }, children))
}

export function useRuns(): Listed<Run> {
  return useContext(RunsContext)
}

export function useProjects(): Listed<Project> & { put: (p: Project) => void; drop: (id: string) => void } {
  const projects = useContext(ProjectsContext)
  const list = projects.data ?? []
  return {
    ...projects,
    // put and drop show a project as a change answered, and load the list
    // again behind it.
    put: (p) => {
      projects.set(list.some((x) => x.id === p.id) ? list.map((x) => (x.id === p.id ? p : x)) : [...list, p])
      projects.refresh()
    },
    drop: (id) => {
      projects.set(list.filter((x) => x.id !== id))
      projects.refresh()
    },
  }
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

// The person using this page: the one signed in. Factory records the name
// as the one who triggered a run or answered a request.
export function useOwner(): [string, (name: string) => void] {
  return [signedInName.current, () => {}]
}

// useOwns says whether the signed-in person decides what only a run's owner
// and admins may; without sign-in there is no one but admins.
export function useOwns(run: { owner: string } | undefined): boolean {
  const { user } = useAuth()
  return !!run && (!user || user.role === "admin" || run.owner.toLowerCase() === user.name.toLowerCase())
}
