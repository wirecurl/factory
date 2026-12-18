# Troubleshooting

## A run does not start

- **"No credential is connected"**: connect one in Settings → Credentials.
- **"no host is connected"**: check Settings → Machines. The server's own host should be connected a second after the server starts.
- **"sandboxes on this host have no way out yet"**: the host could not set up the sandbox network or gateway. The host page shows the reason; usually Docker is not running or `iptables` is missing.
- **The sandbox image is missing**: build it on the server in Settings → Sandbox image; hosts load it from there. A host whose load failed shows why on that page; "Check now" tries again.

## The agent says a site is not allowed

The destination is not on the network list. Open Settings → Network, find the refused connection under Recent traffic, and choose **Allow**, or add it to the list.

## The provider refuses the credential

Settings → Credentials shows the provider's message. Common causes: the subscription token was revoked or has expired (create a new one with `claude setup-token`), or the API key's organization has no credit. **Check now** tests it again.

## A preview does not load

- "The sandbox is asleep": wake the run and start the server again.
- "Nothing is listening on port …": the server inside the sandbox is not running or listens on another port. The Preview tab lists the ports that are open.
- The address does not resolve: with your own preview domain, check the wildcard DNS record.

## A host does not connect

On the host: `journalctl -u factory-host -f`.

- "refused by the server: this host was removed": it was revoked. Join it again with a new command after removing `/var/lib/factory/link`.
- Connection errors: check that the host can reach the server's port 7443 and that the join address in Settings → Server and updates is right.

## Where the logs are

- Server: `journalctl -u factory`.
- Host: `journalctl -u factory-host`.
- A run's runner and agent: `runs/<id>/runner.log` in the host's state directory.
- Network decisions: Settings → Network, Recent traffic.
- Host connections: the connection log on each host's page.
