import { useEffect, useLayoutEffect, useRef, useState } from "react"

import { usePolled } from "@/hooks/use-run"
import { api, type LogSource } from "@/lib/api"

import { Empty, Tag } from "./bits"

// PreviewLogs shows what the sandbox's servers print: the server on each
// port, the Compose services, and how Factory started them. It reads the
// end of a log every few seconds while it is open. prefer is the source to
// show first, such as the port in view. quiet shows nothing while there is
// nothing to read, under a page that already says why.
export function PreviewLogs({ run, prefer, quiet }: { run: string; prefer?: string; quiet?: boolean }) {
  const { data: sources, error } = usePolled(() => api.logSources(run), 5000, [run])
  const [picked, setPicked] = useState<string>()
  const list = sources ?? []
  const current = list.find((s) => s.id === picked) ?? list.find((s) => s.id === prefer) ?? list[0]

  if (quiet && list.length === 0) return null
  if (error && !sources) {
    return <Empty title="The logs cannot be read">{error}</Empty>
  }
  if (sources && list.length === 0) {
    return (
      <Empty title="Nothing to read yet">
        A server shows here when its output goes to a file: one Factory started after sleep, or one the agent started
        with its output in a file. The Compose services show here too.
      </Empty>
    )
  }
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex flex-wrap items-center gap-1.5 px-3 pb-2.5">
        {list.map((s) => (
          <Tag key={s.id} selected={s.id === current?.id} onClick={() => setPicked(s.id)}>
            {label(s)}
            {s.ended && <span className="opacity-70">· ended</span>}
          </Tag>
        ))}
      </div>
      {current && <LogText key={current.id} run={run} source={current} />}
    </div>
  )
}

function label(s: LogSource) {
  return s.id.startsWith("port:") ? <>Port <span className="tnum">{s.id.slice(5)}</span></> : s.label
}

// LogText is the end of one log. It follows new lines while the reader is
// at the bottom, and stays where they scrolled to otherwise.
function LogText({ run, source }: { run: string; source: LogSource }) {
  const { data, error } = usePolled(() => api.log(run, source.id), source.ended ? 0 : 2000, [run, source.id])
  const box = useRef<HTMLPreElement>(null)
  const follow = useRef(true)
  useLayoutEffect(() => {
    const el = box.current
    if (el && follow.current) el.scrollTop = el.scrollHeight
  }, [data])
  useEffect(() => {
    follow.current = true
  }, [source.id])
  return (
    <div className="flex min-h-0 flex-1 px-3 pb-3">
      <pre
        ref={box}
        onScroll={(e) => {
          const el = e.currentTarget
          follow.current = el.scrollHeight - el.scrollTop - el.clientHeight < 24
        }}
        className="mono min-h-140 w-full flex-1 overflow-auto whitespace-pre-wrap break-all rounded-sm bg-muted px-3.5 py-3 text-xs leading-5"
      >
        {error && !data ? error : data === undefined ? "Reading…" : data || "Nothing printed yet."}
      </pre>
    </div>
  )
}
