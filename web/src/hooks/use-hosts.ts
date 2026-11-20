import { createContext, createElement, useContext, useEffect, useRef, useState, type ReactNode } from "react"

import { hostsStreamURL, type HostsSnapshot } from "@/lib/api"

// A point in a connection's recent history, one per second.
export interface Sample {
  t: number
  rtt: number
  inRate: number // bytes per second received since the previous sample
  outRate: number
}

const keep = 120

interface HostsState {
  snapshot?: HostsSnapshot
  connected: boolean
  history: Map<string, Sample[]>
}

const HostsContext = createContext<HostsState>({ connected: false, history: new Map() })

// HostsProvider follows the live state of every host, once for the whole
// interface. It also keeps the last two minutes of each connection's round
// trip time and throughput, which the server does not store.
export function HostsProvider({ children }: { children: ReactNode }) {
  return createElement(HostsContext.Provider, { value: useHostsStream() }, children)
}

export function useHosts(): HostsState {
  return useContext(HostsContext)
}

function useHostsStream(): HostsState {
  const [snapshot, setSnapshot] = useState<HostsSnapshot>()
  const [connected, setConnected] = useState(false)
  const history = useRef(new Map<string, Sample[]>())
  const last = useRef(new Map<string, { t: number; bytesIn: number; bytesOut: number; since: string }>())

  useEffect(() => {
    const source = new EventSource(hostsStreamURL)
    source.onopen = () => setConnected(true)
    source.onerror = () => setConnected(false)
    source.onmessage = (m) => {
      let snap: HostsSnapshot
      try {
        snap = JSON.parse(m.data)
      } catch {
        return
      }
      const t = Date.parse(snap.time)
      for (const h of snap.hosts) {
        for (const c of h.conns) {
          const key = `${h.id}/${c.kind}`
          const prev = last.current.get(key)
          const fresh = !prev || prev.since !== c.since
          const dt = fresh ? 0 : (t - prev.t) / 1000
          // On egress the host asks and measures; the server has no figure.
          const rtt = c.kind === "egress" ? (h.info?.extra?.link?.find((d) => d.kind === "egress")?.rttMillis ?? 0) : c.rttMillis
          const sample: Sample = {
            t,
            rtt,
            inRate: dt > 0 ? Math.max(0, (c.bytesIn - prev!.bytesIn) / dt) : 0,
            outRate: dt > 0 ? Math.max(0, (c.bytesOut - prev!.bytesOut) / dt) : 0,
          }
          const list = fresh ? [] : (history.current.get(key) ?? [])
          list.push(sample)
          if (list.length > keep) list.splice(0, list.length - keep)
          history.current.set(key, list)
          last.current.set(key, { t, bytesIn: c.bytesIn, bytesOut: c.bytesOut, since: c.since })
        }
      }
      setSnapshot(snap)
    }
    return () => source.close()
  }, [])

  return { snapshot, connected, history: history.current }
}
