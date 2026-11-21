import { useEffect, useRef, useState } from "react"
import { Link } from "wouter"

import { Spinner } from "@/components/ui/spinner"
import { api } from "@/lib/api"

import { Empty, Page } from "./bits"

// WakePage is where the "asleep" page of a preview sends a signed-in person:
// it wakes the run, starts its servers, and goes back to the preview.
export function WakePage({ previewKey, port }: { previewKey: string; port: string }) {
  const [error, setError] = useState<string>()
  const [run, setRun] = useState<string>()
  const started = useRef(false)
  useEffect(() => {
    if (started.current) return
    started.current = true
    api.wakePreview(previewKey, Number(port)).then(
      ({ run, url }) => {
        setRun(run.id)
        if (url) window.location.replace(url)
        else setError("The sandbox is awake, but this server publishes no previews.")
      },
      (e) => setError(e.message),
    )
  }, [previewKey, port])
  return (
    <Page>
      {error ? (
        <Empty title="The preview could not be woken">
          {error}
          {run && (
            <>
              {" "}
              <Link href={`/runs/${run}`} className="underline underline-offset-2">Open the run</Link>
            </>
          )}
        </Empty>
      ) : (
        <div className="flex flex-col items-center gap-3 py-12 text-center">
          <Spinner />
          <p className="font-medium">Waking the sandbox</p>
          <p className="max-w-md text-muted-foreground text-sm">Its servers start again, then the preview opens. This takes a few seconds.</p>
        </div>
      )}
    </Page>
  )
}
