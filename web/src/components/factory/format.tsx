import { Badge } from "@/components/ui/badge"
import type { RunState } from "@/lib/api"
import { cn } from "@/lib/utils"
import { CircleAlertIcon, CircleDotIcon, CircleIcon, CirclePauseIcon, Loader2Icon, MessageCircleQuestionIcon } from "lucide-react"

export function ago(iso?: string): string {
  if (!iso) return ""
  const s = (Date.now() - new Date(iso).getTime()) / 1000
  if (s < 60) return "just now"
  if (s < 3600) return `${Math.floor(s / 60)} min ago`
  if (s < 86400) return `${Math.floor(s / 3600)} h ago`
  return new Date(iso).toLocaleDateString()
}

export function until(iso?: string): string {
  if (!iso) return ""
  const s = (new Date(iso).getTime() - Date.now()) / 1000
  if (s <= 0) return "now"
  if (s < 3600) return `in ${Math.ceil(s / 60)} min`
  if (s < 86400) return `in ${Math.round(s / 3600)} h`
  return `in ${Math.round(s / 86400)} days`
}

export function clock(iso: string): string {
  return new Date(iso).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })
}

const states: Record<RunState, { label: string; icon: React.ReactNode; className: string }> = {
  running: { label: "Working", icon: <Loader2Icon className="size-3 animate-spin" />, className: "text-blue-600 dark:text-blue-400" },
  waiting: {
    label: "Needs answer",
    icon: <MessageCircleQuestionIcon className="size-3" />,
    className: "bg-amber-100 text-amber-900 dark:bg-amber-950 dark:text-amber-200",
  },
  idle: { label: "Idle", icon: <CircleIcon className="size-3" />, className: "text-muted-foreground" },
  failed: { label: "Failed", icon: <CircleAlertIcon className="size-3" />, className: "text-red-600 dark:text-red-400" },
  interrupted: { label: "Interrupted", icon: <CirclePauseIcon className="size-3" />, className: "text-orange-600" },
  expired: { label: "Expired", icon: <CircleDotIcon className="size-3" />, className: "text-muted-foreground line-through" },
}

export function StateBadge({ state, className }: { state: RunState; className?: string }) {
  const s = states[state] ?? states.idle
  return (
    <Badge variant="secondary" className={cn("gap-1 rounded-full font-normal", s.className, className)}>
      {s.icon}
      {s.label}
    </Badge>
  )
}

export function runTitle(run: { title?: string; id: string }): string {
  return run.title || `Run ${run.id.slice(-6)}`
}

const languages: Record<string, string> = {
  ts: "typescript", tsx: "tsx", js: "javascript", jsx: "jsx", mjs: "javascript", cjs: "javascript",
  go: "go", py: "python", rb: "ruby", rs: "rust", java: "java", kt: "kotlin", cs: "csharp", php: "php",
  sh: "bash", bash: "bash", zsh: "bash", fish: "fish", ps1: "powershell",
  json: "json", yaml: "yaml", yml: "yaml", toml: "toml", xml: "xml", html: "html", css: "css", scss: "scss",
  md: "markdown", mdx: "mdx", sql: "sql", c: "c", h: "c", cpp: "cpp", hpp: "cpp", swift: "swift",
  dockerfile: "docker", vue: "vue", svelte: "svelte", graphql: "graphql", ini: "ini", lua: "lua",
}

export function languageOf(path: string): string {
  const base = path.split("/").pop()?.toLowerCase() ?? ""
  if (base === "dockerfile") return "docker"
  if (base === "makefile") return "make"
  return languages[base.split(".").pop() ?? ""] ?? "text"
}

export function bytes(n?: number): string {
  if (n === undefined) return ""
  if (n < 1024) return `${Math.round(n)} B`
  if (n < 1 << 20) return `${(n / 1024).toFixed(1)} KB`
  if (n < 1 << 30) return `${(n / (1 << 20)).toFixed(1)} MB`
  return `${(n / (1 << 30)).toFixed(1)} GB`
}
