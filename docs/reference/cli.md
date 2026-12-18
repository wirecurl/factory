# Command line

One binary, `factory`, with several commands. All of them keep their data under `FACTORY_STATE` (default `/var/lib/factory`).

## factory install

Sets this machine up as a server: copies the binary to `/usr/local/bin/factory`, writes and starts the systemd service `factory`, and prints a link to set up the first account. Run again with a new binary to update; flags not given keep the values of the last install. See [Installation](../operate/install.md).

| Flag | Default | Meaning |
|---|---|---|
| `--domain` | none | Domain of the interface; Factory serves HTTPS for it on ports 443 and 80. |
| `--email` | none | Address for Let's Encrypt. |
| `--addr` | `127.0.0.1:8080` | Passed on to `serve`. |
| `--link-addr` | `:7443` | Passed on to `serve`. |
| `--preview-addr` | `:80` | Passed on to `serve`; `""` for no previews. |

## factory version

Prints the version.

## factory serve

The central server: web interface and API, event logs, credentials, network exit, profiles, periodic cleanup, the port hosts connect to, and by default a host for this machine.

| Flag | Default | Meaning |
|---|---|---|
| `--addr` | `127.0.0.1:8080` | API and web interface, behind sign-in. For access from outside, use a domain with HTTPS rather than opening this port. |
| `--link-addr` | `:7443` | Where hosts connect. Must be reachable from the hosts. |
| `--link-public` | public IPv4 and the link port | Address written into join commands. Can be changed later in Settings → Server and updates. |
| `--local-host` | `true` | Also run sandboxes on this machine. |
| `--gc-interval` | `1m` | How often to clean up. |
| `--preview-addr` | off | Publish sandbox ports on this address, for example `:80`. May be public. |
| `--preview-domain` | `<public IPv4>.sslip.io` | Domain whose subdomains point at this machine. Can be changed later. |
| `--preview-scheme` | `http` | Scheme of plain preview addresses; `https` with a TLS proxy of your own in front. With HTTPS from Factory it is not needed. Can be changed later. |
| `--domain`, `--email` | none | Serve HTTPS for this domain from the first start, as if set in Settings → Domains and HTTPS. Once changed there, the settings win. |
| `--releases` | `wirecurl/factory` | GitHub repository whose releases the server offers to update to, in Settings → Server and updates. `""` never looks. Env: `FACTORY_RELEASES`. |
| `--vault-key` | `$FACTORY_STATE/vault.key` | Key file for stored credentials. Env: `FACTORY_VAULT_KEY`. |
| `--image` | `factory-sandbox` | Sandbox image for the local host. Env: `FACTORY_IMAGE`. |
| `--runtime` | `runsc` if installed, else `runc` | Container runtime for the local host. |
| `--memory`, `--cpus` | `2g`, `2` | Limits per sandbox on the local host. |

## factory host install

Joins a server and installs the host as the systemd service `factory-host`. The interface shows the complete command; see [Hosts](../operate/hosts.md).

| Flag | Meaning |
|---|---|
| `--server` | The server's link address, `host:port`. |
| `--fingerprint` | Fingerprint of the server's certificate authority. |
| `--token` | One-time join token. |
| `--name` | Name of this host. Default: the machine's host name. |

`factory host join` does the same without installing the service.

## factory host

Runs as a host: keeps the connections to the server open and runs sandboxes. Started by the `factory-host` service.

| Flag | Default | Meaning |
|---|---|---|
| `--image` | `factory-sandbox` | Sandbox image. Env: `FACTORY_IMAGE`. |
| `--runtime` | `runsc` if installed, else `runc` | Container runtime. |
| `--memory`, `--cpus` | `2g`, `2` | Limits per sandbox. |

## factory run

Starts or continues a run on this machine, without a server, and prints its events as JSON lines. The sandbox is removed after the turn.

```sh
factory run --owner you --set mode=bypassPermissions --prompt "Create hello.txt"
factory run --run <id> --prompt "Now add a test"
```

| Flag | Meaning |
|---|---|
| `--prompt` | What the agent should do. |
| `--run` | Continue this run. |
| `--owner` | Who triggers the run. Default: the current user. |
| `--set id=value` | Agent option, such as `model=opus`, `effort=high`, `mode=plan`. Repeatable. Nobody can answer permission requests here, so pick a mode that does not ask. |
| `--attach file` | Picture to send with the prompt (PNG, JPEG, GIF, WebP). Repeatable. |
| `--credentials` | Env file with `CLAUDE_CODE_OAUTH_TOKEN=…` or `ANTHROPIC_API_KEY=…`, given to the sandbox directly. Env: `FACTORY_CREDENTIALS`. |
| `--keep` | Keep the work this long after the last turn, for example `7d`. |
| `--max-runtime` | Hard limit for this turn. |
| `--image`, `--runtime`, `--memory`, `--cpus` | As for `factory host`. |

## factory ps

Lists the runs on this machine with state, sandbox, idle timeout, owner, turns, runtime, when their work expires and title.

## factory gc

Cleans up this machine: removes leftover sandboxes and volumes and expires runs past their retention, printing each action with its reason as a JSON line.

| Flag | Default | Meaning |
|---|---|---|
| `--dry-run` | `false` | Only report. |
| `--grace` | `2m` | Leave objects younger than this alone. |
| `--min-free-gb` | `0` | Expire idle runs, oldest first, until this much disk is free. |
| `--docker-root` | `/var/lib/docker` | Where Docker keeps its data, to measure free disk. |

## factory runner, factory inspect, factory git

The in-sandbox side, started by the host: `runner` clones the run's repository, starts the agent and translates its protocol into events; `inspect` serves the file tree, files, diff and the branch's state; `git` commits and pushes for a person. Not for people.
