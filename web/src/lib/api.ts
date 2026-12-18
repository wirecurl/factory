// Client for the Factory HTTP API. The web interface uses nothing else.

import { buildHeader, noteBuild } from "./build"

// queued is a new run that waits on the server for room on a host.
// RunScope is which runs the list holds: one's own, or, for admins, every
// run on the server.
export type RunScope = "mine" | "all"

// Visibility is who sees a run besides its owner and the admins: nobody,
// or everyone in its project.
export type Visibility = "private" | "project"

export type RunState = "queued" | "running" | "waiting" | "idle" | "failed" | "interrupted" | "expired"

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
  credential?: string
  profile?: string
  roles?: Record<string, string>
  source?: RunSource
  repo?: RunRepo
  services?: Service[]
  // mcp are the MCP servers the run's agent may use; their headers never
  // leave the server.
  mcp?: MCPServer[]
  // standing runs keep their work until someone deletes it.
  standing?: boolean
  // wakeOnVisit false keeps a visit to the preview from starting the app.
  wakeOnVisit?: boolean
  // startApp starts the app with every sandbox of the run.
  startApp?: boolean
  app?: AppState
  // crash is how the last sandbox ended when nobody stopped it, until the
  // next one starts.
  crash?: Crash
  // queue is the run's place in the server's queue while its start or its
  // message waits for room on a host, or why it could not start then.
  queue?: Queued
  created: string
  updated: string
  expiresAt?: string
  expiredWhy?: string
  // project is the project the run belongs to; absent for none.
  project?: string
  visibility?: Visibility
}

// Project is a workspace: at most one repository, defaults and
// instructions for its new runs, and the people in it, the owner first.
export interface Project {
  id: string
  name: string
  owner: string
  members: string[]
  repo?: { name: string; base?: string }
  defaults: { profile?: string; host?: string }
  instructions?: string
  runVisibility: Visibility
  created: string
  updated: string
  people: ProjectPerson[]
}

export interface ProjectPerson {
  id: string
  name: string
  owner?: boolean
}

// ProjectChange is what a person sets on a project; what is left out
// stays. repo "" removes the repository.
export interface ProjectChange {
  name?: string
  repo?: string
  base?: string
  instructions?: string
  runVisibility?: Visibility
  defaults?: Project["defaults"]
  members?: string[]
}

export interface MCPServer {
  name: string
  url: string
}

// Service is how a server of the run is started again after the sandbox
// slept: detected from the process listening on the port, or set by hand.
export interface Service {
  port: number
  command: string
  dir?: string
  detected?: boolean
}

// AppState is how the last start of the run's app went: as the
// repository's factory.yml says, or with the servers the run knows.
// Crash is how a sandbox ended that nobody stopped: "memory" when it ran
// out of memory, "killed" when something else killed it, "exited" when it
// ended by itself. limit and peak are bytes.
export type Crash = {
  cause: "memory" | "killed" | "exited"
  message: string
  limit?: number
  peak?: number
  time: string
}

export interface AppState {
  state: "starting" | "started" | "failed" | "exited" | "missing" | "stopped"
  file?: string
  setup?: string
  start?: string[]
  stage?: "file" | "setup" | "start"
  command?: string
  code?: number
  output?: string
  time: string
}

// RunSource is the system and item a run was started from, e.g. a ticket.
export interface RunSource {
  name: string
  ref?: string
  url?: string
}

// RunRepo is the GitHub repository a run works in, and its own branch.
export interface RunRepo {
  name: string
  base?: string
  branch: string
  commit?: string
  author?: { name: string; email: string }
  pullRequest?: PullRequest
}

export interface PullRequest {
  number: number
  url: string
  title: string
  state: "open" | "closed" | "merged"
  draft?: boolean
  opened: string
  by?: string
}

// A run's links: what its conversation names, the issue it came from, its
// pull request, the runs that name it and other runs of the same issues.
export interface LinkRef {
  kind: "run" | "issue"
  run?: string
  repo?: string
  number?: number
}

export interface RunBrief {
  id: string
  title?: string
  state: RunState
  container?: string
  owner: string
  repo?: string
  branch?: string
  pullRequest?: PullRequest
  updated: string
}

export interface Issue {
  number: number
  title: string
  state: "open" | "closed" | "merged"
  pull?: boolean
  url: string
  updated: string
}

export interface RunLink {
  ref: LinkRef
  how: "mentions" | "mentioned" | "source" | "pull" | "shares"
  via?: LinkRef
  time?: string
  run?: RunBrief
  issue?: Issue
}

export interface RunLinks {
  source?: RunSource
  links: RunLink[]
}

export interface GitCommit {
  sha: string
  subject: string
  author: string
  time: string
}

export interface GitStatus {
  repo: boolean
  branch?: string
  head?: string
  base?: string
  ahead: number
  behind: number
  pushed: boolean
  unpushed: number
  commits: GitCommit[]
  changes: { path: string; code: string }[]
  changeCount: number
}

export interface RunGit {
  repo?: RunRepo
  status?: GitStatus
  error?: string
  branchUrl: string
  compareUrl: string
  canPush: boolean
  // what was kept of the work when the work state went
  saved?: { commits: number; files: number; bundle?: string; patch?: string; branch?: string }
}

export interface GitResult {
  ok: boolean
  output?: string
  nothing?: boolean
  head?: string
}

export interface GitConfig {
  credential?: string
  login?: string
  userId?: number
  userName?: string
  authorName?: string
  authorEmail?: string
  branchPrefix: string
  anyBranch?: boolean
  ready?: boolean
}

export interface GitView {
  git: GitConfig
  token?: Credential
  author: { name: string; email: string }
  branch: string
}

export interface GitHubRepo {
  name: string
  private: boolean
  defaultBranch: string
  description?: string
  pushed: string
  push: boolean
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
  // set by the interface: a skill of the run's profile
  skill?: boolean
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
  // standingEvents: how far back a standing run keeps its events.
  standingEvents: string
  // compactAt: a sandbox about to sleep first has its agent compact the
  // context when it holds at least this many tokens; 0 never.
  compactAt: number
  // handOverAt: after a turn that leaves the worker's context with at
  // least this many tokens, the run goes on in a fresh session that starts
  // from a handover; 0 never.
  handOverAt: number
}

export type AsideQuestion =
  | { path: string; from: number; to: number; side: "new" | "old"; lang?: string; snippet?: string; text: string }
  | { thread: string; text: string }

export interface FactoryEvent<T = any> {
  seq: number
  time: string
  run: string
  type: string
  data?: T
  // truncated marks the first event read when older ones are gone: a
  // standing run drops turns past the server's limit.
  truncated?: boolean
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
  command?: string
  dir?: string
  // docker marks a port the sandbox's Docker publishes: it comes back with
  // the Compose services after sleep.
  docker?: boolean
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

export type ConnKind = "control" | "data" | "egress"

export interface ConnStatus {
  kind: ConnKind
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
  rttMillis?: number
}

export interface EgressInfo {
  problem?: string
  network: string
  gateway: string
  firewall: string
  requests: number
  denied: number
  failed: number
  active: number
}

// A published version of Factory, and the server's update to it.
export interface Release {
  version: string
  url: string
  published?: string
  channel: UpdateChannel
}

export interface UpdateState {
  current: string
  channel: UpdateChannel
  // updates by itself between turns
  auto: boolean
  latest?: Release
  // the latest is newer than the running version
  newer: boolean
  checked?: string
  error?: string
  // why the server cannot update itself
  manual?: string
  updating?: "loading" | "restarting" | "failed"
  updateError?: string
}

// Queued is where a run's start or message stands in the queue for room
// on a host: position 1 goes next. With error it waits no more: it could
// not start once it was its turn.
export interface Queued {
  position: number
  of: number
  since: string
  reason?: string
  need?: number
  error?: string
}

// HostMemory is a machine's memory for sandboxes: budget is what they may
// use together, the rest is kept for the system and Factory.
export interface HostMemory {
  total: number
  available: number
  budget: number
  sandboxes: SandboxMemory[]
}

export interface SandboxMemory {
  run: string
  used: number
  peak: number
  limit: number
  busy?: boolean
  app?: boolean
  // awake: a person keeps it awake; it does not sleep to make room.
  awake?: boolean
  since: string
  active: string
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
  egress?: EgressInfo
  errors?: string[]
  extra?: { link?: DialState[] }
  memory?: HostMemory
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
  updates?: UpdatesConfig
}

// How the server follows Factory's releases: the tagged releases, or the
// build of the latest commit on main; and whether it updates by itself.
export type UpdateChannel = "stable" | "dev"
export interface UpdatesConfig {
  channel?: UpdateChannel
  auto?: boolean
}

export interface WebConfig {
  https: boolean
  domain: string
  dnsCredential?: string
  email: string
  staging: boolean
}

export interface CertStatus {
  name: string
  for: "interface" | "previews"
  proof: "http" | "dns"
  state: "valid" | "obtaining" | "failed" | "waiting"
  error?: string
  issuer?: string
  staging: boolean
  notBefore?: string
  notAfter?: string
  renewFrom?: string
  attempted?: string
  obtained?: string
}

export interface PortStatus {
  addr: string
  for: string
  open: boolean
  error?: string
}

export interface DomainsView {
  web: WebConfig
  previewDomain: string
  previewScheme: "http" | "https"
  linkPublic: string
  plainPreviews: boolean
  providers: { id: string; label: string; help: string }[]
  dns?: Credential
  certificates: CertStatus[]
  ports: PortStatus[]
  previews: string
  server: string[]
  warnings: string[]
}

export interface DomainsRequest {
  https: boolean
  domain: string
  previewDomain: string
  previewScheme: "http" | "https"
  email: string
  staging: boolean
  dnsProvider: string
  dnsToken: string
}

export interface DomainsCheck {
  lookups: { name: string; for: string; addrs: string[]; server: string[]; ok: boolean; text: string }[]
  token?: { ok: boolean; zone?: string; text: string }
}

export interface ImageInfo {
  name: string
  id?: string
  size?: number
  created?: string
}

export interface ImageSync {
  image: string
  id?: string
  want?: string
  state: "ok" | "loading" | "failed" | "checking"
  error?: string
  bytes?: number
  size?: number
  checked?: string
}

export interface ImagesView {
  server: {
    image: ImageInfo
    present: boolean
    dockerfile: string
    build: { running: boolean; log: string[]; error?: string; started?: string; finished?: string }
  }
  hosts: { id: string; name: string; connected: boolean; sync?: ImageSync }[]
}

// RepoSetup is what a repository's image adds to the sandbox image, and
// that image: Debian packages, a script run as root, and the language
// versions the repository's version files pin.
export interface RepoSetup {
  repo: string
  setup: { packages?: string[]; script?: string }
  state?: {
    name: string
    present: boolean
    image: ImageInfo
    // current: built from this setup and the version files as they are.
    current: boolean
    tools?: string[]
    build: { running: boolean; log?: string[]; error?: string; started?: string; finished?: string }
  }
  // tools: the version files the repository has now.
  tools?: string[]
  toolsError?: string
}

export interface Webhook {
  id: string
  name: string
  url: string
  secret?: string
  events: string[]
  active: boolean
  created: string
  createdBy?: string
}

export interface Delivery {
  id: string
  hook: string
  event: string
  run?: string
  at: string
  attempt: number
  status?: number
  error?: string
  ms: number
}

export interface WebhooksView {
  hooks: Webhook[]
  events: { id: string; text: string }[]
  deliveries: Delivery[]
}

export type UserRole = "admin" | "member"

export interface PasskeyView {
  id: string
  name: string
  rpId: string
  created: string
  lastUsed?: string
  synced: boolean
}

export interface UserView {
  id: string
  name: string
  role: UserRole
  created: string
  lastSeen?: string
  passkeys: PasskeyView[]
  defaults?: RunDefaults
}

// RunDefaults are what a person's new runs start with when nothing else is
// picked: a worker profile, and options such as the model on top of it.
export interface RunDefaults {
  profile?: string
  config?: Record<string, string>
}

export interface AuthState {
  needsSetup: boolean
  user?: UserView
  rpId?: string
  passkeyProblem?: string
}

export interface APIKey {
  id: string
  name: string
  hint: string
  created: string
  lastUsed?: string
}

export interface Invite {
  hash: string
  name: string
  role: UserRole
  by: string
  created: string
  expires: string
}

type Ceremony = { flow: string; options: Record<string, any> }

export type CredentialKind = "claude-subscription" | "anthropic-api-key"

export interface CredentialKindInfo {
  kind: CredentialKind
  provider: string
  label: string
  env: string
  prefix: string
  help: string
  // How to get such a secret, one step each. Text in backticks is to type.
  steps?: string[]
  // personal kinds belong to one person, as a subscription does
  personal?: boolean
}

// MeterUse is what requests through the server used, counted from the
// provider's answers. Cost is in US dollars at the list prices: money for an
// API key, the equivalent value for a subscription. Unpriced counts answers
// from models without a known price, which add nothing to it.
export interface MeterUse {
  requests: number
  tokens: { input: number; cacheWrite: number; cacheHour?: number; cacheRead: number; output: number }
  cost: number
  unpriced?: number
}

// RunUsage is what a run's agents used, in all and per model.
export interface RunUsage extends MeterUse {
  models: Record<string, MeterUse>
  updated?: string
}

// CredentialWindow is a subscription's use of one window, in percent, with its
// reset in seconds since the epoch. Full means the provider refuses requests
// until then.
export interface CredentialWindow {
  used: number
  resets?: number
  full?: boolean
}

export interface Credential {
  id: string
  name: string
  kind: CredentialKind
  provider: string
  // owner is the id of the person a personal credential belongs to;
  // ownerName their name
  owner?: string
  ownerName?: string
  hint: string
  default: boolean
  created: string
  expiresAt?: string
  lastUsed?: string
  requests: number
  lastStatus?: number
  lastError?: string
  lastErrorAt?: string
  limits?: Record<string, string>
  limitsAt?: string
  // The server's reading of the limits, as of the answer.
  usage?: { five?: CredentialWindow; week?: CredentialWindow }
  // What this server's runs used of it in the last five hours and seven
  // days. The provider's percentages count every use of the account.
  factory?: { five: MeterUse; week: MeterUse }
  check?: { at: string; ok: boolean; message: string }
}

export type Role = "worker" | "advisor"

export interface Profile {
  id: string
  name: string
  role: Role
  agent: string
  config?: Record<string, string>
  credential?: string
  default: boolean
  cadence?: "turn" | "end"
  strictness?: "relaxed" | "normal" | "strict"
  instructions?: string
  skills?: string[]
  helpers?: string[]
  allow?: string[]
  deny?: string[]
  onlyTheseRules?: boolean
  builtin?: string
  changed?: boolean
  created: string
  updated: string
}

export interface Skill {
  id: string
  name: string
  description: string
  body: string
  builtin?: string
  changed: boolean
  created: string
  updated: string
}

export interface Helper {
  id: string
  name: string
  description: string
  tools?: string[]
  model?: "" | "haiku" | "sonnet" | "opus"
  body: string
  builtin?: string
  changed: boolean
  created: string
  updated: string
}

export interface RoleText {
  text: string
  default: string
  custom: boolean
}

export interface LibraryView {
  skills: Skill[]
  helpers: Helper[]
  roles: Record<Role, RoleText>
}

export interface ProfilesView {
  profiles: Profile[]
  agents: AgentKind[]
  // How each role beside the worker takes part in new runs.
  roles: Record<string, { on: boolean }>
}

export interface AgentKind {
  id: string
  name: string
  provider: string
}

export interface EgressPolicy {
  open: boolean
  allow: string[]
}

export interface EgressEntry {
  id: number
  time: string
  host: string
  run: string
  // mcp targets are the server's name and its host
  kind: "api" | "tunnel" | "git" | "mcp"
  target: string
  decision: "allowed" | "denied" | "failed" | ""
  status?: number
  up: number
  down: number
  millis: number
  credential?: string
  note?: string
  open?: boolean
}

export interface EgressTotals {
  requests: number
  denied: number
  failed: number
  up: number
  down: number
  open: number
}

export interface EgressView {
  policy: EgressPolicy
  defaultAllow: string[]
  entries: EgressEntry[]
  totals: EgressTotals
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
  noteBuild(res.headers.get(buildHeader))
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
    // A session that ended shows the sign-in screen again.
    if (res.status === 401 && !path.startsWith("/api/auth/")) window.dispatchEvent(new Event("factory:signed-out"))
    throw new APIError(res.status, (data && data.error) || res.statusText)
  }
  return data as T
}

// callText is call for an answer that is plain text, which must not be
// read as JSON even when it looks like it.
async function callText(path: string): Promise<string> {
  const res = await fetch(path)
  noteBuild(res.headers.get(buildHeader))
  const text = await res.text()
  if (!res.ok) {
    if (res.status === 401) window.dispatchEvent(new Event("factory:signed-out"))
    let msg = res.statusText
    try {
      msg = JSON.parse(text).error || msg
    } catch {
      // not JSON: the status says it
    }
    throw new APIError(res.status, msg)
  }
  return text
}

// LogSource is something in an awake sandbox whose output can be read: the
// server on a port ("port:3000"), a Compose service ("compose:postgres"),
// or how Factory started the Compose services ("compose").
export interface LogSource {
  id: string
  label: string
  // ended: the server no longer runs; what it printed is still there.
  ended?: boolean
}

const run = (id: string) => `/api/runs/${encodeURIComponent(id)}`

export const api = {
  agent: () => call<Catalog>("GET", "/api/agent"),
  runs: (scope: RunScope) => call<Run[]>("GET", scope === "all" ? "/api/runs?scope=all" : "/api/runs"),
  run: (id: string) => call<Run>("GET", run(id)),
  projects: (scope: RunScope) => call<Project[]>("GET", scope === "all" ? "/api/projects?scope=all" : "/api/projects"),
  createProject: (change: ProjectChange & { name: string }) => call<Project>("POST", "/api/projects", change),
  updateProject: (id: string, change: ProjectChange) => call<Project>("PATCH", `/api/projects/${encodeURIComponent(id)}`, change),
  removeProject: (id: string) => call<void>("DELETE", `/api/projects/${encodeURIComponent(id)}`),
  // people are everyone who may use the server, to add to a project
  people: () => call<{ id: string; name: string }[]>("GET", "/api/people"),
  start: (body: {
    prompt: string
    images?: ImageUpload[]
    owner: string
    host?: string
    config?: Record<string, string>
    profile?: string
    credential?: string
    roles?: Record<string, string>
    repo?: string
    base?: string
    project?: string
    visibility?: Visibility
  }) =>
    call<Run>("POST", "/api/runs", body),
  send: (id: string, prompt: string, owner: string, images?: ImageUpload[]) =>
    call<Run>("POST", `${run(id)}/turns`, { prompt, owner, images }),
  cancel: (id: string) => call<void>("POST", `${run(id)}/cancel`),
  handOver: (id: string) => call<Run>("POST", `${run(id)}/handover`),
  // ask puts a question about lines of the code to a session that only
  // reads, beside the agent; a follow-up names the thread instead.
  ask: (id: string, q: AsideQuestion) => call<{ id: string; thread: string }>("POST", `${run(id)}/asides`, q),
  answer: (id: string, request: string, answer: Answer & { by?: string }) =>
    call<void>("POST", `${run(id)}/requests/${encodeURIComponent(request)}`, answer),
  setConfig: (id: string, config: Record<string, string>) => call<Run>("PUT", `${run(id)}/config`, config),
  update: (
    id: string,
    body: {
      idleTimeout?: string
      keep?: string
      roles?: Record<string, string>
      services?: Service[]
      wakeOnVisit?: boolean | "default"
      startApp?: boolean
      credential?: string
      // another worker profile of the run's agent; only its owner and admins
      profile?: string
      standing?: boolean
      // project "" takes the run out of every project
      project?: string
      visibility?: Visibility
    },
  ) => call<Run>("PATCH", run(id), body),
  // decideApp answers what to do when the repository has no factory.yml:
  // a run of its own sets the app up, the agent starts it in this run, or
  // the repository's runs stop asking ("ask" takes that back).
  decideApp: (id: string, decision: "setup" | "here" | "never" | "ask") => call<Run>("POST", `${run(id)}/app`, { decision }),
  // decideReach settles a destination off the allowlist the run asks for.
  decideReach: (id: string, target: string, decision: "run" | "always" | "no") =>
    call<Run>("POST", `${run(id)}/reach`, { target, decision }),
  logSources: (id: string) => call<LogSource[]>("GET", `${run(id)}/logs`),
  log: (id: string, source: string) => callText(`${run(id)}/logs?source=${encodeURIComponent(source)}`),
  wake: (id: string, services = false) => call<Run>("POST", `${run(id)}/sandbox`, services ? { services } : undefined),
  wakePreview: (key: string, port: number) =>
    call<{ run: Run; url: string }>("POST", `/api/previews/${encodeURIComponent(key)}/${port}/wake`),
  sleep: (id: string) => call<void>("DELETE", `${run(id)}/sandbox`),
  // stopApp ends the app's servers and stops its Compose services; the
  // sandbox and the agent go on.
  stopApp: (id: string) => call<void>("POST", `${run(id)}/app/stop`),
  remove: (id: string) => call<Run>("DELETE", run(id)),
  files: (id: string) => call<{ entries: TreeEntry[]; truncated?: boolean }>("GET", `${run(id)}/files`),
  file: (id: string, path: string) =>
    call<FileContent>("GET", `${run(id)}/files/${path.split("/").map(encodeURIComponent).join("/")}`),
  diff: (id: string) => call<RunDiff>("GET", `${run(id)}/diff`),
  runUsage: (id: string) => call<RunUsage>("GET", `${run(id)}/usage`),
  version: () => call<{ version: string; build: string }>("GET", "/api/version"),
  release: () => call<UpdateState>("GET", "/api/update"),
  checkRelease: () => call<UpdateState>("POST", "/api/update/check"),
  updateServer: () => call<UpdateState>("POST", "/api/update"),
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
  authState: () => call<AuthState>("GET", "/api/auth/state"),
  invite: (token: string) => call<{ name: string; role: UserRole; expires: string }>("GET", `/api/auth/invite?token=${encodeURIComponent(token)}`),
  registerBegin: (body: { kind: "setup" | "invite" | "add"; token?: string; name?: string }) => call<Ceremony>("POST", "/api/auth/register/begin", body),
  registerFinish: (flow: string, answer: unknown) => call<UserView>("POST", `/api/auth/register/finish?flow=${encodeURIComponent(flow)}`, answer),
  loginBegin: () => call<Ceremony>("POST", "/api/auth/login/begin"),
  loginFinish: (flow: string, answer: unknown) => call<UserView>("POST", `/api/auth/login/finish?flow=${encodeURIComponent(flow)}`, answer),
  logout: () => call<void>("POST", "/api/auth/logout"),
  me: () => call<{ user: UserView; keys: APIKey[] }>("GET", "/api/me"),
  removePasskey: (id: string) => call<void>("DELETE", `/api/me/passkeys/${encodeURIComponent(id)}`),
  setDefaults: (d: RunDefaults) => call<UserView>("PUT", "/api/me/defaults", d),
  newKey: (name: string) => call<{ key: APIKey; secret: string }>("POST", "/api/me/keys", { name }),
  removeKey: (id: string) => call<void>("DELETE", `/api/me/keys/${encodeURIComponent(id)}`),
  users: () => call<{ users: UserView[]; invites: Invite[] }>("GET", "/api/users"),
  newInvite: (name: string, role: UserRole) => call<{ invite: Invite; token: string }>("POST", "/api/users/invites", { name, role }),
  removeInvite: (hash: string) => call<void>("DELETE", `/api/users/invites/${hash}`),
  setUserRole: (id: string, role: UserRole) => call<UserView>("PATCH", `/api/users/${encodeURIComponent(id)}`, { role }),
  removeUser: (id: string) => call<void>("DELETE", `/api/users/${encodeURIComponent(id)}`),
  webhooks: () => call<WebhooksView>("GET", "/api/webhooks"),
  addWebhook: (b: { name: string; url: string; events: string[] }) => call<Webhook>("POST", "/api/webhooks", b),
  updateWebhook: (id: string, b: { active?: boolean; events?: string[]; name?: string; url?: string }) => call<Webhook>("PATCH", `/api/webhooks/${id}`, b),
  removeWebhook: (id: string) => call<void>("DELETE", `/api/webhooks/${id}`),
  testWebhook: (id: string) => call<Delivery>("POST", `/api/webhooks/${id}/test`),
  images: () => call<ImagesView>("GET", "/api/images"),
  buildImage: () => call<ImagesView>("POST", "/api/images/build"),
  repoSetups: () => call<RepoSetup[]>("GET", "/api/images/repos"),
  repoSetup: (repo: string) => call<RepoSetup>("GET", `/api/images/repos/${repo}`),
  putRepoSetup: (repo: string, setup: RepoSetup["setup"]) => call<RepoSetup>("PUT", `/api/images/repos/${repo}`, setup),
  buildRepoImage: (repo: string) => call<RepoSetup>("POST", `/api/images/repos/${repo}/build`),
  removeRepoSetup: (repo: string) => call<void>("DELETE", `/api/images/repos/${repo}`),
  syncHostImage: (id: string) => call<void>("POST", `/api/hosts/${encodeURIComponent(id)}/image`),
  domains: () => call<DomainsView>("GET", "/api/domains"),
  saveDomains: (d: DomainsRequest) => call<DomainsView>("PUT", "/api/domains", d),
  checkDomains: () => call<DomainsCheck>("POST", "/api/domains/check"),
  credentials: () => call<{ kinds: CredentialKindInfo[]; credentials: Credential[] }>("GET", "/api/credentials"),
  addCredential: (body: { name: string; kind: CredentialKind; secret: string; owner?: string }) => call<Credential>("POST", "/api/credentials", body),
  updateCredential: (id: string, body: { name?: string; default?: boolean; owner?: string }) =>
    call<Credential>("PATCH", `/api/credentials/${encodeURIComponent(id)}`, body),
  removeCredential: (id: string) => call<void>("DELETE", `/api/credentials/${encodeURIComponent(id)}`),
  checkCredential: (id: string) => call<Credential>("POST", `/api/credentials/${encodeURIComponent(id)}/check`),
  profiles: () => call<ProfilesView>("GET", "/api/profiles"),
  setRole: (role: Role, on: boolean) => call<ProfilesView>("PUT", `/api/profiles/roles/${role}`, { on }),
  saveProfile: (p: Partial<Profile>) =>
    p.id ? call<Profile>("PUT", `/api/profiles/${encodeURIComponent(p.id)}`, p) : call<Profile>("POST", "/api/profiles", p),
  removeProfile: (id: string) => call<void>("DELETE", `/api/profiles/${encodeURIComponent(id)}`),
  library: () => call<LibraryView>("GET", "/api/library"),
  saveSkill: (k: Partial<Skill>) =>
    k.id ? call<Skill>("PUT", `/api/library/skills/${encodeURIComponent(k.id)}`, k) : call<Skill>("POST", "/api/library/skills", k),
  saveHelper: (h: Partial<Helper>) =>
    h.id ? call<Helper>("PUT", `/api/library/helpers/${encodeURIComponent(h.id)}`, h) : call<Helper>("POST", "/api/library/helpers", h),
  resetLibraryEntry: (id: string) => call<Skill | Helper>("POST", `/api/library/${encodeURIComponent(id)}/reset`),
  resetProfile: (id: string) => call<Profile>("POST", `/api/profiles/${encodeURIComponent(id)}/reset`),
  removeLibraryEntry: (id: string) => call<void>("DELETE", `/api/library/${encodeURIComponent(id)}`),
  saveRoleText: (role: Role, text: string, reset = false) => call<RoleText>("PUT", `/api/library/roles/${role}`, { text, reset }),
  git: () => call<GitView>("GET", "/api/git"),
  saveGit: (b: { token?: string; removeToken?: boolean; authorName: string; authorEmail: string; branchPrefix: string; anyBranch: boolean; ready: boolean }) =>
    call<GitView>("PUT", "/api/git", b),
  repos: (fresh = false) => call<GitHubRepo[]>("GET", `/api/git/repos${fresh ? "?fresh=1" : ""}`),
  runGit: (id: string) => call<RunGit>("GET", `${run(id)}/git`),
  runLinks: (id: string) => call<RunLinks>("GET", `${run(id)}/links`),
  issues: (repo: string, q: string) => call<Issue[]>("GET", `/api/git/repos/${repo.split("/").map(encodeURIComponent).join("/")}/issues?q=${encodeURIComponent(q)}`),
  gitCommit: (id: string, message: string) => call<GitResult>("POST", `${run(id)}/git/commit`, { message }),
  gitPush: (id: string) => call<GitResult>("POST", `${run(id)}/git/push`),
  openPull: (id: string, b: { title?: string; body?: string; draft?: boolean }) => call<PullRequest>("POST", `${run(id)}/pull-request`, b),
  egress: (run?: string, limit = 200) =>
    call<EgressView>("GET", `/api/egress?limit=${limit}${run ? `&run=${encodeURIComponent(run)}` : ""}`),
  saveEgressPolicy: (p: EgressPolicy) => call<EgressView>("PUT", "/api/egress/policy", p),
}

export const eventsURL = (id: string) => `${run(id)}/events`
export const savedURL = (id: string, name: string) => `${run(id)}/saved/${encodeURIComponent(name)}`
export const hostsStreamURL = "/api/hosts/stream"
export const attachmentURL = (id: string, name: string) => `${run(id)}/attachments/${encodeURIComponent(name)}`
