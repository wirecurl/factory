# Network

Sandboxes have no direct way out. Everything they send goes through their host's gateway and, from there, through the server. **Settings → Network** decides where they may connect and shows what went out.

## What is always allowed

Requests to the model providers' APIs, through the gateway's API address. The server adds the credential on the way.

## Destinations

Everything else (Git, package registries, websites) is allowed only to destinations on the list, unless you choose **Any public address**.

- **Only the list** (the default): one entry per line.
  - `example.com`: exactly this host, ports 80 and 443.
  - `*.example.com`: its subdomains (not `example.com` itself).
  - `db.example.com:5432`: another port.
- **Any public address**: any host on ports 80 and 443, plus the list for other ports.

In both cases, addresses that are not public (the server's own loopback, private networks, link-local addresses such as cloud metadata services) are refused, also when a public name resolves to one of them.

New servers start with code hosts (GitHub, GitLab, Bitbucket), the package registries of common languages (npm, PyPI, Go, crates.io, RubyGems, Maven Central) and the downloads for Playwright's browsers.

## When something is refused

The agent gets an answer saying the destination is not on the server's allowlist. Its standing instructions tell it not to work around that but to tell you which host it needs. In **Recent traffic** the refused connection shows with an **Allow** button that adds the host to the list.

## Recent traffic

A live list of the latest requests and connections from all sandboxes: time, decision (status, refused, failed), target, run, host, credential used, bytes in each direction and duration. Filter for refused and failed ones or for model requests. Headers and contents are never recorded. Totals since the server started are shown at the top.

## Gateways and firewall

Each host lists its gateway with the number of requests, refused ones and open connections. On each host, Factory puts sandboxes on a Docker network of their own with no route out and no traffic between sandboxes, and adds firewall rules so sandboxes can reach the gateway's port and nothing else on the host. The host page says whether the firewall is active.

## How programs in the sandbox find the way out

Factory sets the usual proxy variables (`HTTP_PROXY`, `HTTPS_PROXY` and lower-case forms) to the gateway, and `NO_PROXY` for local addresses. Package managers, Git, curl and most HTTP libraries follow them. Encrypted connections stay end to end: the gateway passes them through without reading them.
