# Previews

The server publishes every port that something listens on inside a sandbox:

```
https://<port>-<key>.<domain>/
```

Over HTTPS once Factory has the preview domain's wildcard certificate, see [Domains and HTTPS](domains.md); until then, or without it, over plain HTTP on the address given by `--preview-addr`.

- `<key>` is random per run and stays the same across its sandboxes. Whoever has the address can open the preview; nothing else is reachable on this listener, in particular not the API.
- `<domain>` is the **preview domain** (Settings → Domains and HTTPS). Without one, Factory uses `<public IPv4>.sslip.io`, which resolves to the machine without any DNS setup.

## Your own domain

Use a domain of its own for previews, not a subdomain of the interface's domain, so pages in a preview cannot set cookies for the interface. Point a wildcard record at the server, for example `*.preview.example.net`, and set the preview domain to `preview.example.net`. With the DNS provider's token, Factory gets a wildcard certificate and serves the previews over HTTPS: [Domains and HTTPS](domains.md).

## How it works

1. The runner watches the sandbox's listening sockets and reports ports as they appear.
2. A request to a preview address reaches the server, which finds the run by the key and asks the run's host, over its data connection, for a connection to that port.
3. The host connects to the runner inside the sandbox, which forwards to the port on `localhost`.

So servers that listen only on localhost work. The request arrives with `Host: localhost:<port>` and a matching `Origin`, as on a developer's machine, which dev servers such as Vite and Next.js expect. Redirects to the app's localhost address are rewritten to the preview address. WebSockets pass through.

Using a preview keeps the sandbox awake. When the run sleeps, the preview answers that the sandbox is asleep; wake the run and start the server again.
