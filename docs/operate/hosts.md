# Hosts

A host is a machine that runs sandboxes for the server. **Settings → Machines** lists them with their state, sandboxes and load.

## Adding a host

1. Prepare the machine: Linux, Docker, optionally gVisor. The [sandbox image](./install.md#sandbox-image) comes from the server by itself.
2. In **Settings → Machines**, choose **Add a machine** and give it a name.
3. Run the command shown on the new machine. It looks like this:

```sh
curl -fsSk https://<server>:7443/factory -o /tmp/factory \
  && echo '<sha256>  /tmp/factory' | sha256sum -c --quiet \
  && sudo install -m 755 /tmp/factory /usr/local/bin/factory \
  && sudo factory host install --server <server>:7443 --fingerprint <fingerprint> --token <token> --name "<name>"
```

The command:

- downloads Factory from the server and checks its SHA-256 before installing it,
- creates the host's own key, which never leaves the machine,
- joins with the one-time token; the host trusts the server only if its certificate authority has the fingerprint in the command,
- installs and starts the systemd service `factory-host`.

A host keeps itself on the server's version: when the server is updated, the host loads the new binary over its connection and restarts once its sandboxes are between turns.

The dialog shows when the new host has joined and connected. The token is valid for one hour and only once; open commands are listed under the hosts and can be revoked.

The address in the command is the server's **join address** (Settings → Server and updates). It defaults to the server's public IPv4 and port 7443; change it if hosts reach the server under another name.

## What a host page shows

Live, every second:

- **Connections**: control (commands and events), data (previews) and egress (the sandboxes' way out), each with how long it has been open, round-trip time with its last two minutes, bytes and current rate in each direction, open streams. When a connection is down, what the host itself reports: its attempts and last error.
- **Machine**: CPUs, load, memory, disk, Docker version, isolation level, sandboxes awake, whether the sandbox image is there, the sandbox gateway and firewall.
- **Mirroring and identity**: the state of the event mirroring, events received, runs on this host, the host's version, its certificate and fingerprint, TLS version and cipher, and where it connects from.
- **Connection log**: every connect, disconnect and refused attempt.

## Removing a host

**Revoke** in the host's menu closes its connections immediately and refuses it from then on. A refused host asks again only every ten minutes. Its runs stay listed but cannot continue, because their work state is on that machine.

## How hosts connect

Each host opens three TLS 1.3 connections to the server's link port, with certificates on both sides. Over the control and data connections the server makes HTTP/2 requests to the host; over the egress connection the host makes requests to the server. Because hosts connect out, they need no open port and can sit behind NAT. The server pings control and data every five seconds and closes a connection after two missed pings; the host pings egress. A dropped connection is retried with growing pauses up to 30 seconds.

Events reach the server through a sync stream: when the control connection comes up, the server says how many events it has of each run, and the host sends the rest, then follows live. The server's copy is complete even when a host is offline later.

## Several hosts on one Docker engine

Containers, volumes and networks carry the id of the host that made them. Cleanup on one host never touches another's objects.

## The sandbox image

A new host loads the sandbox image from the server over its own connection, and checks every ten minutes that it still has the server's. See **Settings → Sandbox image** for each host's state.
