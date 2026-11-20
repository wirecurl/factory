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
  host?: string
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

// Limits are the subscription limits the agent reports, such as the
// five-hour and the weekly window. Utilization is a fraction, resetsAt in
// seconds since the epoch.
export interface Limits {
  status?: string
  rateLimitType?: string
  resetsAt?: number
  unifiedWindows?: Record<string, { utilization?: number; resetsAt?: number; status?: string }>
}

export interface Catalog {
  agent: { name: string; version: string }
  options: ConfigOption[]
  commands: AgentCommand[]
  limits?: Limits
  limitsAt?: string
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

export interface ConnStatus {
  kind: "control" | "data"
  remote: string
  since: string
  tlsVersion: string
  cipher: string
  certSerial: string
  certExpires: string
  hostVersion: string
  rttMillis: number
  lastPing: string
  pingFailures: number
  bytesIn: number
  bytesOut: number
  streamsActive: number
  maxStreams: number
}

export interface SyncStatus {
  state: "off" | "starting" | "live" | "retrying"
  since: string
  runs: number
  events: number
  lastEvent?: string
  lastTick?: string
  lastError?: string
}

export interface DialState {
  kind: string
  state: "connecting" | "connected" | "waiting"
  since: string
  attempts: number
  lastError?: string
  nextAttempt?: string
}

export interface HostInfo {
  name: string
  version: string
  os: string
  arch: string
  cpus: number
  memTotal: number
  memFree: number
  diskFree: number
  diskTotal: number
  load1: number
  docker: string
  runtime: string
  image: string
  imageReady: boolean
  sandboxes: number
  runs: number
  started: string
  time: string
  errors?: string[]
  extra?: { link?: DialState[] }
}

export interface HostView {
  id: string
  name: string
  local?: boolean
  created: string
  certSerial: string
  certFingerprint: string
  certExpires: string
  removed?: string
  removedWhy?: string
  lastSeen?: string
  connected: boolean
  conns: ConnStatus[]
  sync: SyncStatus
  info?: HostInfo
  infoAt?: string
  infoError?: string
  runs: number
}

export interface LinkEvent {
  time: string
  host?: string
  kind?: string
  what: string
  detail?: string
}

export interface HostsSnapshot {
  time: string
  hosts: HostView[]
  log: LinkEvent[]
}

export interface JoinToken {
  hash: string
  name: string
  created: string
  expires: string
  usedBy?: string
  used?: string
}

export interface ServerInfo {
  version: string
  apiAddr: string
  linkListen: string
  caFingerprint: string
  previewAddr?: string
  dataDir: string
  binarySum: string
}

export interface ServerConfig {
  linkPublic: string
  previewDomain: string
  previewScheme: "http" | "https"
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
  start: (body: { prompt: string; images?: ImageUpload[]; owner: string; host?: string; config?: Record<string, string> }) =>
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
  hosts: () => call<HostView[]>("GET", "/api/hosts"),
  hostLog: (host?: string) => call<LinkEvent[]>("GET", `/api/hosts/log${host ? `?host=${encodeURIComponent(host)}` : ""}`),
  tokens: () => call<JoinToken[]>("GET", "/api/hosts/tokens"),
  newToken: (name: string) => call<{ token: JoinToken; command: string; server: string }>("POST", "/api/hosts/tokens", { name }),
  revokeToken: (hash: string) => call<void>("DELETE", `/api/hosts/tokens/${hash}`),
  removeHost: (id: string) => call<void>("DELETE", `/api/hosts/${encodeURIComponent(id)}`),
  server: () => call<{ info: ServerInfo; config: ServerConfig }>("GET", "/api/server"),
  saveServerConfig: (c: ServerConfig) => call<{ info: ServerInfo; config: ServerConfig }>("PUT", "/api/server/config", c),
}

export const eventsURL = (id: string) => `${run(id)}/events`
export const hostsStreamURL = "/api/hosts/stream"
export const attachmentURL = (id: string, name: string) => `${run(id)}/attachments/${encodeURIComponent(name)}`
