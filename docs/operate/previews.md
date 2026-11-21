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

Using a preview keeps the sandbox awake.

## When the sandbox sleeps

The runner remembers how the server on each port was started: it finds the process that owns the listening socket and walks up to the command that was typed (below the agent's tool shell, or the topmost process for a server started in the background). People can change or add commands in the preview. Waking a run with its services runs them again with `sh -c` in their directory, in a session of their own; the agent is not involved.

A request to the preview of a sleeping run then gets one of these answers:

| Situation | Answer |
|---|---|
| Wake on visit is on for the run (its own choice or **Settings → Lifetime defaults**) and it has services | The server wakes the run and starts its services; the visitor sees "Waking the sandbox", which reloads until the server answers. |
| A wake for a visit failed in the last minute | Why, for example a missing credential. |
| Otherwise | "The sandbox is asleep". With the interface on its own HTTPS domain, a button leads there: a signed-in person wakes the run and returns to the preview. |

Wake on visit lets anyone with a preview's address start a sandbox on your host and the servers in it. Factory wakes a run at most once a minute for visits, and the woken sandbox falls asleep again after the idle timeout. It does not start the agent's work: no prompt is sent and no subscription is used. Turn it on for runs whose previews you hand out, not as the default on a server whose previews are widely shared.
