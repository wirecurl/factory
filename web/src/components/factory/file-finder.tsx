import { useMemo, type ReactNode } from "react"
import { FileDiffIcon, FileIcon } from "lucide-react"

import { Command, CommandDialog, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "@/components/ui/command"

import { splitPath } from "./format"

// FileFinder finds a file of the run by its path, the changed ones first,
// and opens it in the result.
export function FileFinder({ open, onOpenChange, files, changed, onPick }: {
  open: boolean
  onOpenChange: (open: boolean) => void
  // every file there is or was, and those the run changed
  files: Set<string>
  changed: string[]
  onPick: (path: string) => void
}) {
  const rest = useMemo(() => {
    const skip = new Set(changed)
    return [...files].filter((p) => !skip.has(p)).sort()
  }, [files, changed])
  const item = (path: string, icon: ReactNode) => {
    const { name, dir } = splitPath(path)
    return (
      <CommandItem
        key={path}
        value={path}
        onSelect={() => {
          onOpenChange(false)
          onPick(path)
        }}
      >
        {icon}
        <span className="mono shrink-0 text-[12px]">{name}</span>
        {dir && <span className="mono min-w-0 truncate text-[12px] text-muted-foreground">{dir}</span>}
      </CommandItem>
    )
  }
  return (
    <CommandDialog open={open} onOpenChange={onOpenChange} title="Open a file" description="Find a file of this run">
      <Command>
        <CommandInput placeholder="Open a file of this run" />
        <CommandList>
          <CommandEmpty>No file found.</CommandEmpty>
          {changed.length > 0 && <CommandGroup heading="Changed">{changed.map((p) => item(p, <FileDiffIcon />))}</CommandGroup>}
          {rest.length > 0 && <CommandGroup heading="Files">{rest.map((p) => item(p, <FileIcon />))}</CommandGroup>}
        </CommandList>
      </Command>
    </CommandDialog>
  )
}
