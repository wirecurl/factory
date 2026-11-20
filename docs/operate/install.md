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

A server is a host of its own unless started with `--local-host=false`. Two CPUs and 4 GB of memory carry a few sandboxes at once; each sandbox gets 2 CPUs and 2 GB by default.

Factory runs as root, because it manages Docker, network and firewall.

## Build

```sh
make                 # needs Go 1.26+ and Node 24; writes bin/factory
make test            # optional: go vet and the tests
```

The web interface is built into the binary. Without Node the binary still serves the API.

## Sandbox image

The server builds the sandbox image from the Dockerfile in the binary: **Settings → Sandbox image → Build**, with the build's log on the page. Or build it by hand from the repository:

```sh
docker build -t factory-sandbox sandbox/
```

Other hosts need nothing: each checks every ten minutes that it has the same image as the server and loads the server's over its own connection when not, about 1 GB the first time. Until then its sandboxes do not start and say why. The page shows every host's state and checks one at once on request.

Use another image with `--image` or `FACTORY_IMAGE`. It must have an ACP agent on its path (by default `claude-agent-acp`), a non-root user with home `/home/node` who owns `/work`. The host page warns when the image is missing.

## Install gVisor

Follow [gVisor's installation guide](https://gvisor.dev/docs/user_guide/install/) and register `runsc` as a Docker runtime. Factory uses `runsc` when Docker knows it and `runc` otherwise; `--runtime` chooses explicitly. Each sandbox shows its isolation level in the interface.

## Run the server as a service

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
