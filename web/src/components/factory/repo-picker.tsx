import { useEffect, useState } from "react"
import { Link } from "wouter"
import { ChevronDownIcon, FolderGit2Icon, GitBranchIcon, LockIcon, XIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "@/components/ui/command"
import { Input } from "@/components/ui/input"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { usePolled } from "@/hooks/use-run"
import { api, type GitHubRepo } from "@/lib/api"
import { cn } from "@/lib/utils"

import { ago } from "./format"

export interface RepoChoice {
  repo: string
  base: string
}

const remembered = "factory.repo"

// useRepoChoice is the repository a new run works in, remembered in the
// browser.
export function useRepoChoice() {
  const [choice, setChoice] = useState<RepoChoice>(() => {
    try {
      const v = JSON.parse(localStorage.getItem(remembered) ?? "null")
      if (v && typeof v.repo === "string") return { repo: v.repo, base: v.base ?? "" }
    } catch {}
    return { repo: "", base: "" }
  })
  const set = (c: RepoChoice) => {
    setChoice(c)
    localStorage.setItem(remembered, JSON.stringify(c))
  }
  return [choice, set] as const
}

const namePattern = /^[A-Za-z0-9][A-Za-z0-9-]*\/[A-Za-z0-9._-]+$/

// RepoPicker chooses the GitHub repository and branch a new run starts
// from, or none: the run then starts in an empty directory. empty names the
// choice of none on the button; without branch, the branch is not asked.
export function RepoPicker({ value, onChange, disabled, empty = "No repository", branch = true }: {
  value: RepoChoice
  onChange: (c: RepoChoice) => void
  disabled?: boolean
  empty?: string
  branch?: boolean
}) {
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState("")
  const { data: git } = usePolled(api.git, 60000)
  const connected = !!git?.token
  const { data: repos, error } = usePolled<GitHubRepo[] | undefined>(() => (open && connected ? api.repos() : Promise.resolve(undefined)), 0, [open, connected])
  const [list, setList] = useState<GitHubRepo[]>()
  useEffect(() => {
    if (repos) setList(repos)
  }, [repos])
  const typed = query.trim().replace(/^https?:\/\/github\.com\//, "").replace(/\.git$/, "").replace(/\/$/, "")
  const offerTyped = namePattern.test(typed) && !typed.includes("..") && !(list ?? []).some((r) => r.name.toLowerCase() === typed.toLowerCase())
  const pick = (repo: string, base = "") => {
    onChange({ repo, base })
    setQuery("")
  }
  const current = list?.find((r) => r.name === value.repo)

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button type="button" variant="secondary" size="lg" disabled={disabled} className="min-w-0 shrink" aria-label="Repository">
          <FolderGit2Icon className="size-4 shrink-0" />
          <span className="truncate">{value.repo ? value.repo.split("/")[1] : empty}</span>
          {value.repo && value.base && <span className="hidden truncate font-normal text-muted-foreground sm:inline">{value.base}</span>}
          <ChevronDownIcon className="size-3.5 shrink-0 text-muted-foreground" />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-96 p-0">
        <Command shouldFilter>
          <CommandInput placeholder={connected ? "Search your repositories, or owner/name" : "owner/name of a public repository"} value={query} onValueChange={setQuery} />
          <CommandList className="max-h-72">
            {!offerTyped && (
              <CommandEmpty>
                {error ? error : connected ? (list ? "No repository matches." : "Loading…") : "Type owner/name."}
              </CommandEmpty>
            )}
            {/* The typed name is always offered, outside the filter: its
                value would change with every key, and cmdk filters on
                the old one, which hid it when nothing else matched. */}
            {offerTyped && (
              <CommandGroup forceMount>
                <CommandItem forceMount value="__typed" onSelect={() => { pick(typed); setOpen(false) }}>
                  <FolderGit2Icon />
                  <span className="mono flex-1 truncate">{typed}</span>
                </CommandItem>
              </CommandGroup>
            )}
            <CommandGroup>
              <CommandItem value="__none" onSelect={() => { pick(""); setOpen(false) }}>
                <XIcon strokeWidth={2.5} className="text-muted-foreground" />
                <span className="flex-1">No repository</span>
                <span className="text-muted-foreground text-xs">an empty directory</span>
              </CommandItem>
              {(list ?? []).map((r) => (
                <CommandItem key={r.name} value={r.name} onSelect={() => { pick(r.name); setOpen(false) }} className={cn(r.name === value.repo && "bg-accent/60")}>
                  {r.private ? <LockIcon className="text-muted-foreground" /> : <FolderGit2Icon className="text-muted-foreground" />}
                  <span className="flex min-w-0 flex-1 flex-col">
                    <span className="truncate">{r.name}</span>
                    {r.description && <span className="truncate text-muted-foreground text-xs">{r.description}</span>}
                  </span>
                  <span className="shrink-0 text-muted-foreground text-xs">{ago(r.pushed)}</span>
                </CommandItem>
              ))}
            </CommandGroup>
          </CommandList>
        </Command>
        {branch && value.repo && (
          <label className="flex items-center gap-2 border-t px-4.5 py-2.5">
            <GitBranchIcon className="size-4 shrink-0 text-muted-foreground" />
            <span className="shrink-0 text-sm">Start from</span>
            <Input
              className="mono h-8 flex-1"
              placeholder={current?.defaultBranch ?? "the default branch"}
              value={value.base}
              onChange={(e) => onChange({ ...value, base: e.target.value.trim() })}
            />
          </label>
        )}
        {git && !connected && (
          <p className="border-t px-4.5 py-2.5 text-muted-foreground text-xs">
            Without a GitHub token, runs clone public repositories only and cannot push.{" "}
            <Link href="/settings/git" className="underline underline-offset-2" onClick={() => setOpen(false)}>Connect GitHub</Link>
          </p>
        )}
      </PopoverContent>
    </Popover>
  )
}
