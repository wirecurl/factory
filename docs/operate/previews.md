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

The runner remembers how the server on each port was started: it finds the process that owns the listening socket and walks up to the command that was typed (below the agent's tool shell, or the topmost process for a server started in the background). People can change or add commands in the preview. Starting the app runs the repository's [`factory.yml`](../use/workspace.md#the-app-factoryyml) when it has one, and otherwise these commands, with `sh -c` in their directory, in a session of their own; the agent is not involved.

A visitor starts the app with a button. Opening the address only offers it, so that link previews in chats and mail, crawlers and tabs left open start nothing. A request to the preview of a sleeping run, or to a port nothing listens on in an awake one, gets one of these answers:

| Situation | Answer |
|---|---|
| The run has something to start (a `factory.yml` it started from, servers it remembers, or it starts the app with every sandbox), and it did not turn this off | A button: "Wake it and start the app", or "Start the app" when the sandbox is awake. It wakes the run if it sleeps and starts the app; the visitor sees "Waking the sandbox" or "Starting the app", which reload until the app answers, and then the page they asked for. |
| The run's last sandbox crashed, for example because it ran out of memory | Why, and no button: waking it again would most likely end the same way. With the interface on its own HTTPS domain, a button leads into Factory, where a person decides. |
| A start for a visit failed in the last minute, or one was asked for less than a minute ago | Why, for example a missing credential. |
| The app's last start failed | What failed, with the last lines it printed, and a button to try again. |
| Otherwise, for a sleeping run | "The sandbox is asleep". With the interface on its own HTTPS domain, a button leads there: a signed-in person wakes the run and returns to the preview. |

This lets anyone with a preview's address start a sandbox on your host and the app in it. The address holds a random key of 80 bits, so it cannot be guessed; it has to be passed on. Factory starts at most once a minute per run, never after the run's last sandbox crashed, and the woken sandbox falls asleep again after the idle timeout. It does not start the agent's work: no prompt is sent and no subscription is used. A run whose previews are widely shared can turn it off in its preview.

The button posts to `/.factory/start` on the preview's address, which apps cannot use.
