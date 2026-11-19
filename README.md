# Factory

Sandboxes for coding agents on your own Linux hosts, driven through open interfaces.
Working name. Concept (German): [KONZEPT.md](KONZEPT.md). Nothing here is released yet.

## What exists

One Go binary, standard library only:

| Command | What it does |
|---|---|
| `factory run --prompt "..."` | starts a run: fresh sandbox, agent, events as JSONL on stdout |
| `factory run --run <id> --prompt "..."` | continues a run in a new sandbox on the same work state |
| `factory serve` | runs as a service: HTTP API, event stream per run, web page, cleanup every minute |
| `factory ps` | lists runs with state and when their work state expires |
| `factory gc [--dry-run]` | removes leftover sandboxes and volumes, expires old runs, and says why |
| `factory runner` | the in-sandbox side, started by the host |

A run is its work state (two Docker volumes) plus its event log under `/var/lib/factory/runs/<id>/`.
Under `factory serve` a sandbox stays warm after a turn, so follow-up messages need no restart and background
processes keep running. After the idle timeout (host setting, default 15 minutes, or the run's own value) it is removed, and the next message starts a
new sandbox on the same work state. `factory run` on the command line removes the sandbox after each turn.

## Build and try

Needs Linux, Docker, Go 1.24 or newer, and an image with an ACP agent (`sandbox/Dockerfile`).
gVisor is used when installed.

```sh
CGO_ENABLED=0 go build -o /usr/local/bin/factory ./cmd/factory
docker build -t factory-sandbox sandbox/
export FACTORY_CREDENTIALS=/path/to/env-file   # CLAUDE_CODE_OAUTH_TOKEN=... or ANTHROPIC_API_KEY=...
factory run --owner you --prompt "Create hello.txt"
```

## HTTP API

`factory serve` listens on `127.0.0.1:8080` by default. There is no authentication yet, so keep it on localhost
and reach it through an SSH tunnel. The web page at `/` uses only this API.

| Request | What it does |
|---|---|
| `GET /api/runs` | lists runs |
| `POST /api/runs` with `{"prompt", "owner"}`, optional `idleTimeout`, `keep` | starts a run, answers once the turn has begun |
| `POST /api/runs/{id}/turns` with `{"prompt"}` | continues a run in a new sandbox |
| `PATCH /api/runs/{id}` with `{"idleTimeout", "keep"}` | sets the run's own idle timeout (`0s`, `15m`, `never`, `default`) and retention |
| `POST /api/runs/{id}/sandbox` | wakes the run: starts a sandbox without giving it work |
| `DELETE /api/runs/{id}/sandbox` | puts the run to sleep: removes its sandbox now; the work state stays |
| `DELETE /api/runs/{id}` | removes the run's work state now; record and event log stay |
| `GET /api/settings`, `PUT /api/settings` | host defaults: `idleTimeout`, `maxLifetime`, `maxTurnRuntime`, `keep` |
| `GET /api/runs/{id}/events` | server-sent events; resume with `?after=<seq>` or `Last-Event-ID` |
| `POST /api/gc?dryRun=1` | cleanup, or a preview of it with `dryRun` |

## Layout

| Path | Content |
|---|---|
| `cmd/factory` | command line |
| `internal/event` | Factory's event schema and the host-to-runner commands |
| `internal/acp` | Agent Client Protocol client (JSON-RPC over stdio) |
| `internal/runner` | in-sandbox side: starts the agent, translates ACP to events |
| `internal/host` | runs, sandboxes, event log, cleanup |
| `internal/server` | HTTP API, event stream, web page |
| `sandbox/` | default sandbox image |
| `spike/` | the experiments that answered the open questions, with results |

## Tests

```sh
go vet ./...
go test -race ./...
```

The tests need neither Docker nor an agent: the host tests replace both with stand-ins, and the runner tests
talk to a small fake ACP agent.

## License

[Apache-2.0](LICENSE)
