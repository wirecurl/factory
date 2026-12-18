# Data, backups, upgrades

## Where data lives

Everything is under the state directory, `/var/lib/factory` by default (`FACTORY_STATE`).

On the server:

| Path | Content |
|---|---|
| `central/runs/<id>/` | every run's record (`run.json`), full event log (`events.jsonl`) and attachments, mirrored from the hosts |
| `central/fleet/` | the certificate authority (`ca/`), hosts (`hosts.json`) and join tokens |
| `central/vault/credentials.json` | stored credentials, encrypted |
| `central/vault/run-tokens.json` | GitHub tokens runs were given by their callers, encrypted |
| `central/vault/run-mcp.json` | the MCP servers runs were given by their callers, their headers encrypted |
| `central/profiles.json` | agent profiles and role settings |
| `central/library.json` | skills, helpers, changed role texts |
| `central/server.json` | settings changed in the interface: join address, preview domain, network rules |
| `central/usage.json` | tokens and cost per run and, for the last eight days, per credential and hour |
| `central/settings.json` | lifetime defaults |
| `vault.key` | the key for stored credentials; outside `central/` on purpose |

On every host (the server's own host uses the same directory):

| Path | Content |
|---|---|
| `runs/<id>/` | the run's record, event log, runner log, and the agent's managed files for the current sandbox |
| `link/` (joined hosts) or `link-local/` (the server's own) | the host's key, certificate and the server's authority |
| `settings.json`, `agent.json` | the lifetime defaults the server sent, and what the host learned about its agent |

A run's work itself is in Docker volumes named `factory-<run>-work` and `factory-<run>-home`. The package caches the runs of a repository share are in `factory-cache-<repository>`; it goes once no run of the repository is left on the host. A project's folder is in `factory-project-<project>` on each host its runs worked on; it goes with the project.

## Backups

Back up the server's `central/` directory. Keep `vault.key` **separately**: with both, someone can read your credentials; without the key, a backup of `central/` contains no usable secret. If the key is lost, the stored credentials cannot be read and the server refuses to start until you restore it or remove `central/vault/`.

Work in progress lives in the hosts' volumes and is not part of that backup. Push work you want to keep to a repository.

## Upgrades

Update from **Settings → Server and updates**, run the install command again, or install a new binary with `factory install` (see [Installation](install.md#update)). The server restarts with it; sandboxes on its own host stop, and their runs continue with the next message.

The rest follows by itself:

- Each host checks every five minutes that it runs the server's binary. When not, it loads the server's over its own connection, checks its SHA-256, puts it in place of its own and restarts once none of its sandboxes is in a turn. Only a host that runs as the systemd service `factory-host` does so; one started by hand says on its page that it needs the new binary.
- If the new version ships another `sandbox/Dockerfile`, the server builds the image again on its first start, and the hosts load the new one.

Hosts and server should run the same version. The host page shows each host's version.

Pages of the interface that were open during the upgrade still run the previous interface. They notice on their next request: the version at the end of the status bar turns into "New version, reload", and its popup offers **Reload**. The same popup shows which version runs.

Shipped profiles, skills, helpers and role texts that nobody changed take the new version's texts on the server's next start.
