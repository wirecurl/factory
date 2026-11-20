# Factory

Sandboxes for coding agents on your own Linux hosts, driven through open interfaces.
Working name. Concept (German): [KONZEPT.md](KONZEPT.md). Nothing here is released yet.

## What exists

One Go binary, standard library only, with a web interface embedded:

| Command | What it does |
|---|---|
| `factory run --prompt "..."` | starts a run: fresh sandbox, agent, events as JSONL on stdout |
| `factory run --run <id> --prompt "..."` | continues a run in a new sandbox on the same work state |
| `factory serve` | runs as a service: HTTP API, event stream per run, web interface, cleanup every minute |
| `factory ps` | lists runs with state and when their work state expires |
| `factory gc [--dry-run]` | removes leftover sandboxes and volumes, expires old runs, and says why |
| `factory runner` | the in-sandbox side, started by the host |
| `factory inspect` | the in-sandbox side of the file tree, file and diff views |

A run is its work state (two Docker volumes) plus its event log under `/var/lib/factory/runs/<id>/`.
Under `factory serve` a sandbox stays warm after a turn, so follow-up messages need no restart and background
processes keep running. After the idle timeout (host setting, default 15 minutes, or the run's own value) it is removed, and the next message starts a
new sandbox on the same work state. `factory run` on the command line removes the sandbox after each turn.

## Build and try

Needs Linux, Docker, Go 1.24 or newer, and an image with an ACP agent (`sandbox/Dockerfile`).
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

## Layout

| Path | Content |
|---|---|
| `cmd/factory` | command line |
| `internal/event` | Factory's event schema and the host-to-runner commands |
| `internal/acp` | Agent Client Protocol client (JSON-RPC over stdio) |
| `internal/runner` | in-sandbox side: starts the agent, translates ACP to events |
| `internal/host` | runs, sandboxes, event log, cleanup |
| `internal/inspect` | file tree, file and diff of a run's work state, run inside the sandbox |
| `internal/server` | HTTP API, event stream, serves the web interface |
| `web/` | web interface: React, Vite, shadcn/ui, AI Elements |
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
