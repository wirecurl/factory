import { useRuns } from "@/hooks/use-run"
import { waitingHint } from "@/lib/overview"
import { bucket } from "@/lib/states"

import { Empty, Page, PageHeader } from "./bits"
import { NeedsYou } from "./overview-needs"

// NeedsPage is every run that waits for the user, the latest first: on a
// phone the first tab, elsewhere what the sidebar's count leads to.
export function NeedsPage() {
  const { data: runs } = useRuns()
  const waiting = (runs ?? []).filter((r) => bucket(r) === "needs-you").sort((a, b) => b.updated.localeCompare(a.updated))
  return (
    <Page className="gap-7">
      <PageHeader title="Needs you" sub={waiting.length > 0 ? waitingHint(waiting.length) : undefined} />
      {runs && waiting.length === 0 ? <Empty title="Nothing waits for you">Runs that ask a question or need a decision show up here.</Empty> : <NeedsYou runs={waiting} titled={false} />}
    </Page>
  )
}
