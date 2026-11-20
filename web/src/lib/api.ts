// Client for the Factory HTTP API. The web interface uses nothing else.

export type RunState = "running" | "waiting" | "idle" | "failed" | "interrupted" | "expired"

export interface Run {
  id: string
  owner: string
  image: string
  runtime: string
  state: RunState
  sessionId?: string
  title?: string
  turns: number
  container?: string
  keep: string
  idleTimeout?: string
  config?: Record<string, string>
  created: string
  updated: string
  expiresAt?: string
  expiredWhy?: string
}

export interface ConfigChoice {
  value: string
  name: string
  description?: string
}

export interface ConfigOption {
  id: string
  name: string
  description?: string
  category?: string
  type: string
  currentValue: string
  options?: ConfigChoice[]
}

export interface AgentCommand {
  name: string
  description?: string
  hint?: string
}

export interface Catalog {
  agent: { name: string; version: string }
  options: ConfigOption[]
  commands: AgentCommand[]
  updated: string
}

export interface Settings {
  idleTimeout: string
  maxLifetime: string
  maxTurnRuntime: string
  keep: string
}

export interface FactoryEvent<T = any> {
  seq: number
  time: string
  run: string
  type: string
  data?: T
}

export interface Tool {
  id: string
  title?: string
  kind?: string
  status?: string
  diffs?: { path: string; oldText: string | null; newText: string }[]
  output?: string[]
  input?: unknown
}

export interface PermissionOption {
  id: string
  name: string
  kind: string
}

export interface Permission {
  id: string
  tool: Tool
  options: PermissionOption[]
}

export interface Question {
  id: string
  toolId?: string
  message: string
  schema: JSONSchema
}

export interface JSONSchema {
  type?: string
  title?: string
  description?: string
  properties?: Record<string, JSONSchema>
  required?: string[]
  oneOf?: { const: string; title?: string; description?: string }[]
  anyOf?: { const: string; title?: string; description?: string }[]
  enum?: string[]
  items?: JSONSchema
  default?: unknown
}

export interface Answer {
  optionId?: string
  action?: "accept" | "decline" | "cancel"
  content?: Record<string, unknown>
}

export interface Attachment {
  id: string
  mimeType: string
  name?: string
  size: number
}

export interface ImageUpload {
  name?: string
  mimeType: string
  data: string // base64
}

export interface Port {
  port: number
  url?: string
}

export interface Resolved {
  id: string
  outcome: "answered" | "cancelled" | "withdrawn"
  by?: string
  answer?: Answer
}

export interface TreeEntry {
  path: string
  dir?: boolean
  link?: boolean
  size?: number
  skipped?: boolean
}

export interface FileContent {
  path: string
  size: number
  binary?: boolean
  truncated?: boolean
  text: string
}

export interface FileStat {
  path: string
  oldPath?: string
  status: "added" | "modified" | "deleted" | "renamed"
  additions: number
  deletions: number
  binary?: boolean
}

export interface RunDiff {
  since: string
  files: FileStat[]
  patch: string
  truncated?: boolean
}

export interface GCAction {
  kind: string
  name: string
  run?: string
  do: string
  reason: string
  error?: string
}

export class APIError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(path, {
    method,
    headers: body === undefined ? undefined : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  const text = await res.text()
  let data: any = undefined
  if (text) {
    try {
      data = JSON.parse(text)
    } catch {
      data = text
    }
  }
  if (!res.ok) {
    throw new APIError(res.status, (data && data.error) || res.statusText)
  }
  return data as T
}

const run = (id: string) => `/api/runs/${encodeURIComponent(id)}`

export const api = {
  agent: () => call<Catalog>("GET", "/api/agent"),
  runs: () => call<Run[]>("GET", "/api/runs"),
  run: (id: string) => call<Run>("GET", run(id)),
  start: (body: { prompt: string; images?: ImageUpload[]; owner: string; config?: Record<string, string> }) =>
    call<Run>("POST", "/api/runs", body),
  send: (id: string, prompt: string, owner: string, images?: ImageUpload[]) =>
    call<Run>("POST", `${run(id)}/turns`, { prompt, owner, images }),
  cancel: (id: string) => call<void>("POST", `${run(id)}/cancel`),
  answer: (id: string, request: string, answer: Answer & { by?: string }) =>
    call<void>("POST", `${run(id)}/requests/${encodeURIComponent(request)}`, answer),
  setConfig: (id: string, config: Record<string, string>) => call<Run>("PUT", `${run(id)}/config`, config),
  update: (id: string, body: { idleTimeout?: string; keep?: string }) => call<Run>("PATCH", run(id), body),
  wake: (id: string) => call<Run>("POST", `${run(id)}/sandbox`),
  sleep: (id: string) => call<void>("DELETE", `${run(id)}/sandbox`),
  remove: (id: string) => call<Run>("DELETE", run(id)),
  files: (id: string) => call<{ entries: TreeEntry[]; truncated?: boolean }>("GET", `${run(id)}/files`),
  file: (id: string, path: string) =>
    call<FileContent>("GET", `${run(id)}/files/${path.split("/").map(encodeURIComponent).join("/")}`),
  diff: (id: string) => call<RunDiff>("GET", `${run(id)}/diff`),
  settings: () => call<Settings>("GET", "/api/settings"),
  saveSettings: (s: Partial<Settings>) => call<Settings>("PUT", "/api/settings", s),
  gc: (dryRun: boolean) => call<GCAction[]>("POST", `/api/gc${dryRun ? "?dryRun=1" : ""}`),
}

export const eventsURL = (id: string) => `${run(id)}/events`
export const attachmentURL = (id: string, name: string) => `${run(id)}/attachments/${encodeURIComponent(name)}`
