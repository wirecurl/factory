import { useState } from "react"
import { toast } from "sonner"

import { Button } from "@/components/ui/button"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { useAuth } from "@/hooks/use-auth"
import { usePolled } from "@/hooks/use-run"
import { api, type Catalog } from "@/lib/api"
import { defaultsChanged, defaultsFrom, defaultsOf, profileChoice, profileModel, serverProfile, type DefaultsDraft } from "@/lib/run-defaults"

import { Empty, ListCard, Page, PageHeader, Row, RowText } from "./bits"
import { choiceLabel, selectOptions } from "./composer"

// RunDefaultsPage is what the person's new runs start with when they pick
// nothing else: a worker profile and a model. A project's profile comes
// first, and the composer can change both for one run.
export function RunDefaultsPage({ catalog }: { catalog?: Catalog }) {
  const { user, refresh } = useAuth()
  const { data } = usePolled(api.profiles, 30000)
  const [draft, setDraft] = useState<DefaultsDraft>()
  const [saving, setSaving] = useState(false)
  if (!user) {
    return (
      <Page>
        <PageHeader title="Run defaults" />
        <Empty title="Defaults belong to a person">Sign in to choose the profile and the model your runs start with.</Empty>
      </Page>
    )
  }
  const workers = (data?.profiles ?? []).filter((p) => p.role === "worker")
  const fallback = workers.find((p) => p.default)
  const model = selectOptions(catalog?.options ?? []).find((o) => o.category === "model")
  const saved = defaultsOf(user.defaults, model?.id)
  const value = draft ?? saved
  const current = profileChoice(workers, value.profile)
  const fromProfile = model && (current?.config?.[model.id] ?? model.currentValue)
  const changed = defaultsChanged(saved, value)
  const save = () => {
    setSaving(true)
    api.setDefaults(defaultsFrom(value, model?.id))
      .then(refresh)
      .then(() => { setDraft(undefined); toast.success("Run defaults saved.") }, (e) => toast.error(e.message))
      .finally(() => setSaving(false))
  }
  return (
    <Page>
      <PageHeader
        title="Run defaults"
        sub="What your new runs start with when you pick nothing else. A project's profile comes first; the composer changes both for one run."
        action={<Button size="lg" disabled={!changed || saving} onClick={save}>Save</Button>}
      />
      <ListCard>
        <Row className="flex-wrap">
          <RowText className="basis-64" title="Profile" sub="How the agent works: instructions, skills, rules." />
          <Select value={value.profile} onValueChange={(profile) => setDraft({ ...value, profile })}>
            <SelectTrigger className="w-64" aria-label="Profile"><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value={serverProfile}>{fallback ? `The server's default (${fallback.name})` : "The server's default"}</SelectItem>
              {workers.map((p) => <SelectItem key={p.id} value={p.id}>{p.name}</SelectItem>)}
            </SelectContent>
          </Select>
        </Row>
        {model && (
          <Row className="flex-wrap">
            <RowText className="basis-64" title="Model" sub="Applies to runs that start from this profile." />
            <Select value={value.model} onValueChange={(m) => setDraft({ ...value, model: m })}>
              <SelectTrigger className="w-64" aria-label="Model"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value={profileModel}>{fromProfile ? `As the profile says (${choiceLabel(model, fromProfile)})` : "As the profile says"}</SelectItem>
                {model.options!.map((c) => <SelectItem key={c.value} value={c.value}>{choiceLabel(model, c.value)}</SelectItem>)}
              </SelectContent>
            </Select>
          </Row>
        )}
      </ListCard>
    </Page>
  )
}
