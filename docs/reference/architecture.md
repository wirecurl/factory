# Architecture

For people working on Factory itself.

## Pieces

```
 factory serve
   ├─ server     HTTP API, event streams, web interface, preview proxy
   ├─ fleet      hosts, join tokens, mirrored runs, routing of actions to hosts
   ├─ link hub   host connections: authority, TLS, HTTP/2 in both directions
   ├─ vault      encrypted credentials
   ├─ egress     exit: credentials into model requests, allowlist for the rest
   ├─ profile    agent profiles and role settings
   └─ library    skills, helpers, role texts, and the files a profile becomes

 factory host
   ├─ link dialer   the three connections to the server
   ├─ hostapi       what the server asks of a host; the sync stream of runs and events
   ├─ host          runs, sandboxes (Docker), event log, cleanup
   └─ egress        gateway on the sandboxes' network

 factory runner (in the sandbox)
   ├─ acp       Agent Client Protocol client (JSON-RPC over stdio)
   ├─ runner    starts the agent, translates ACP into events, forwards preview ports
   └─ inspect   file tree, files and diff of the work state
```

## Flow of a turn

1. The interface sends `POST /api/runs/{id}/turns` to the server.
2. The server finds the run's host and the run's credential and profile, builds the profile's files, and sends the turn to the host over the control connection.
3. The host starts a sandbox if none is awake: Docker container with the run's volumes, the runner, the profile's files read-only, on the sandboxes' network.
4. The runner starts the agent and sends it the prompt. The agent's updates become events, which the host appends to the run's log.
5. The host streams new events to the server, which appends them to its copy and serves them to the interface.
6. When the agent calls the model API, the request goes to the host's gateway, over the egress connection to the server, which adds the credential and forwards it to the provider.

## Principles

- **The event log is the truth.** Everything the interface shows is derived from it; nothing is lost when a client disconnects.
- **Hosts connect out.** No open ports on hosts; the server never dials them.
- **Secrets stay central.** Nothing in a sandbox or on a host can reveal a credential.
- **Labels decide ownership.** Cleanup only touches what carries Factory's labels and its own host's id.
- **One binary.** Server, host and runner are the same file; the runner is mounted into sandboxes, so any image works.

## Source layout

| Path | Content |
|---|---|
| `cmd/factory` | command line |
| `internal/event` | event schema and host-to-runner commands |
| `internal/acp`, `internal/runner`, `internal/inspect` | the in-sandbox side |
| `internal/host`, `internal/hostapi` | the host side |
| `internal/server`, `internal/fleet`, `internal/link` | the server and the connections |
| `internal/vault`, `internal/egress` | credentials and the way out |
| `internal/profile`, `internal/library` | profiles, skills, helpers, the starter set (`library/builtin`) |
| `web/` | web interface: React, Vite, shadcn/ui, AI Elements |
| `design/` | design spec and tokens for the interface |
| `docs/` | this documentation (VitePress) |
| `sandbox/` | default sandbox image |
| `spike/` | early experiments and their results |

## Tests

```sh
make test                    # go vet and go test -race
cd web && npm run typecheck
```

The tests need neither Docker nor an agent: host tests replace both, runner tests use a small fake ACP agent, and server and egress tests run real connections on localhost.
