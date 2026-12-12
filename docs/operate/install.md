# Installation

## Requirements

| | Server | Host |
|---|---|---|
| OS | Linux, x86-64 | Linux, x86-64 |
| Docker | yes, if it is also a host | yes |
| gVisor (`runsc`) | recommended if it is a host | recommended |
| `iptables` | if it is a host | yes, for the sandbox firewall |
| Ports in | `7443` from hosts; `80` for previews if you want them public | none |
| Ports out | the model providers and whatever sandboxes may reach | the server's port `7443` |

A server is a host of its own unless started with `--local-host=false`. Two CPUs and 4 GB of memory carry a few sandboxes at once; each sandbox gets 2 CPUs and 2 GB by default (`--memory` and `--cpus` of `factory serve` and `factory host`). Everything in a sandbox counts towards its memory: the agent, the app with its dev servers, the Compose services and, under gVisor, its file cache. A sandbox that needs more is ended by the kernel; the run says so ("The sandbox ran out of memory"). On a machine without swap the installer sets up compressed swap in memory (zram), so that a sandbox that briefly needs more is slowed down instead.

The machine keeps a reserve for the system, Docker and Factory: an eighth of its memory, at least 768 MB (`--memory-reserve` or `FACTORY_MEMORY_RESERVE`, such as `1g`). Sandboxes share the rest. Before a sandbox starts, the server checks that there is room for it on its machine, puts sandboxes nobody uses to sleep to make room, and otherwise lets new runs and messages wait in a queue until there is; see [Room on the machines](../reference/api.md#room-on-the-machines). With 4 GB, about two runs with an app like a web project with a database are awake at once, more without.

Factory runs as root, because it manages Docker, network and firewall.

## Quick install

On a Linux machine with systemd, as root:

```sh
curl -fsSL https://github.com/wirecurl/factory/releases/latest/download/install.sh | sudo sh
```

The script:

- asks for the interface's domain, suggesting `<public IPv4>.sslip.io`; flags after `sh -s --` or `FACTORY_DOMAIN` answer it beforehand,
- installs Docker with Docker's own script if it is missing,
- installs gVisor on a fresh Debian or Ubuntu machine and registers `runsc` with Docker,
- registers gVisor with raw sockets as `runsc-docker`, so sandboxes get a Docker of their own (see [Docker in sandboxes](#docker-in-sandboxes)),
- downloads the latest release and checks it against the release's `SHA256SUMS`,
- runs `factory install` with everything after `--`.

`factory install`:

- copies the binary to `/usr/local/bin/factory`,
- writes the systemd service `factory` and starts it,
- prints a link to set up the first account.

With a domain, Factory serves the interface over HTTPS on ports 443 and 80, with a certificate from Let's Encrypt. Point the domain's A record at the machine first. Without a domain, use the localhost link through an SSH tunnel, or set a domain later in **Settings → Domains and HTTPS**. A machine without a domain of its own can use `<its IPv4>.sslip.io`, for example `203.0.113.7.sslip.io`.

On its first start the server builds the sandbox image by itself, which takes a few minutes; **Settings → Sandbox image** shows the build's log.

Other flags of `factory install`: `--email` (for Let's Encrypt), `--addr` (the interface without HTTPS, default `127.0.0.1:8080`), `--link-addr` (where hosts connect, default `:7443`), `--preview-addr` (default `:80`, `""` for no previews).

The script reads these environment variables, set them after `sudo`, for example `curl … | sudo FACTORY_VERSION=v0.2.0 sh`, or pass flags of `factory install` after `sh -s --`, for example `curl … | sudo sh -s -- --domain factory.example.com --email me@example.com`:

| Variable | Meaning |
|---|---|
| `FACTORY_DOMAIN` | Domain of the interface, instead of asking; `none` for none. |
| `FACTORY_VERSION` | Release to install, for example `v0.2.0`. Default: the latest. |
| `FACTORY_BINARY` | Install this binary instead of downloading one, for example one from `make dist`. |
| `FACTORY_REPO` | GitHub repository of the releases. Default: `wirecurl/factory`. |
| `GITHUB_TOKEN` | A token that may read the repository, while it is private. |
| `FACTORY_GVISOR` | `no` to skip gVisor; `yes` to install it on a server that runs already. That restarts Docker, so the server's sandboxes stop. |
| `FACTORY_SANDBOX_DOCKER` | `no` to give sandboxes no Docker of their own. Otherwise, where gVisor is installed, the script registers it a second time with raw sockets as the runtime `runsc-docker`, installs nftables if needed, and reloads Docker; running sandboxes go on. |

### From a private repository

While the repository is private, the release URLs need a token. Make a fine-grained token with read access to the repository's contents, then:

```sh
export GITHUB_TOKEN=github_pat_…
curl -fsSL -H "Authorization: Bearer $GITHUB_TOKEN" \
  https://raw.githubusercontent.com/wirecurl/factory/main/build/install.sh \
  | sudo -E sh -s -- --domain factory.example.com
```

### With a binary of your own

Build it anywhere with Docker (see [Build](#build)), copy it over and install it:

```sh
make dist
scp bin/factory build/install.sh root@server:/tmp/
ssh root@server 'FACTORY_BINARY=/tmp/factory sh /tmp/install.sh --domain factory.example.com'
```

`/tmp/factory install --domain …` alone does the same without setting up Docker and gVisor.

## Update

The server looks for a new release on GitHub a few times a day. When one is out, the version at the end of the status bar says so, and **Settings → Server → Updates** shows it with a link to what is new. An admin updates with **Update to v…**: the server loads the release's binary, checks it against the release's `SHA256SUMS`, puts it in place of its own and restarts; the open page reloads into the new version. This needs the server to run as the systemd service `factory`, as `factory install` sets it up.

### Development builds

Every commit on `main` that passes the tests becomes a development build: the prerelease `dev` on GitHub, replaced with each push, whose title is the build's version, such as `dev-202611302146-ff590ea`. To follow it, set **Channel** to **Development builds** in **Settings → Server → Updates**; the server then looks every five minutes. With **Update by itself** on, it updates and restarts once no sandbox on its machine is in a turn, on either channel; a build whose update failed is not tried again by itself. Development builds are not releases: use them on a server of your own. To install one directly, run the install command with `FACTORY_VERSION=dev`.

The check asks `api.github.com` for the latest release of `wirecurl/factory` and sends nothing else. `serve --releases ""` (or `FACTORY_RELEASES=""`) turns it off; `--releases owner/name` follows a fork.

Or run the same command again. The script installs the new release; `factory install` replaces the binary, keeps the flags of the last install, and restarts the service. Sandboxes on the server's own host stop; their runs continue with the next message. Everything else follows by itself:

- **Hosts** fetch the server's binary over their own connection, put it in place and restart once none of their sandboxes is in a turn. Their page shows the version they run.
- **The sandbox image** is built again on the server's first start when the new version ships another `sandbox/Dockerfile`. The old image serves until the new one is ready, and hosts load it as they load any new image.

See [Data, backups, upgrades](data.md#upgrades) for what else to know.

## Build

```sh
make dist            # needs only Docker; writes bin/factory
make                 # the same with Go 1.26+ and Node 24 installed
make test            # optional: go vet and the tests
```

The web interface and this documentation are built into the binary. Without Node, `make factory` still makes a binary that serves the API.

## Release

A tag that starts with `v` makes a GitHub release:

```sh
git tag v0.1.0 && git push origin v0.1.0
```

The workflow `.github/workflows/release.yml` runs the tests, builds the binary as `make dist` does, with the tag as its version, and publishes `factory-linux-amd64`, `install.sh` and `SHA256SUMS`. The install command above then finds it as the latest release.

## Sandbox image

The server builds the sandbox image from the Dockerfile in the binary: by itself on its first start and after an update that changes the Dockerfile, or on request in **Settings → Sandbox image → Build**, with the build's log on the page.

The image has Node.js, git, Docker, a headless Chromium, and `mise` and `uv`, which install the language versions a repository pins (`mise.toml`, `.tool-versions`, `.python-version`) into the run's home. It has no other language versions: a run gets those its repository asks for, and they go with the run.

Other hosts need nothing: each checks every ten minutes that it has the same image as the server and loads the server's over its own connection when not, about 1 GB the first time. Until then its sandboxes do not start and say why. The page shows every host's state and checks one at once on request.

Use another image with `--image` or `FACTORY_IMAGE`. It must have an ACP agent on its path (by default `claude-agent-acp`), a non-root user with home `/home/node` who owns `/work`. The host page warns when the image is missing. The server builds an image of another name only when it is missing, and never replaces it on an update. An image built by hand under the default name `factory-sandbox` is replaced on the next start.

## Install gVisor

Follow [gVisor's installation guide](https://gvisor.dev/docs/user_guide/install/) and register `runsc` as a Docker runtime. Factory uses `runsc` when Docker knows it and `runc` otherwise; `--runtime` chooses explicitly. Each sandbox shows its isolation level in the interface.

## Run the server as a service by hand

`factory install` does this for you. To set it up yourself:

```ini
# /etc/systemd/system/factory.service
[Unit]
Description=Factory
After=docker.service
Requires=docker.service

[Service]
ExecStart=/usr/local/bin/factory serve --addr 127.0.0.1:8080 --link-addr :7443 --preview-addr :80
Restart=on-failure

[Install]
WantedBy=multi-user.target
```

```sh
sudo systemctl daemon-reload
sudo systemctl enable --now factory
journalctl -u factory -f
```

What the flags do is in [Command line](../reference/cli.md). Most settings can be changed later in the interface without a restart: lifetimes, the address hosts use to join, the preview domain, network rules.

## Reach the interface

Keep `--addr` on `127.0.0.1` and use an SSH tunnel, or set a domain in Settings → Domains and HTTPS:

```sh
ssh -L 8080:localhost:8080 root@server
```

Then open `http://localhost:8080` (use `localhost`, not `127.0.0.1`: passkeys need a name) and sign in with the setup link from the log; see [Sign-in and access](access.md).

## First start

On its first start the server:

- creates its certificate authority for host connections,
- creates the key for stored credentials (`/var/lib/factory/vault.key`),
- registers itself as host "local" with the machine's name,
- sets up the sandbox network and firewall for its own sandboxes,
- creates the [starter set](../reference/starter-set.md) of profiles, skills and helpers.

Then [connect a credential](../use/credentials.md) and start a run.

## Docker in sandboxes

On a host where Docker knows the runtime `runsc-docker`, new runs get a Docker engine of their own inside the sandbox, so a repository's Compose services (a database, a cache, a mail catcher) run as on a developer's machine. When the work directory has a `compose.yaml`, `compose.yml`, `docker-compose.yaml` or `docker-compose.yml`, the runner starts it with `docker compose up --detach --wait` whenever the sandbox starts; the ports it publishes are on the sandbox's localhost and show in the preview.

- The engine needs root rights and raw sockets in the sandbox. Only gVisor keeps both away from the host: they are rights against gVisor's kernel. Without gVisor there is no Docker in sandboxes.
- With raw sockets a sandbox could send packets in another sandbox's name. Before such a sandbox starts anything, the host locks its port on the sandboxes' bridge to its own MAC and IPv4 address with nftables (table `bridge factory`); a sandbox whose port cannot be locked is stopped. The host needs `nft` for that.
- Images, containers and their data live on a third volume of the run, `factory-<run>-docker`, which goes with the run's other volumes.
- Images are pulled through the egress gateway, so the registries must be on the allowlist: for Docker Hub `registry-1.docker.io` and `auth.docker.io` plus the hosts it sends the layers from, `production.cloudfront.docker.com`, `production.cloudflare.docker.com` and `docker-images-prod.6aa30f8b08e16409b46e0173d6de2f56.r2.cloudflarestorage.com`; for GitHub's registry `ghcr.io`. The package mirrors Dockerfiles install from, `dl-cdn.alpinelinux.org`, `deb.debian.org` and `security.debian.org`, are allowed too. So are `mise-versions.jdx.dev` and `nodejs.org`, from which the sandbox's `mise` installs the language versions a repository pins. New servers allow them; a server whose allowlist was saved before needs them added in Settings, Network.
- When a sandbox is refused a destination off the allowlist, such as `quay.io` or `mcr.microsoft.com`, the run asks in its conversation whether it may reach it: for this run alone, always (only admins may, as it puts the destination on the server's allowlist), or not. The run's owner and admins decide. A run asks for each destination once, for at most ten at a time. Once allowed, the sandbox starts its Compose services again if they did not start. Allow only what you know: a run that read something untrusted could try to send data out.
- The services and the sandbox's Docker count towards the sandbox's memory limit.

To register the runtime by hand: `runsc install --runtime=runsc-docker -- --net-raw && systemctl reload docker`. Runs that exist keep the runtime they started with.
