// Building blocks of the profile pages: a box of settings with its title
// and one line that says what it decides, rows that keep to one line each,
// and the editors of the longer fields, which open over the page so that
// no row grows taller than the others.

import { type ComponentProps, type ReactNode } from "react"
import { ChevronDownIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { Switch } from "@/components/ui/switch"
import { Textarea } from "@/components/ui/textarea"
import { lines, plural } from "@/lib/profile-view"
import { cn } from "@/lib/utils"

import { Box, SettingRow } from "./bits"

// pill is how a select sits at the right of a row: a raised pill that
// shows its value, as wide as the value up to a limit.
export const pill = "h-8 max-w-60 gap-1.5 bg-secondary text-sm transition-colors hover:bg-accent data-[state=open]:bg-accent"

// Toggle is the switch of a settings row. The off state is an outline
// with a dim knob in both themes, as components/ui/switch.tsx draws it.
export function Toggle(props: ComponentProps<typeof Switch>) {
  return <Switch {...props} />
}

// SettingsBox is a box of settings: a title, one dim line that says what
// the box decides, then its rows with nothing but space between them.
export function SettingsBox({ title, sub, aside, children, className }: {
  title: ReactNode
  sub?: ReactNode
  aside?: ReactNode
  children: ReactNode
  className?: string
}) {
  return (
    <Box className={cn("gap-1.5 px-4 pt-3.5 pb-2", className)}>
      <div className="flex min-w-0 items-start gap-3">
        <div className="flex min-w-0 flex-1 flex-col gap-0.5">
          <h2 className="font-semibold text-[15px] leading-5">{title}</h2>
          {sub && <p className="text-[12.5px] text-dim leading-4.5 text-pretty">{sub}</p>}
        </div>
        {aside && <div className="-mt-1 -mr-1 flex shrink-0 items-center gap-1">{aside}</div>}
      </div>
      <div className="flex flex-col">{children}</div>
    </Box>
  )
}

// Setting is one row of a settings box. Its name and its note keep to one
// line each, so a long value never makes one row taller than the others;
// the whole note is in the tooltip.
export function Setting({ label, note, tip, children, className }: {
  label: ReactNode
  note?: ReactNode
  tip?: string
  children?: ReactNode
  className?: string
}) {
  return (
    <SettingRow
      className={cn("min-h-12.5 py-1.5", className)}
      label={<span className="block truncate">{label}</span>}
      note={note ? <span className="block truncate" title={tip ?? (typeof note === "string" ? note : undefined)}>{note}</span> : undefined}
    >
      {children}
    </SettingRow>
  )
}

// RulesEditor is the pill of a list of rules, with how many there are. It
// opens the list as text, one rule per line; what is typed is part of the
// form at once and saved with it.
export function RulesEditor({ title, help, value, onChange, placeholder }: {
  title: string
  help: ReactNode
  value: string
  onChange: (text: string) => void
  placeholder?: string
}) {
  const n = lines(value).length
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button variant="secondary" className={cn(pill, "pr-2.5 pl-3.5 font-normal")} aria-label={`${title}: ${n === 0 ? "none" : plural(n, "rule")}`}>
          {n === 0 ? "None" : plural(n, "rule")}
          <ChevronDownIcon className="text-muted-foreground" />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-md">
        <div className="flex flex-col gap-0.5 text-sm">
          <p className="font-medium">{title}</p>
          <p className="text-muted-foreground text-pretty">{help}</p>
        </div>
        <Textarea
          autoFocus
          aria-label={title}
          className="mono max-h-[50dvh] min-h-32 overflow-y-auto"
          spellCheck={false}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          placeholder={placeholder}
        />
      </PopoverContent>
    </Popover>
  )
}

// TextDialog edits a long text of the form, such as a profile's
// instructions. Like every other field it is saved from the save bar; Done
// only closes it.
export function TextDialog({ open, onOpenChange, title, description, value, onChange, placeholder }: {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: string
  description: ReactNode
  value: string
  onChange: (text: string) => void
  placeholder?: string
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[92dvh] sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>{description}</DialogDescription>
        </DialogHeader>
        <Textarea
          aria-label={title}
          className="mono field-sizing-fixed h-[55dvh] min-h-48 resize-none overflow-y-auto text-sm"
          spellCheck={false}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          placeholder={placeholder}
        />
        <div className="flex items-center justify-end">
          <Button size="lg" onClick={() => onOpenChange(false)}>Done</Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}

// Pill is a small quiet label beside a title, such as what a profile is
// used for. Filled, not outlined: the design draws no lines.
export function Pill({ children, className }: { children: ReactNode; className?: string }) {
  return <span className={cn("inline-flex h-6 shrink-0 items-center whitespace-nowrap rounded-full bg-secondary px-2.5 text-muted-foreground text-xs", className)}>{children}</span>
}
