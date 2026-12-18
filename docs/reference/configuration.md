# Configuration and files

## Environment variables

| Variable | Default | Meaning |
|---|---|---|
| `FACTORY_STATE` | `/var/lib/factory` | State directory of every command. |
| `FACTORY_IMAGE` | `factory-sandbox` | Sandbox image. |
| `FACTORY_VAULT_KEY` | `$FACTORY_STATE/vault.key` | Key file for stored credentials (server). |
| `FACTORY_CREDENTIALS` | none | Env file with a credential, for `factory run` without a server. |

## Changed in the interface

| What | Where | Stored in |
|---|---|---|
| Lifetime defaults | Settings → Sandboxes | `central/settings.json`, sent to every host |
| Join address | Settings → Server and updates | `central/server.json` |
| HTTPS, domains, preview domain and scheme | Settings → Domains and HTTPS | `central/server.json`; certificates and the Let's Encrypt account in `central/certs`; the DNS token in the vault |
| Network rules | Settings → Network | `central/server.json` |
| Credentials | Settings → Credentials | `central/vault/credentials.json` (encrypted) |
| Profiles, role settings | Settings → Agent profiles | `central/profiles.json` |
| Skills, helpers, role texts | Settings → Skills and helpers, Agent profiles | `central/library.json` |

Command-line flags set the starting values; once something is changed in the interface, the stored value wins.

## Inside a sandbox

| Path or variable | Content |
|---|---|
| `/work` | The run's work directory, a volume. |
| `/home/node` | The home directory with the agent's session, a volume. |
| `/etc/claude-code/` | The profile's managed files, read-only: `CLAUDE.md` (instructions), `managed-settings.json` (permission rules), `skills/`, `agents/`. |
| `~/.claude/skills/`, `~/.claude/agents/` | Links to the profile's skills and helpers, next to the agent's own. |
| `/factory/factory` | The runner, read-only. |
| `HTTP_PROXY`, `HTTPS_PROXY`, `NO_PROXY` | The host's gateway, for everything that leaves the sandbox. |
| `ANTHROPIC_BASE_URL` | The gateway's address for the model API. |
| `CLAUDE_CODE_OAUTH_TOKEN` or `ANTHROPIC_API_KEY` | A placeholder; the server adds the real secret. |
| `PLAYWRIGHT_BROWSERS_PATH` | `/ms-playwright`, where the image's Chromium is. |

Files on disk are described in [Data, backups, upgrades](../operate/data.md).
