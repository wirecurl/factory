# HTTP API

The web interface uses only this API. It is served by `factory serve` on `--addr` (default `127.0.0.1:8080`). Every request under `/api/` needs a signed-in session or an API key (`Authorization: Bearer fx_…`), except `/api/auth/…`; see [Sign-in and access](../operate/access.md).

Every answer under `/api/`, refused ones included, carries `X-Factory-Build`: a short hash of the web interface the server embeds. It changes exactly when the interface does, so a page can tell that it runs an older one.

Requests and answers are JSON. Errors are `{"error": "message"}` with a status: 400 for a bad request, 404 for something that does not exist, 409 when the action does not fit the current state, 503 when the run's host is not connected.

## Runs

| Request | What it does |
|---|---|
| `GET /api/runs` | All runs, newest first. |
| `GET /api/runs/{id}` | One run. |
| `POST /api/runs` | Starts a run. Answers once the turn has begun. |
| `POST /api/runs/{id}/turns` | Sends a message. While the agent works, it joins the turn in progress. |
| `POST /api/runs/{id}/cancel` | Stops what the agent is doing; the sandbox stays awake. |
| `POST /api/runs/{id}/requests/{req}` | Answers a permission request or a question. |
| `PUT /api/runs/{id}/config` | Sets agent options, such as `{"model": "opus"}`. Kept with the run. |
| `PATCH /api/runs/{id}` | Changes the run's idle timeout, retention, roles, services, wake on visit or credential. |
| `POST /api/runs/{id}/sandbox` | Wakes the run: starts a sandbox without a task. With `{"services": true}` it also starts the servers the run remembers. |
| `POST /api/previews/{key}/{port}/wake` | Wakes the run a preview address belongs to and starts its services. Answers `{"run", "url"}`, the preview address to return to. |
| `DELETE /api/runs/{id}/sandbox` | Puts the run to sleep now. |
| `DELETE /api/runs/{id}` | Removes the run's work state now; record and event log stay. |
| `GET /api/runs/{id}/events` | The event log as server-sent events, then live. Resume with `?after=<seq>` or `Last-Event-ID`. |
| `GET /api/runs/{id}/files` | The tree of `/work`. Also while the run sleeps. |
| `GET /api/runs/{id}/files/{path}` | One file. |
| `GET /api/runs/{id}/diff` | Everything the run changed since its first sandbox started. |
| `GET /api/runs/{id}/usage` | What the run's agents used, counted from the provider's answers: requests, tokens by kind (`input`, `cacheWrite`, `cacheHour`, `cacheRead`, `output`) and cost in US dollars at list prices, in all and per model. `unpriced` counts answers from models without a known price. |
| `GET /api/runs/{id}/attachments/{name}` | A picture sent to the run, as named in its `user.message` event. |
| `GET /api/runs/{id}/git` | The run's repository and where its branch stands: commits ahead of the base, uncommitted files, whether it is on GitHub, the pull request. |
| `POST /api/runs/{id}/git/commit` | Commits all changes, `{"message": "…"}`. Wakes the sandbox if it sleeps; refused while a turn is in progress. |
| `POST /api/runs/{id}/git/push` | Pushes the run's branch to GitHub. |
| `GET /api/runs/{id}/saved/{name}` | What was kept of a removed run's work: `work.bundle` or `uncommitted.patch`. |
| `POST /api/runs/{id}/pull-request` | Pushes, then opens a pull request from the branch, or takes up the open one. Optional `title`, `body`, `draft`. |

### Starting a run

```json
POST /api/runs
{
  "prompt": "Add a dark mode toggle to the settings page",
  "owner": "alex",
  "profile": "p-…",
  "credential": "c-…",
  "roles": { "advisor": "p-…" },
  "config": { "model": "opus", "effort": "high" },
  "host": "h-…",
  "repo": "acme/shop",
  "base": "main",
  "idleTimeout": "0s",
  "keep": "30d",
  "images": [{ "name": "screen.png", "mimeType": "image/png", "data": "<base64>" }]
}
```

Only `prompt` (or `images`) and `owner` are needed.

- `profile`: the profile to start from; default the default worker. `config` goes on top of its options.
- `credential`: another credential than the profile's.
- `roles`: per role a profile id, or `""` for none. Roles not named follow their default setting.
- `host`: a host id or name; default the connected host with the fewest sandboxes.
- `repo`: a GitHub repository as `owner/name` or its address; the run clones it and works on a branch of its own. `base`: the branch to start from, default the repository's default branch. See [Git and GitHub](../use/git.md).
- `idleTimeout`: `0s`, a duration, `never` or `default`. `keep`: a duration.
- `images`: up to 10, PNG, JPEG, GIF or WebP, up to 5 MB each. `data` may also be a `data:` URL.

### Answering a request

A permission request lists options in its event; answer with one of them:

```json
POST /api/runs/{id}/requests/{req}
{ "optionId": "allow_once", "by": "alex" }
```

A question has a form schema; answer with an action and, on accept, the content:

```json
{ "action": "accept", "content": { "choice": "inline" }, "by": "alex" }
```

`action` is `accept`, `decline` or `cancel`.

### Changing a run

```json
PATCH /api/runs/{id}
{ "idleTimeout": "15m", "keep": "7d", "roles": { "advisor": "" },
  "services": [{ "port": 3000, "command": "npm run dev", "dir": "/work/app" }],
  "wakeOnVisit": true }
```

All fields are optional. `idleTimeout: "default"` goes back to the host setting. In `roles`, a profile id turns a role on, `""` turns it off, and roles not named stay. `services` replaces how the run's servers start again after sleep: one per port, the command run with `sh -c`, `dir` absolute or left out for the work directory; services the runner detects later never replace these. `wakeOnVisit` is `true`, `false` or `"default"` for the host setting. `credential` switches the credential the agent uses, by id: of the same kind with the next request, of another kind with a new sandbox once the agent is idle. A subscription of someone other than the run's owner is refused with 403.

## Agent and settings

| Request | What it does |
|---|---|
| `GET /api/agent` | What the hosts last learned about the agent: its options (models, effort, modes), commands and limits. |
| `GET /api/settings`, `PUT /api/settings` | Lifetime defaults for all hosts: `idleTimeout`, `maxLifetime`, `maxTurnRuntime`, `keep`, `wakeOnVisit`. |
| `POST /api/gc` | Cleanup on every host; `?dryRun=1` only reports. |

## Hosts and server

| Request | What it does |
|---|---|
| `GET /api/hosts` | Every host with its connections, mirroring state and machine report. |
| `GET /api/hosts/stream` | The same as server-sent events, every second, with the latest connection log. |
| `GET /api/hosts/log?host=` | Connection log. |
| `GET /api/hosts/tokens` | Open join tokens. |
| `POST /api/hosts/tokens` | `{"name"}`: a join token and the command that uses it. |
| `DELETE /api/hosts/tokens/{hash}` | Revokes a join token. |
| `DELETE /api/hosts/{id}` | Revokes a host. |
| `GET /api/server` | The server's setup: version, addresses, fingerprint, and what can be changed. |
| `GET /api/version` | `{"version", "build"}`: the server's version and the build of its interface. Open to everyone signed in. |
| `GET /api/update` | The running version, the latest release (`version`, `url`), whether it is `newer`, when it was `checked`, and an update in progress (`updating`: `loading`, `restarting`, `failed`). `manual` says why the server cannot update itself. Open to everyone signed in; 404 when the server does not look for releases. |
| `POST /api/update/check` | Asks GitHub for the latest release now. Admins. |
| `POST /api/update` | Updates the server to the latest release and restarts it, in the background; follow it with `GET /api/update`, then `GET /api/version`. Admins. |
| `PUT /api/server/config` | `{"linkPublic", "previewDomain", "previewScheme"}`: changes take effect at once. |
| `POST /mcp` | The MCP server; see [Integrations](../use/integrations.md). |
| `GET /api/git` | The Git settings and the connected GitHub token, without its secret. |
| `PUT /api/git` | Changes them; `token` connects a new token, `removeToken` disconnects it. Admins only. |
| `GET /api/git/repos` | The repositories the token may push to. |
| `GET /api/webhooks` | Webhooks without secrets, the events they can want, recent deliveries. |
| `POST /api/webhooks` | `{"name", "url", "events"}`; the answer has the signing secret, this once. |
| `PATCH /api/webhooks/{id}` | `{"name", "url", "events", "active"}`, each optional. |
| `DELETE /api/webhooks/{id}` | Removes a webhook. |
| `POST /api/webhooks/{id}/test` | Sends a `ping` and returns the delivery. |
| `GET /api/images` | The sandbox image on the server, its last build with the log, and each host's copy. |
| `POST /api/images/build` | Builds the image from the shipped Dockerfile, in the background. |
| `POST /api/hosts/{id}/image` | Tells a host to check its image now. |
| `GET /api/domains` | Domains and HTTPS: the settings, the DNS token's metadata, each certificate's state and dates, the public ports, where previews are published, the server's public addresses and warnings. |
| `PUT /api/domains` | `{"https", "domain", "previewDomain", "previewScheme", "email", "staging", "dnsProvider", "dnsToken"}`. `dnsToken` only when new; it is tried with the provider before it is stored. `dnsProvider: ""` removes the token. |
| `POST /api/domains/check` | Looks the domains up in public DNS and asks the DNS provider whether the token may change the zone. |

## Credentials

| Request | What it does |
|---|---|
| `GET /api/credentials` | The kinds of credential and every credential's metadata. Never the secret. With it: `usage`, the subscription's windows as last learned (see [Subscription limits](#subscription-limits)), and `factory`, what this server's runs used of it in the last five hours and seven days. |
| `POST /api/credentials` | `{"name", "kind", "secret"}`: stores a credential and checks it. `kind` is `claude-subscription` or `anthropic-api-key`. |
| `PATCH /api/credentials/{id}` | `{"name"}` renames; `{"default": true}` makes it the provider's default. |
| `POST /api/credentials/{id}/check` | Checks it with the provider again. |
| `DELETE /api/credentials/{id}` | Forgets it. |

## Subscription limits

What a subscription's windows are and where the figures come from is in [Subscription limits](../use/limits.md).

| Request | What it does |
|---|---|
| `GET /api/credentials/{id}/usage?from=&to=` | The subscription's history: every sample kept between `from` and `to` (RFC 3339 times or days such as `2026-11-30`; by default the last seven days), oldest first, and `usage` as now. |
| `GET /api/credentials/{id}/report-tokens` | The subscription's report tokens: an admin sees all, anyone else their own. Never the token itself. |
| `POST /api/credentials/{id}/report-tokens` | `{"name"}`: a report token for a subscription the caller may use (their own, or one given to nobody). The answer has it as `secret`, this once. Members may do this too. |
| `DELETE /api/credentials/{id}/report-tokens/{token}` | Revokes one: one's own, or any for an admin. |
| `POST /api/usage/report` | A report from a person's Claude Code session, with `Authorization: Bearer fxr_…`, the report token instead of a session or API key. |

In `GET /api/credentials`, `usage` has `five` and `week`, each the newest figure Factory has of that window:

```json
"five": {
  "used": 42, "resets": 1796054400, "full": false,
  "asOf": "2026-11-30T14:05:00Z", "source": "run 20261130-140000-a1b2c3",
  "sourceKind": "request", "run": "20261130-140000-a1b2c3",
  "lowerBound": true
}
```

`used` is percent of the window, `resets` seconds since the epoch, `full` that the provider refuses requests until then. `asOf` is when the figure was learned, `source` where from in words (`run <id>`, `report from <device>`, `check`, or none for figures from before the history), `sourceKind` the same as one of `request`, `agent`, `turn`, `report`, `check`, with `run` and `device`. `lowerBound` is set when the figure is more than 15 minutes old and the window has not reset since: at least this much is used. `unknown` is set once the window has reset since the figure (or, without a reset time, once a whole window has passed): then `used` is 0 and nothing more is known.

A sample in the history:

```json
{ "at": "2026-11-30T14:05:00Z", "source": "request", "run": "20261130-140000-a1b2c3",
  "five": { "used": 42, "resets": 1796054400 }, "week": { "used": 12 },
  "status": "allowed", "other": { "representative-claim": "five_hour", "7d_opus-utilization": "0.3" } }
```

`status` is the provider's (`allowed`, `allowed_warning`, `rejected`), `other` everything else the source said, raw: further headers without their `anthropic-ratelimit-unified-` prefix, or the agent's whole rate limit info as `rateLimit`. A report has `device` instead of `run`.

A report has the shape of `rate_limits` in Claude Code's status line input:

```json
POST /api/usage/report
{
  "five_hour": { "used_percentage": 42, "resets_at": 1796054400 },
  "seven_day": { "used_percentage": 12.5, "resets_at": 1796400000 },
  "observed_at": 1796047470,
  "device": "my laptop"
}
```

One window is enough. `resets_at` and `observed_at` are seconds since the epoch; `observed_at` may also be an RFC 3339 time, and is used only when it is within ten minutes of the server's clock. `credential`, when given, must be the token's. Answers: 204 kept; 400 for a report without a window or with figures that are no percentages; 401 for a token that is wrong, revoked, or whose subscription is gone; 403 for another credential, or when the token's maker may no longer use the subscription; 429 for a second report within a minute (`Retry-After: 60`).

## Network

| Request | What it does |
|---|---|
| `GET /api/egress?run=&limit=` | The policy, the default list, the latest traffic (newest first) and totals. |
| `PUT /api/egress/policy` | `{"open": false, "allow": ["github.com", "*.npmjs.org"]}`. |

## Profiles and library

| Request | What it does |
|---|---|
| `GET /api/profiles` | Every profile, the agents a profile can name, and whether each optional role joins new runs. |
| `POST /api/profiles`, `PUT /api/profiles/{id}` | Creates or replaces a profile. |
| `DELETE /api/profiles/{id}` | Deletes one; the last worker profile stays. |
| `POST /api/profiles/{id}/reset` | Puts a shipped profile back as Factory ships it. |
| `PUT /api/profiles/roles/{role}` | `{"on": true}`: whether the role joins new runs. |
| `GET /api/library` | Skills, helpers and each role's standing instructions. |
| `POST /api/library/skills`, `PUT /api/library/skills/{id}` | Creates or changes a skill. |
| `POST /api/library/helpers`, `PUT /api/library/helpers/{id}` | Creates or changes a helper. |
| `POST /api/library/{id}/reset` | Puts a shipped skill or helper back. |
| `DELETE /api/library/{id}` | Deletes a skill or helper. |
| `PUT /api/library/roles/{role}` | `{"text"}` changes a role's standing instructions; `{"reset": true}` restores Factory's. |

A profile looks like this:

```json
{
  "name": "Frontend worker",
  "role": "worker",
  "agent": "claude-code",
  "config": { "model": "opus", "effort": "high", "mode": "auto" },
  "credential": "",
  "default": false,
  "instructions": "Use the design system in packages/ui.",
  "skills": ["s-…"],
  "helpers": ["h-…"],
  "allow": ["Bash(npm test:*)"],
  "deny": ["Bash(git push:*)"],
  "onlyTheseRules": false
}
```

Advisor profiles also have `cadence` (`turn` or `end`) and `strictness` (`relaxed`, `normal`, `strict`).
