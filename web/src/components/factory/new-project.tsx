import { useState } from "react"
import { toast } from "sonner"
import { useLocation } from "wouter"

import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { useProjects } from "@/hooks/use-run"
import { api } from "@/lib/api"

import { Field } from "./bits"
import { RepoPicker, type RepoChoice } from "./repo-picker"

const none: RepoChoice = { repo: "", base: "" }

// NewProjectDialog makes a project: a name, and a repository if there is
// one yet. It opens the project once it is made.
export function NewProjectDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const [, navigate] = useLocation()
  const { put } = useProjects()
  const [name, setName] = useState("")
  const [repo, setRepo] = useState(none)
  const [busy, setBusy] = useState(false)
  const close = (o: boolean) => {
    if (!o) {
      setName("")
      setRepo(none)
    }
    onOpenChange(o)
  }
  const create = () => {
    setBusy(true)
    api.createProject({ name, repo: repo.repo || undefined, base: repo.repo && repo.base ? repo.base : undefined })
      .then((p) => {
        put(p)
        close(false)
        navigate(`/projects/${p.id}`)
      }, (e) => toast.error(e.message))
      .finally(() => setBusy(false))
  }
  return (
    <Dialog open={open} onOpenChange={close}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>New project</DialogTitle>
          <DialogDescription>A project holds runs, their instructions and defaults. It is yours until you add people.</DialogDescription>
        </DialogHeader>
        <form id="new-project" className="flex flex-col gap-3.5" onSubmit={(e) => { e.preventDefault(); create() }}>
          <Field label="Name">
            <Input autoFocus value={name} maxLength={80} onChange={(e) => setName(e.target.value)} placeholder="Shop" />
          </Field>
          <div className="flex flex-col gap-1.5 text-sm">
            <span className="font-medium">Repository</span>
            <div className="flex"><RepoPicker value={repo} onChange={setRepo} /></div>
            <span className="text-muted-foreground text-xs">Optional. You can connect or change it later.</span>
          </div>
        </form>
        <DialogFooter>
          <Button type="button" variant="ghost" onClick={() => close(false)}>Cancel</Button>
          <Button type="submit" form="new-project" disabled={busy || !name.trim()}>Create project</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
