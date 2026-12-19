# Security model

What Factory protects, and how.

## The sandbox

- One container per run, with gVisor (a kernel in user space) where installed, else Docker's default runtime.
- All Linux capabilities dropped, no privilege escalation, a non-root user, CPU and memory limits.
- No Docker socket, no host directories. The only mounts are the run's two volumes, the package caches its repository's runs share on the host (see [Workspace](../use/workspace.md#package-caches)), its project's folder (see [Projects](../use/projects.md#the-project-s-folder)), the read-only runner binary and the run's read-only agent settings.
- Its own Docker network per host, marked internal (no route out) and without traffic between sandboxes. A firewall rule on the host lets sandboxes reach the gateway port and nothing else of the host: not its SSH, not the link or preview ports.

## Secrets

- Credentials exist only on the server, encrypted at rest (AES-256-GCM, key in a separate file).
- A sandbox holds a placeholder. The real secret is added on the server, as the request leaves, and only to requests for the credential's provider.
- The interface and API never show a secret after it was stored; they show the last four characters.
- The network log records no headers or bodies.
- The GitHub token is used the same way: Git in the sandbox talks plain HTTP to the gateway, and the server adds the token only to requests for the run's own repository. A push may update only the run's branch, unless the settings allow any branch; the server reads the ref updates at the start of the push and refuses others before anything reaches GitHub. Pushes to other repositories are refused, and fetches from them go without the token. Agents cannot reach the GitHub API.
- A run's own GitHub token, handed over through the API, is kept the same way, sealed to its run so that it cannot be moved to another, and used only for that run's repository. It is never in the sandbox, its Git configuration, the agent's instructions, the event log, the network log or an answer of the API. What Factory cannot limit is what the token itself may do on GitHub: give it the fewest repositories and permissions it needs (contents and pull requests).

- The headers of a run's MCP servers are kept the same way, sealed to their run. The agent's MCP client talks plain HTTP to the gateway; the server adds the headers as the request leaves, only for the run's own servers. What a server's tools may do is up to the credentials the caller gave.

## Network

- Sandboxes reach nothing directly. Their traffic goes through the host's gateway, which identifies the run by the sandbox's address, and over the host's authenticated connection to the server.
- The server allows model APIs, a run's own MCP servers, the destinations on the list (or any public address, if chosen), and never addresses that are not public: loopback, private ranges, link-local, carrier-grade NAT. This is checked on the address actually connected to, after name resolution.
- A host can only use its own runs' egress: the server checks that a request's run lives on the host whose connection it came through.

## Hosts and the server

- Hosts authenticate with certificates from the server's own authority; the server authenticates to hosts the same way. TLS 1.3 only.
- A joining host checks the server's authority by the fingerprint in the join command; the server accepts a join only with a valid one-time token.
- The host's private key is created on the host and never sent.
- Revoking a host cuts its connections at once and refuses its certificate from then on.

## Terminal

- Only a run's owner and admins open a shell in its sandbox, and only from Factory's own address.
- The shell runs as the agent's user in the same sandbox: the same network rules, placeholders instead of secrets, no more rights than the agent.
- The run's conversation notes who opened a terminal and when; what is typed is not recorded.

## Agent rights

- Profile instructions and permission rules are mounted read-only where Claude Code reads managed settings; the agent cannot change them, and they take precedence over a repository's.
- Denied rules hold in every mode.

## Known gaps

- **Everyone signed in sees everything.** Roles separate who may change settings, not whose runs one may see.
- **Previews** are protected only by the secret part of their address, and are plain HTTP until the preview domain has its certificate.
- **The host itself** is not restricted in what it may reach; only its sandboxes are.
- **Repository content is untrusted.** Instructions in a repository can still influence what the agent does within its rights; the network rules and denied tools limit what it can do with that.
