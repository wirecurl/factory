# Factory

Sandboxes for coding agents on your own Linux hosts, driven through open interfaces.
Working name. Concept (German): [KONZEPT.md](KONZEPT.md). Nothing here is released yet.

## What exists

One Go binary with a web interface embedded. Its only dependency outside the standard library is
`golang.org/x/net/http2`, for the connections between server and hosts.

| Command | What it does |
|---|---|
| `factory run --prompt "..."` | starts a run: fresh sandbox, agent, events as JSONL on stdout |
| `factory run --run <id> --prompt "..."` | continues a run in a new sandbox on the same work state |
| `factory serve` | the central server: HTTP API, event stream per run, web interface, cleanup every minute, the port hosts connect to, and a host of its own for this machine |
| `factory host install --server ... --token ...` | makes this machine a host of a server and sets it up as a systemd service; the web interface shows the full command |
| `factory host` | runs as a host: keeps its connections to the server open and runs sandboxes for it |
| `factory ps` | lists runs with state and when their work state expires |
| `factory gc [--dry-run]` | removes leftover sandboxes and volumes, expires old runs, and says why |
| `factory runner` | the in-sandbox side, started by the host |
| `factory inspect` | the in-sandbox side of the file tree, file and diff views |

A run is its work state (two Docker volumes) plus its event log under `/var/lib/factory/runs/<id>/`.
Under `factory serve` a sandbox stays warm after a turn, so follow-up messages need no restart and background
processes keep running. After the idle timeout (host setting, default 15 minutes, or the run's own value) it is removed, and the next message starts a
new sandbox on the same work state. `factory run` on the command line removes the sandbox after each turn.

## Build and try

Needs Linux, Docker, Go 1.26 or newer, and an image with an ACP agent (`sandbox/Dockerfile`).
gVisor is used when installed. The web interface needs Node 24 to build, not to run; without it the binary
serves only the API.

```sh
make            # web interface into internal/server/ui/dist, then bin/factory
install bin/factory /usr/local/bin/
docker build -t factory-sandbox sandbox/
export FACTORY_CREDENTIALS=/path/to/env-file   # CLAUDE_CODE_OAUTH_TOKEN=... or ANTHROPIC_API_KEY=...
factory run --owner you --set mode=bypassPermissions --prompt "Create hello.txt"
```

`--set id=value` chooses agent options such as `model=opus`, `effort=high` or `mode=plan`. On the command line
nobody can answer a permission request, so pick a mode that does not ask. `--attach shot.png` sends a picture
with the prompt.

## HTTP API

`factory serve` listens on `127.0.0.1:8080` by default. There is no authentication yet, so keep it on localhost
and reach it through an SSH tunnel. The web interface at `/` uses only this API.

| Request | What it does |
|---|---|
| `GET /api/runs`, `GET /api/runs/{id}` | lists runs, or one |
| `POST /api/runs` with `{"prompt", "owner"}`, optional `images`, `config`, `idleTimeout`, `keep` | starts a run, answers once the turn has begun |
| `POST /api/runs/{id}/turns` with `{"prompt", "owner"}`, optional `images` | sends a message; while the agent works it joins the work in progress |
| `POST /api/runs/{id}/cancel` | stops what the agent is doing; the sandbox stays awake |
| `POST /api/runs/{id}/requests/{req}` with `{"optionId"}` or `{"action", "content"}` | answers a permission request or a question |
| `PUT /api/runs/{id}/config` with `{"model": "opus", ...}` | sets agent options; they are kept and applied again in every new sandbox |
| `PATCH /api/runs/{id}` with `{"idleTimeout", "keep"}` | sets the run's own idle timeout (`0s`, `15m`, `never`, `default`) and retention |
| `POST /api/runs/{id}/sandbox` | wakes the run: starts a sandbox without giving it work |
| `DELETE /api/runs/{id}/sandbox` | puts the run to sleep: removes its sandbox now; the work state stays |
| `DELETE /api/runs/{id}` | removes the run's work state now; record and event log stay |
| `GET /api/runs/{id}/files`, `GET /api/runs/{id}/files/{path}` | the work tree, one file; also while the run sleeps |
| `GET /api/runs/{id}/diff` | everything the run changed since its first sandbox started |
| `GET /api/runs/{id}/attachments/{name}` | a picture sent to the run, as named in its `user.message` event |
| `GET /api/runs/{id}/events` | server-sent events; resume with `?after=<seq>` or `Last-Event-ID` |
| `GET /api/agent` | what the host last learned about its agent: options (models, effort, modes) and slash commands |
| `GET /api/settings`, `PUT /api/settings` | host defaults: `idleTimeout`, `maxLifetime`, `maxTurnRuntime`, `keep` |
| `POST /api/gc?dryRun=1` | cleanup, or a preview of it with `dryRun` |

A run's state is `running`, `waiting` (the agent waits for a person to answer), `idle`, `failed`, `interrupted`
or `expired`. Whether the agent asks at all depends on its mode: `bypassPermissions` never asks, `default`
asks before changes, `plan` asks before leaving the plan. Factory itself never answers in a person's place.

The diff compares the work directory with a snapshot taken when the run's first sandbox started. The snapshot is
a separate Git directory in the run's home volume, so it works with or without a repository in `/work`.
While a run sleeps, files and diff are read by a short-lived helper container that mounts the volumes read-only
and has no network.

`images` is a list of `{"name", "mimeType", "data"}` with base64 data: PNG, JPEG, GIF or WebP, up to 5 MB each
and 10 per message. The web interface takes them from the clipboard, by drag and drop or from a file, and scales
large ones down. Pictures are kept with the event log.

## Previews

`factory serve --preview-addr :80` publishes every port something listens on inside a sandbox, at
`http://<port>-<key>.<domain>/`. The key is random per run and stays the same across sandboxes; whoever has the
address can open it. The runner watches the sandbox's listening sockets and reports them as `preview.ports`
events with their addresses; the web interface shows them in the Preview tab.

Without `--preview-domain` the domain is `<public IPv4>.sslip.io`, which resolves without any DNS setup. With a
domain of your own, point a wildcard record such as `*.preview.example.com` at the machine. The preview listener
answers nothing but these addresses, never the API.

The host reaches a port through the runner, which forwards to localhost inside the sandbox, so dev servers that
listen on localhost only work too. The app sees `Host: localhost:<port>` as on a developer's machine, and
redirects to its localhost address are rewritten. WebSockets, such as hot reload, pass through. Using a preview
keeps the sandbox awake; its servers end when it goes to sleep.

Previews are plain HTTP for now. For HTTPS put a proxy that terminates TLS in front, with a wildcard
certificate for your domain, and start with `--preview-scheme https`.

## Server and hosts

The server keeps a copy of every run record and the full event log of every run. Hosts hold the work state
(the volumes) and run the sandboxes. A run stays on the host it started on.

Each host keeps three connections open to the server's link port (`--link-addr`, default `:7443`): control for
commands and events, data for previews, and egress for everything its sandboxes send out. All are TLS 1.3 with
certificates on both sides, from an authority the server creates on first start. On control and data the server
makes its requests to the host with HTTP/2, so hosts need no open port and can sit behind NAT; on egress the host
asks. The server pings control and data every five seconds, the host pings egress.

Adding a host: in the web interface, Hosts, "Add host". That makes a one-time token, valid for an hour, and one
command for the new machine. The command downloads Factory from the server, checks its SHA-256, joins with the
token and the authority's fingerprint, and installs the systemd service `factory-host`. The host makes its own
key, which never leaves it. Removing a host closes its connections at once and refuses it from then on.

Events reach the server through a sync stream per host: on every connection the server says how many events it
has of each run, and the host sends the rest, then follows. Containers and volumes carry the id of the host
that made them, so cleanup on one host never touches another's, even on a shared Docker engine.

The Hosts page shows, live and per connection: state, round trip with its last two minutes, bytes and rate in
each direction, open streams, address, TLS version and cipher; the state of the mirroring; the machine's CPU,
load, memory, disk, Docker version and whether the sandbox image is there; the certificate; and a log of every
connection, disconnection and refused attempt.

| Request | What it does |
|---|---|
| `GET /api/hosts`, `GET /api/hosts/stream` | every host with its live state; the stream sends it every second |
| `GET /api/hosts/log?host=` | connection log |
| `POST /api/hosts/tokens` with `{"name"}` | a join token and the command that uses it |
| `DELETE /api/hosts/{id}` | removes a host |
| `GET /api/server`, `PUT /api/server/config` | the server's setup; join address, preview domain and scheme can change while it runs |

Not yet: each host needs the sandbox image locally.

## Credentials and network

Credentials live on the server only, encrypted with AES-256-GCM under a key in a file of its own (`--vault-key`,
default `$FACTORY_STATE/vault.key`, outside the data directory). Settings, Credentials takes a Claude subscription
token (`claude setup-token`) or an Anthropic API key, checks it against the provider at once (listing the models
costs nothing) and from then on shows only metadata: the last four characters, when it ends, when it was last
used, the last refusal, and the subscription's 5-hour and weekly use from the provider's rate limit headers. One
credential per provider is the default; a run keeps the one it started with while it exists.

Sandboxes never see a secret. Each host puts its sandboxes on a Docker network of their own (`--internal`, no
traffic between sandboxes) where the only peer is the host's egress gateway; a firewall rule keeps them away from
every other port of the host. The agent gets a placeholder in `CLAUDE_CODE_OAUTH_TOKEN` or `ANTHROPIC_API_KEY`
and `ANTHROPIC_BASE_URL` pointing at the gateway; everything else goes through the gateway as HTTP proxy
(`HTTPS_PROXY`). The gateway knows the run by the sandbox's address and passes each request over the egress
connection to the server, which

- puts the run's credential into model requests and sends them to the provider,
- lets other connections through (CONNECT, TLS stays end to end) only to destinations on the allowlist, or to any
  public address on ports 80 and 443 if the server is set to that, and never to private addresses,
- logs every request and connection with run, host, target, decision, bytes and duration, never headers or bodies.

Settings, Network edits the allowlist and shows the traffic live; a refused destination can be allowed from there.

| Request | What it does |
|---|---|
| `GET /api/credentials` | kinds of credential and every credential's metadata |
| `POST /api/credentials` with `{"name", "kind", "secret"}` | stores and checks a credential |
| `PATCH /api/credentials/{id}` with `{"name"}` or `{"default": true}` | renames, or makes it the default |
| `POST /api/credentials/{id}/check`, `DELETE /api/credentials/{id}` | checks it again, forgets it |
| `GET /api/egress?run=&limit=` | the policy and the latest traffic |
| `PUT /api/egress/policy` with `{"open", "allow"}` | changes where sandboxes may connect |

## Agent profiles

A profile says how an agent works: role (worker, or advisor for a second opinion), agent, its options (model,
effort, mode and whatever else the agent offers, by option id) and the credential, or the provider's default. Each
role has a default profile. A new run starts from the profile it names, or the default worker; options picked with
the run go on top. The run keeps the profile's id. Settings, Agent profiles edits them; the composer on Home picks
one. Advisor profiles also have a cadence and a strictness; advisors do not join runs yet.

Beyond the options, a profile says how its agent works: its own instructions (Markdown), skills and helpers from the
library, and rights as Claude Code permission rules (always allowed, denied, optionally only these). Every role has
standing instructions too, told to all its agents before a profile's own; Factory ships one for the advisor, and
each can be changed or reset in the interface. Settings, Skills and helpers keeps the library: skills are
instructions an agent loads when a task matches, helpers are smaller agents (Claude Code subagents) with their own
instructions, tools and model. Factory ships the helpers `scout`, `reviewer` and `security-reviewer`, written for
Claude Code after ideas from the reviewers in oh-my-pi; they can be changed, reset or deleted.

The server turns a run's profile into files and sends them with every turn and wake. The host mounts them read-only
at `/etc/claude-code`, where Claude Code reads managed instructions (`CLAUDE.md`) and settings
(`managed-settings.json`) that the agent cannot change and that win over a repository's; the runner links the
skills and helpers into `~/.claude/skills` and `~/.claude/agents`, next to any the agent made itself. Denied rules
hold in every mode, also in "Never asks". Profile changes reach a run with its next sandbox; the run's log says
what the sandbox started with.

Factory ships a starter set, in `internal/library/builtin`, that a new server has from its first start:

- profiles: Builder (the default worker), UI/UX designer, Planner, Debugger, Reviewer, Security reviewer, Operator,
  Technical writer, and the Advisor,
- skills: clarifying-requirements, planning-work, test-first, debugging-systematically, verifying-before-done,
  reviewing-changes, handling-review-feedback, reviewing-security, designing-interfaces, verifying-ui,
  finishing-work, writing-docs, fixing-ci,
- helpers: scout, reviewer, security-reviewer, test-runner, ui-checker,
- standing instructions for workers (how the sandbox, network and previews work) and for advisors.

They follow the Agent Skills format and current practice (short rules, a fixed result, gotchas), in Factory's own
words. A shipped entry nobody changed here takes the new text when a new version of Factory brings one; one changed
here keeps its changes and can be reset; a deleted one does not come back. The sandbox image has a headless Chromium
for Playwright, so agents can look at the interfaces they build.

Roles beside the worker (for now the advisor) can be on or off for new runs by default, and each run can turn them
on or off, at the start or later, and pick which profile. A run keeps them as role to profile id.

| Request | What it does |
|---|---|
| `GET /api/profiles` | every profile and the agents a profile can name |
| `POST /api/profiles`, `PUT /api/profiles/{id}` | creates or replaces a profile |
| `DELETE /api/profiles/{id}` | deletes one; the last worker profile stays |
| `PUT /api/profiles/roles/{role}` with `{"on"}` | whether the role joins new runs by default |
| `GET /api/library` | skills, helpers and every role's standing instructions |
| `POST /api/library/skills`, `PUT /api/library/skills/{id}` | creates or changes a skill |
| `POST /api/library/helpers`, `PUT /api/library/helpers/{id}` | creates or changes a helper |
| `POST /api/library/{id}/reset`, `POST /api/profiles/{id}/reset` | puts a shipped skill, helper or profile back as Factory ships it |
| `DELETE /api/library/{id}` | deletes a skill or helper |
| `PUT /api/library/roles/{role}` with `{"text"}` or `{"reset": true}` | changes a role's standing instructions |
| `POST /api/runs` with `"profile"`, `"credential"`, `"roles"` | starts a run from a profile; `roles` maps a role to a profile id, or `""` for off |
| `PATCH /api/runs/{id}` with `"roles"` | turns roles on or off for a run; roles not named stay |

`factory run` on its own, without a server, still takes an env file with the credential (`--credentials`) and
gives it to the sandbox directly.

## Layout

| Path | Content |
|---|---|
| `cmd/factory` | command line |
| `internal/event` | Factory's event schema and the host-to-runner commands |
| `internal/acp` | Agent Client Protocol client (JSON-RPC over stdio) |
| `internal/runner` | in-sandbox side: starts the agent, translates ACP to events |
| `internal/host` | runs, sandboxes, event log, cleanup |
| `internal/inspect` | file tree, file and diff of a run's work state, run inside the sandbox |
| `internal/server` | HTTP API, event stream, serves the web interface, preview proxy |
| `internal/link` | host connections: authority, join, TLS, multiplexing, measurements |
| `internal/hostapi` | what the server asks of a host, and the sync stream of runs and events |
| `internal/fleet` | the server's hosts, join tokens, mirrored runs, routing of every action to its host |
| `internal/library` | skills, helpers, role instructions, and the files a profile gives its agent |
| `internal/profile` | agent profiles: per role agent, options and credential |
| `internal/vault` | the server's encrypted credentials |
| `internal/egress` | the way out of sandboxes: gateway on the host, exit with credentials and allowlist on the server |
| `web/` | web interface: React, Vite, shadcn/ui, AI Elements |
| `design/` | design spec, tokens, mark and reference mocks for the web interface |
| `sandbox/` | default sandbox image |
| `spike/` | the experiments that answered the open questions, with results |

## Tests

```sh
make test       # go vet and go test -race
cd web && npm run typecheck
```

The tests need neither Docker nor an agent: the host tests replace both with stand-ins, and the runner tests
talk to a small fake ACP agent.

## License

[Apache-2.0](LICENSE)
