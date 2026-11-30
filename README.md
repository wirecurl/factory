# Factory

Sandboxes for coding agents on your own Linux machines, steered from one web interface.

Factory runs agents such as Claude Code in isolated containers on hosts you control. You give an agent a task, follow its work live, answer its questions, look at the changes and try the result in a preview. Credentials stay on the server, sandboxes reach the internet only through it, and every run is recorded in an event log.

Working name. Not released yet. Concept and decisions (German): [KONZEPT.md](KONZEPT.md).

**Documentation: [docs/README.md](docs/README.md)**, readable right here on GitHub. The same pages are a website in the app under `/docs`, also on the server's public domain, or built with `make docs`.

## How it fits together

```
 Browser / API clients
        │
        ▼
 factory serve ──────────────── web interface, API, event logs, credentials,
   │   ▲                        network exit, agent profiles, skills
   │   │  one outgoing connection per host (TLS, certificates on both sides)
   ▼   │
 factory host (machine 1) ──── sandboxes ── runner ── agent
 factory host (machine 2) ──── sandboxes ── …
```

- **Runs** are conversations with an agent. Each has its own container and keeps its files between messages; the container sleeps when idle and wakes with the next message.
- **Hosts** run the sandboxes. They connect out to the server, so they need no open port. Adding one takes one command from the interface; the host loads the sandbox image from the server by itself.
- **GitHub**: a run can work in a repository, on a branch of its own, and ends in a pull request. The token stays on the server and reaches only the run's repository and branch.
- **Credentials** (Claude subscription tokens, API keys) are stored encrypted on the server. Sandboxes hold a placeholder; the server adds the secret as requests leave.
- **Network**: sandboxes have no direct way out. The server allows model APIs, code hosts and package registries, and what you add.
- **Agent profiles** say what an agent does: model, effort, mode, instructions, skills, helpers and rights. Factory ships a starter set (builder, UI/UX designer, planner, debugger, reviewer, security reviewer, operator, writer, advisor) that stays current with updates.
- **The advisor** reviews each turn in a read-only session of its own and sends concerns back to the worker.
- **Previews** publish servers started in a sandbox at their own address, over HTTPS with Factory's own certificates.
- **People** sign in with passkeys; programs use API keys. Other agents use Factory as an **MCP server**, and **webhooks** tell ticket systems what runs do.

Everything is set up and watched in the interface: hosts with live connection status, credentials with their limits, network traffic, profiles, skills and helpers, domains and certificates, the sandbox image, people, integrations.

## Quick start

On a Linux machine (x86-64) with systemd, as root:

```sh
curl -fsSL https://github.com/wirecurl/factory/releases/latest/download/install.sh | sudo sh
```

It asks for the interface's domain (Enter takes `<IPv4>.sslip.io`, served with HTTPS), installs Docker and gVisor where missing, then Factory as the systemd service `factory`, and ends with a link to set up the first account. With `none` as the domain, use the localhost link through `ssh -L 8080:localhost:8080 root@machine`. Running the same command again updates the server; hosts follow by themselves. Then connect a credential in Settings → Credentials and start a run on Home. The [quick start](docs/guide/quickstart.md) and [installation](docs/operate/install.md) have the details, including building it yourself (`make dist`, needs only Docker).

The setup link is valid for a day (`sudo factory auth link` makes a new one): open it, enter your name and make a passkey. People sign in with passkeys, programs with API keys ([details](docs/operate/access.md)). For access without the tunnel, set a domain in Settings → Domains and HTTPS; Factory then serves HTTPS with its own Let's Encrypt certificates ([details](docs/operate/domains.md)).

## Development

```sh
make            # build
make test       # go vet and go test -race
make docs       # documentation website
cd web && npm run typecheck
```

| Path | Content |
|---|---|
| `cmd/factory` | command line: `serve`, `host`, `run`, `ps`, `gc`, and the in-sandbox `runner` |
| `internal/` | server, hosts, connections, sandboxes, credentials, network, profiles, library |
| `internal/library/builtin` | the shipped profiles, skills, helpers and role texts |
| `web/` | web interface: React, Vite, shadcn/ui, AI Elements |
| `design/` | design spec and tokens |
| `docs/` | documentation (VitePress) |
| `sandbox/` | default sandbox image |
| `spike/` | early experiments and their results |

More in [Architecture](docs/reference/architecture.md).

## License

[Apache-2.0](LICENSE)
