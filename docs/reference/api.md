# HTTP API

The web interface uses only this API. It is served by `factory serve` on `--addr` (default `127.0.0.1:8080`). Every request under `/api/` needs a signed-in session or an API key (`Authorization: Bearer fx_…`), except `/api/auth/…`; see [Sign-in and access](../operate/access.md).

Every answer under `/api/`, refused ones included, carries `X-Factory-Build`: a short hash of the web interface the server embeds. It changes exactly when the interface does, so a page can tell that it runs an older one.

A run you may not see answers 404, as if it did not exist, on every request about it. You see your own runs and those shared with a project you are in; admins see every run. Who sees a run may read it, send it messages and answer its requests; only its owner and admins delete it, move it, share it, and decide what it may reach. See [Projects](#projects).

Requests and answers are JSON. Errors are `{"error": "message"}` with a status: 400 for a bad request, 404 for something that does not exist, 409 when the action does not fit the current state, 503 when the run's host is not connected or has no room. When there is no room, the error also has `"code": "host_full"` and `"retryAfter"` in seconds, also as the `Retry-After` header; see [Room on the machines](#room-on-the-machines). When a run's own GitHub token has expired or GitHub refuses it, the error has `"code": "github_token_expired"` or `"github_token_refused"`; see [GitHub tokens per run](#github-tokens-per-run).

## Runs

| Request | What it does |
|---|---|
| `GET /api/runs` | Your runs and those shared with you, newest first. Admins get every run on the server with `?scope=all`; anyone else gets 403 for it. |
| `GET /api/runs/{id}` | One run. `project` is the project it belongs to, absent for none; `visibility` is `private` or `project`. |
| `POST /api/runs` | Starts a run. Answers once the turn has begun, or with the run in the queue (`queue`) when no machine has room. |
| `POST /api/runs/{id}/turns` | Sends a message. While the agent works, it joins the turn in progress. When the run sleeps and its machine has no room to wake it, the message waits in the queue (`queue`); another message joins it. With `"session": "new"` the agent takes it in a new session; see [A new session](#a-new-session). |
| `POST /api/runs/{id}/cancel` | Stops what the agent is doing; the sandbox stays awake. For a run that waits in the queue, takes its start or message out; a new run that never started is gone with it. |
| `POST /api/runs/{id}/requests/{req}` | Answers a permission request or a question. |
| `POST /api/runs/{id}/reach` | Allows a destination off the server's allowlist for the run, declines it or takes it back. See [What a run may reach](#what-a-run-may-reach). |
| `PUT /api/runs/{id}/mcp` | Replaces the run's MCP servers. See [MCP servers for a run](#mcp-servers-for-a-run). |
| `PUT /api/runs/{id}/config` | Sets agent options, such as `{"model": "opus"}`. Kept with the run. |
| `POST /api/runs/{id}/asides` | Asks about lines of the code on the side, in a session that only reads, while the agent goes on: `{"path", "from", "to", "side", "lang", "snippet", "text"}`, or `{"thread", "text"}` to ask more in a thread. Wakes a sleeping sandbox. Answers `{"id", "thread", …}`; the answer comes as `aside.answered`. |
| `POST /api/runs/{id}/handover` | The agent goes on in a fresh session. An awake, idle agent first writes a handover; for a sleeping run Factory's own briefing does. The briefing goes ahead of the next message. 409 while the agent or the advisor is working. |
| `PATCH /api/runs/{id}` | Changes the run's idle timeout, retention, roles, services, wake on visit, credential or profile, whether it stands, its project or who sees it. |
| `POST /api/runs/{id}/sandbox` | Wakes the run: starts a sandbox without a task. With `{"services": true}` it also starts the servers the run remembers. |
| `POST /api/previews/{key}/{port}/wake` | Wakes the run a preview address belongs to and starts its services. Answers `{"run", "url"}`, the preview address to return to. |
| `POST /api/runs/{id}/app/stop` | Stops the run's app: its servers end, also those the agent started, and its Compose services stop, keeping their data. The sandbox and the agent go on. Answers 202 at once; `app.stopped` follows. Starting the app again (`POST /api/runs/{id}/sandbox` with `services`) brings the Compose services back first. |
| `DELETE /api/runs/{id}/sandbox` | Puts the run to sleep now. |
| `DELETE /api/runs/{id}` | Removes the run's work state now; record and event log stay. Only the run's owner and admins. |
| `GET /api/runs/{id}/events` | The event log as server-sent events, then live. Resume with `?after=<seq>` or `Last-Event-ID`. When the events after that position are gone, the stream starts at the oldest kept, and that first event has `"truncated": true`; see [Standing runs](#standing-runs). |
| `GET /api/runs/{id}/terminal` | A shell in the run's awake sandbox, over a WebSocket; see [Terminal](#terminal). Only the run's owner and admins, and from Factory's own address. |
| `GET /api/runs/{id}/files` | The tree of `/work`. Also while the run sleeps. |
| `GET /api/runs/{id}/files/{path}` | One file, as JSON: its text up to 512 KB, no content for a binary file. With `?raw=1` the file as it is; see [A file as it is](#a-file-as-it-is). |
| `GET /api/runs/{id}/diff` | Everything the run changed since its first sandbox started. |
| `GET /api/runs/{id}/usage` | What the run's agents used, counted from the provider's answers: requests, tokens by kind (`input`, `cacheWrite`, `cacheHour`, `cacheRead`, `output`) and cost in US dollars at list prices, in all and per model. `unpriced` counts answers from models without a known price. |
| `GET /api/runs/{id}/attachments/{name}` | A picture sent to the run, as named in its `user.message` event. |
| `GET /api/runs/{id}/git` | The run's repository and where its branch stands: commits ahead of the base, uncommitted files, whether it is on GitHub, the pull request. |
| `POST /api/runs/{id}/git/commit` | Commits all changes, `{"message": "…"}`. Wakes the sandbox if it sleeps; refused while a turn is in progress. |
| `POST /api/runs/{id}/git/push` | Pushes the run's branch to GitHub. |
| `GET /api/runs/{id}/saved/{name}` | What was kept of a removed run's work: `work.bundle` or `uncommitted.patch`. |
| `POST /api/runs/{id}/pull-request` | Pushes, then opens a pull request from the branch, or takes up the open one. Optional `title`, `body`, `draft`. |
| `PUT /api/runs/{id}/github-token` | Gives the run a new GitHub token of its own, `{"token", "expiresAt"}`, to renew a short-lived one. Only the run's owner and admins. See [GitHub tokens per run](#github-tokens-per-run). |
| `GET /api/runs/{id}/links` | What the run is linked with: `{"source", "links"}`. Each link has a `ref` (`{"kind": "run", "run"}` or `{"kind": "issue", "repo", "number"}`, an issue or a pull request), and `how`: `source` (the run came from it), `pull` (the run's pull request), `mentions` (a message of a person in the run names it), `mentioned` (a message in that run names this one), `shares` (another run linked with the same issue, named in `via`). Runs come with `run` (title, state, owner, repository, branch, pull request), issues with `issue` (title, state, address) as far as GitHub answers within a moment. |
| `GET /api/links?ref=…` | The runs linked with one thing, for other systems: `ref` is `run:<id>` or `issue:owner/name#12`. Each run with `how`: `mentions`, `source` or `pull`. |

### Starting a run

```json
POST /api/runs
{
  "prompt": "Add a dark mode toggle to the settings page",
  "owner": "alex",
  "project": "p_…",
  "visibility": "project",
  "profile": "p-…",
  "credential": "c-…",
  "roles": { "advisor": "p-…" },
  "config": { "model": "opus", "effort": "high" },
  "host": "h-…",
  "repo": "acme/shop",
  "base": "main",
  "github": { "token": "ghs_…", "expiresAt": "2026-12-12T15:04:05Z" },
  "reach": ["ui.shadcn.com", "*.example.com", "db.example.com:5432"],
  "mcp": [{ "name": "workbench", "url": "https://wb.example.com/mcp", "headers": { "Authorization": "Bearer …" } }],
  "app": true,
  "idleTimeout": "0s",
  "keep": "30d",
  "standing": false,
  "images": [{ "name": "screen.png", "mimeType": "image/png", "data": "<base64>" }]
}
```

Only `prompt` (or `images`) and `owner` are needed.

- `project`: a project you are in (admins: any) to start the run in. Its repository and base, default profile and machine apply unless the request names its own; a default removed since gives way to the server's. The run's agent gets the project's instructions. `visibility`: `private` or `project`, default the project's `runVisibility`; without a project only `private`.
- `profile`: the profile to start from; default the project's, then the caller's own (`PUT /api/me/defaults`), then the default worker. `config` goes on top of its options, and of the caller's own when the run starts from the caller's profile.
- `credential`: another credential than the profile's. Without either, or when the profile's is not the owner's to use, the run gets the default if the owner may use it, else the owner's own subscription, else a shared API key. Someone else's subscription, or one given to nobody, is refused with 403, also as the default when there is no other. A message to a run whose credential its owner may no longer use is refused with 403 as well.
- `roles`: per role a profile id, or `""` for none. Roles not named follow their default setting.
- `host`: a host id or name; default the connected host with the fewest sandboxes.
- `repo`: a GitHub repository as `owner/name` or its address; the run clones it and works on a branch of its own. `base`: the branch to start from, default the repository's default branch. See [Git and GitHub](../use/git.md).
- `github`: a GitHub token of the run's own, used for all its GitHub access instead of the server's. Needs `repo`. See [GitHub tokens per run](#github-tokens-per-run).
- `reach`: destinations the run may reach beyond the server's allowlist, for this run alone. See [What a run may reach](#what-a-run-may-reach).
- `mcp`: MCP servers whose tools the run's agent uses. See [MCP servers for a run](#mcp-servers-for-a-run).
- `app`: set up and start the repository's app, as its `factory.yml` says, whenever the run's sandbox starts, so the agent can use it, for example for screenshots. See [Workspace](../use/workspace.md#the-app-factoryyml).
- `idleTimeout`: `0s`, a duration, `never` or `default`. `keep`: a duration, or `never` for a standing run.
- `standing`: the run stands; see [Standing runs](#standing-runs).
- `images`: up to 10, PNG, JPEG, GIF or WebP, up to 5 MB each. `data` may also be a `data:` URL.

A caller that may send the same start twice, such as a ticket system after a timeout, sends a header `Idempotency-Key` of its own choosing, up to 200 characters. Keys belong to the person calling:

- The first call starts the run and answers 202, as without a key.
- A repeat with the same key and the same body answers 200 with that run and the header `Idempotent-Replay: true`, also after the server restarted. Calls that arrive together start one run.
- The same key with another body answers 422.
- A start refused before the run exists (400, 403) leaves the key free for the corrected request. Once the run exists, a repeat gets it as it is, also when it failed to start; try again with a new key.
- If the server stopped after it chose the run's id but before the run was queued, a repeat starts it then, with the same id.

A key is kept for 30 days, or until its run is removed with `DELETE /api/runs/{id}`; after that it starts a new run. A key on `/api/runs/{id}/turns`, or one longer than 200 characters, answers 400.

### GitHub tokens per run

A run reaches GitHub with the token connected in **Settings → Git and GitHub**, unless its caller hands it a token of its own, such as a GitHub App's installation token. The run then uses that token for everything it does on GitHub: cloning, fetching and pushing from its sandbox, and the server's calls for it (push, pull request, its state, the run's links). It never falls back to the server's token, not even once its own has expired. Runs without one go on with the server's token.

At the start, with the run:

```json
POST /api/runs
{
  "prompt": "Fix the rounding in the cart total",
  "owner": "alex",
  "repo": "acme/shop",
  "github": {
    "token": "ghs_…",
    "expiresAt": "2026-12-12T15:04:05Z",
    "author": { "name": "acme-bot[bot]", "email": "123456+acme-bot[bot]@users.noreply.github.com" }
  }
}
```

- `token`: a GitHub token. Its prefix says what kind it is: `ghs_` an installation token, `github_pat_` or `ghp_` a personal access token, `gho_` and `ghu_` OAuth tokens. Factory asks GitHub for `repo` with it before the run starts. When GitHub refuses it, the answer is 400 with `"code": "github_token_refused"`; when the token cannot see the repository, 400 saying so.
- `expiresAt`: when the token stops working, in RFC 3339, as GitHub returns it (`expires_at`). Optional; without it Factory learns that the token expired only when GitHub refuses it.
- `author`: who the run's commits are by, `name` and `email`. Optional. Without it, the server's **Commits are by** setting applies, then a personal token's own account, then `Factory <factory@localhost>`. An installation token has no account of its own: name the App's bot here.

To renew it:

```json
PUT /api/runs/{id}/github-token
{ "token": "ghs_…", "expiresAt": "2026-12-12T16:04:05Z" }
```

```json
200
{ "kind": "installation", "expiresAt": "2026-12-12T16:04:05Z", "since": "2026-12-12T15:02:11Z", "expired": false }
```

Any run with a repository whose work state is still there can get a new token: working, waiting, asleep, failed or waiting in the queue; also one that started with the server's token, which then uses its own. Factory checks the token with GitHub as at the start and answers 400 the same way. 409 means the run has no repository or its work state is gone, 404 that there is no such run. The run's log gets `github.token_renewed`.

The sandbox never holds the token: the server adds it to each Git request as it leaves. So the next request uses the new token, without restarting Git or the agent. A push is two requests and may be split between the old and the new token; a request on its way finishes with the token it started with.

The run's record (`GET /api/runs/{id}`, `GET /api/runs`) has `githubToken` with the same fields, never the token itself. The token is kept encrypted on the server with the credentials and forgotten when the run's work state goes.

**When it expires.** The run does not fail and does not stop. The agent goes on working, and its commits stay in the sandbox. Only what needs GitHub waits for a new token:

- A Git request from the sandbox waits up to a minute for a renewal, then is refused with a message that says the token expired and the work is safe. Git shows it to the agent.
- `POST …/git/push` and `POST …/pull-request` answer 409 with `"code": "github_token_expired"`.
- The run's log gets `github.token_expired` once per token, with what needed it (`use`: `fetch`, `push`, `pull_request`). Webhooks can subscribe to it.

When GitHub refuses the token, because it was revoked or may not reach the repository, the same calls answer 409 with `"code": "github_token_refused"`, and the log gets `github.token_refused` with GitHub's `status` (401 or 403).

Installation tokens last an hour. Renew one some minutes before `expiresAt` while the run is working or waiting, and before sending a message or opening a pull request for a run that slept past it. Renewing on `github.token_expired` lets waiting Git requests go on, if it comes within the minute.

### A new session

A message can start the agent over, for work that comes back at intervals, such as an hourly check, where yesterday's conversation would only fill the context:

```json
POST /api/runs/{id}/turns
{ "prompt": "Check the open tickets", "session": "new" }
```

The worker takes the message in a new session: without the conversation so far, without a briefing of a handover and without the advisor's open notes. The sandbox, the files, the running services and the run's MCP servers stay; a sleeping run wakes straight into the new session. The log gets `session.new` with `by` before the message, and the conversation shows the break.

409 while the agent or the advisor is working, while a handover is under way, and while a message for the run waits in the queue (unless the run has not started yet). Wait for the turn to end, or stop it, then send again. `session` with another value than `new`, or on `POST /api/runs`, is 400.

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

### What a run may reach

A sandbox reaches the model APIs and the destinations on the server's allowlist ([Network](../use/network.md)). Beyond that, a run may reach what was allowed for it alone. Its caller can allow destinations when it starts the run (`reach`), and at any time after:

```json
POST /api/runs/{id}/reach
{ "target": "ui.shadcn.com", "decision": "run" }
```

`target` is an entry as the allowlist takes it: `example.com` (ports 80 and 443), `*.example.com` (its subdomains, not itself) or `db.example.com:5432` (that port only). `decision`:

- `run` allows it for this run. The next connection gets through, without a new sandbox.
- `no` declines it, or takes it back when it was allowed. The run does not ask about it again.
- `always` puts it on the server's allowlist, for all runs. Only admins may.

Only the run's owner and admins decide; an API key acts as the person who made it, and a run started with a key belongs to that person. A decision that changes nothing, such as allowing what is allowed, answers 200 and records nothing. The answer is the run's record.

| Status | When |
|---|---|
| 400 | The target is not an allowlist entry, is an address that is not public (loopback, a private network, link-local such as cloud metadata), or is a wildcard over a whole public suffix (`*.com`, `*.co.uk`); or the decision is unknown. |
| 403 | Neither the run's owner nor an admin, or `always` by someone who is not an admin. |
| 404 | There is no such run. |
| 409 | The run has 20 destinations of its own already, waits in the queue and has not started, or has expired. |
| 503 | The run's host is not connected. |

`POST /api/runs` refuses the same targets in `reach` with 400, and more than 20.

A public name that resolves to an address that is not public is refused when the sandbox connects, whatever was allowed.

The run's record (`GET /api/runs/{id}`) has `reach`, left out while it is empty:

```json
"reach": {
  "asked":   ["quay.io"],
  "allow":   ["ui.shadcn.com", "db.example.com:5432"],
  "refused": ["tracker.example.net"]
}
```

- `asked`: refused destinations the run asks about, waiting on a decision. A run asks about each destination once, and has at most ten questions open; refusals beyond that are not recorded.
- `allow`: what the run may reach beyond the allowlist.
- `refused`: what was declined or taken back.

When the sandbox is refused a destination, the log gets `reach.asked` with `target`, `host` and `port`, once per destination and run. Decisions come as `reach.decided`, with `by`; destinations allowed at the start come as `reach.decided` right after `run.created`. Both can go to [webhooks](../use/integrations.md#webhooks). They carry the host and port only, never a path, header or body. The latest connections of a run, refused ones included, are in `GET /api/egress?run={id}`.

The agent is told the refusal in the connection's answer: that the run asks people, that the destination was declined for this run, or that the run waits on too many decisions already. Its standing instructions say not to work around it but to name the host and wait. A decision does not wake a sleeping run or start a turn: the agent learns of it ahead of the next message it gets, such as `Factory: ada allowed ui.shadcn.com for this run. You may reach it now; try again what was refused.` The `user.message` in the log keeps the message as written. Send the next message once you decided.

### MCP servers for a run

A run's caller can give its agent the tools of MCP servers elsewhere, such as the caller's own, when it starts the run (`mcp`) and at any time after:

```json
PUT /api/runs/{id}/mcp
[
  { "name": "workbench", "url": "https://wb.example.com/mcp", "headers": { "Authorization": "Bearer …" } }
]
```

- `name`: 1 to 32 lower-case letters, digits and inner hyphens, unique in the run. The agent's tools of the server are `mcp__<name>__<tool>`.
- `url`: the server's Streamable HTTP address, HTTPS to a public host, as for [destinations](#what-a-run-may-reach) and webhooks. No user or password in it, no fragment.
- `headers`: what the server needs, such as `Authorization`, up to 20, each value up to 8 KB. Headers that Factory or the agent's MCP client set (`Accept`, `Content-Type`, `Host`, `Mcp-Session-Id`, `Mcp-Protocol-Version`, anything starting with `Factory-` and the like) are refused.

A run has at most 10 servers. The list replaces the one before; `[]` removes them all. The answer is the list without headers. Only the run's owner and admins may change it.

| Status | When |
|---|---|
| 400 | The list is not valid, or the server keeps no credentials (it has no vault). |
| 403 | Neither the run's owner nor an admin. |
| 404 | There is no such run. |
| 409 | The run's work state is gone. |

`POST /api/runs` refuses the same lists with 400; `mcp` on `POST /api/runs/{id}/turns` is refused too.

**Secrets.** Headers are kept encrypted on the server, sealed to the run, and forgotten with the run's work state. They are never in the sandbox, the event log, the network log or an answer of the API. The agent reaches each server at its host's gateway (`http://<gateway>/mcp/<name>`); the server adds the headers as the request leaves and sends it on over HTTPS. The servers need no entry on the allowlist. Answers, including streamed events, pass through as they come.

**When it takes effect.** New headers count from the agent's next request to the server, without a new session; so does a changed address. A server added or removed counts from the agent's next session: the next run that starts, a handover, or a message after the sandbox slept.

**Asking.** The agent uses the servers' tools without asking for permission. The advisor's read-only session gets none.

**Failures.** When the server refuses the headers (401 or 403), the agent gets 403 with `Factory: the MCP server <name> refused this run's credentials (HTTP 401). …`; give the run new ones with `PUT`. When it cannot be reached, the agent gets 502 saying so. Neither ends the turn; the agent decides what to do without the tools.

The run's record (`GET /api/runs/{id}`) has `mcp`, with `name` and `url` of each server, left out while there are none. A change goes into the log as `mcp.changed`, with the servers' names and addresses and `by`. Requests to the servers show in `GET /api/egress` with `kind` `mcp` and `target` `<name> <host>`.

### Standing runs

A standing run is one a program keeps for good, such as one that gets a message every hour. `"standing": true` makes it one, at the start or later:

```json
PATCH /api/runs/{id}
{ "standing": true }
```

Only the run's owner and admins switch it; anyone else gets 403. The switch is a `standing.changed` event with who made it. A standing run differs in three ways:

- **Its work state stays until someone deletes it.** Retention does not run out, cleanup for disk space (`--min-free-gb`) passes it over, and `expiresAt` is absent. Only `DELETE /api/runs/{id}` removes it. Its `keep` may be `never`; for any other run `never` is refused with 400. When it stops standing, a `keep` of `never` becomes the hosts' retention, counted from then.
- **The sandbox's lifetime does not cut a turn short.** A sandbox past `maxLifetime` is replaced once its turn ends, not during it.
- **Its event log keeps the last 30 days** (`standingEvents` in the settings, at least a day). Cleanup drops older events whole turns at a time: a turn goes once all its events are older, the latest turn always stays. The events that stay keep their numbers, and new ones go on from the last. A reader that asks for events after a position that is gone gets the oldest kept, the first with `"truncated": true`.

### When the repository has no factory.yml

```json
POST /api/runs/{id}/app
{ "decision": "setup" }
```

Answers the run's question when its app was to start, but the repository has no `factory.yml` and the run knows no server. `setup` starts a run of its own on the same base branch that sets the app up and writes the `factory.yml`; Factory opens its pull request once a turn ends with commits. `here` asks the run's agent to set up and start the app in this run only. `never` stops runs of the repository from asking; `ask` takes that back. The answer is recorded as `app.decided`, with the new run's id for `setup`.

### Room on the machines

Before a sandbox starts, the server checks that its machine has room for it. Every machine reports what it has for sandboxes (its memory less a reserve, `--memory-reserve`) and what each awake sandbox uses; a new sandbox counts with what sandboxes of its repository needed before, with or without the app (at first 1.5 GB with the app, 640 MB without). A new run goes to the machine with the most room. When there is none, sandboxes that nobody has used for a while go to sleep to make room: for a person's message after a minute, for a new run after three, for a preview visitor after ten. Working sandboxes are never put to sleep for others.

What still does not fit waits, in one queue for all machines: messages to existing runs first, then new runs, each in the order they came. The run's record then has `queue`: `position` (1 goes next) and `of`, `since`, `reason` (why it waits, in words), `need` (the memory its sandbox is expected to need, in bytes). A new run that waits has the state `queued` and no host yet. Its start or message goes by itself as soon as there is room. When it fails then, `queue` has `error` instead and nothing waits; a new run is then `failed`. MCP's `start_run`, `send_message`, `get_run` and `wait_for_run` say so too.

Waking a run, a question on the side, a commit in a sleeping run and a preview visitor's start do not wait: they fail at once with `host_full` (503) and `retryAfter`, and do not overtake what waits in the queue.

### A sandbox that crashed

When a run's sandbox ended without anyone stopping it, the run's record has `crash`: `cause` (`memory`, `killed` or `exited`), `message`, `time`, and for `memory` the `limit` and the `peak` seen, in bytes. A turn in progress failed with the same message, and `sandbox.stopped` says so too. The next sandbox the run gets, with a message or a wake, clears it. Until then a visit to the preview does not wake the run, and after `memory` the next sandbox does not start the app by itself. MCP's `get_run` and `wait_for_run` report it as `crash`.

### Changing a run

```json
PATCH /api/runs/{id}
{ "idleTimeout": "15m", "keep": "7d", "roles": { "advisor": "" },
  "services": [{ "port": 3000, "command": "npm run dev", "dir": "/work/app" }],
  "wakeOnVisit": false, "startApp": true, "standing": true }
```

All fields are optional. `idleTimeout: "default"` goes back to the host setting. In `roles`, a profile id turns a role on, `""` turns it off, and roles not named stay. `services` replaces how the run's servers start again after sleep: one per port, the command run with `sh -c`, `dir` absolute or left out for the work directory; services the runner detects later never replace these. `wakeOnVisit: false` keeps a visit to the preview from starting the app; `true` or `"default"` lets it, which is the default. `startApp` starts the app with every sandbox of the run. `credential` switches the credential the agent uses, by id: of the same kind with the next request, of another kind with a new sandbox once the agent is idle. A subscription of someone other than the run's owner, or one given to nobody, is refused with 403. `profile` gives the agent another worker profile of the same agent, by id: the run takes its options and, when the owner may use it, its credential at once, its instructions, skills and rules with a new sandbox once the agent is idle; the run's owner and admins may, a profile of another agent or role is refused with 400. `standing` is for the run's owner and admins; see [Standing runs](#standing-runs).

`project` moves the run into a project you are in, or out of every project with `""`; `visibility` (`private` or `project`) says who sees it. Moved without `visibility`, the run takes the new project's `runVisibility`; a run without a project is private. Both are for the run's owner and admins, and need not reach the run's machine.

### A file as it is

```sh
curl -fsS -H "Authorization: Bearer $FACTORY_KEY" -o shot.png \
  "https://factory.example.com/api/runs/$RUN/files/.workbench/shot.png?raw=1"
```

```
200
Content-Type: image/png
Content-Length: 48213
Content-Disposition: attachment; filename=shot.png
X-Content-Type-Options: nosniff
Content-Security-Policy: default-src 'none'; sandbox
```

The body is the file's bytes, up to 10 MB (10485760 bytes, that size included). Files Git ignores come too, such as what an agent writes for its caller.

- The path is relative to `/work`, without `.` or `..` parts. A symbolic link is followed only when it is relative and stays inside `/work`. Only regular files are read.
- `Content-Type` comes from the content: `image/png`, `image/jpeg`, `image/gif` and `image/webp` for pictures, `text/plain; charset=utf-8` for text, `application/json` for text in a `.json` file, and `application/octet-stream` for everything else, HTML and SVG included.

| Status | `code` | When |
|---|---|---|
| 400 | `bad_path` | The path is absolute, has `.` or `..` parts, or leads out of `/work` through a symbolic link. |
| 400 | `not_a_file` | A directory, a pipe or a device. |
| 404 | `no_file` | There is no such file. |
| 413 | `file_too_large` | The file is larger than 10 MB. The message says how large. |
| 404 | | There is no such run. |
| 409 | | The run's work state is gone, or it waits in the queue and has none yet. |
| 503 | | The run's host is not connected. |

Reading is the same as for the file tree: in the awake sandbox, or, while the run sleeps, has failed or was interrupted, in a short-lived container that mounts the work state read-only, without network. It neither wakes the run nor keeps it awake.

### Terminal

`GET /api/runs/{id}/terminal` opens a shell in the run's awake sandbox over a WebSocket. Every message the client sends is binary: one byte for its kind, then what it carries.

| Kind | Carries |
|---|---|
| `0` | What was typed, as UTF-8, up to 64 KB. |
| `1` | The window's columns, then its rows, each as two bytes, most significant first. Send it after opening and whenever the window changes. |

The shell's output comes back in binary messages. When no shell opens, a text message says why, and the socket closes:

```json
{"error": "the run's sandbox is asleep", "code": "asleep"}
```

`code` is `asleep` (wake the run with `POST /api/runs/{id}/sandbox` first) or `starting` (try again shortly); other failures have none. The run's log gets `terminal.opened`; what is typed is not recorded. Closing the socket hangs up the shell.

## Projects

A project is a workspace: a name, at most one repository, defaults for new runs, instructions every run of it gets, and the people in it. It needs only a name; the repository can come, change or go later. Projects are private: you see those you own or were added to. Their runs are private too unless the project's `runVisibility` or the run itself says `project`.

| Request | What it does |
|---|---|
| `GET /api/projects` | The projects you are in. Admins get every project with `?scope=all`; anyone else gets 403 for it. |
| `POST /api/projects` | Creates a project; you own it. Answers 201 with it. |
| `GET /api/projects/{id}` | One project. |
| `PATCH /api/projects/{id}` | Changes it. Only its owner and admins; members get 403. |
| `DELETE /api/projects/{id}` | Removes it. Its runs stay, without a project and private. Only its owner and admins. |
| `GET /api/people` | Everyone who may use the server, as `{"id", "name"}`, to add to a project. |
| `PUT /api/me/defaults` | `{"profile", "config"}`: what your new runs start with when the request names nothing else, a worker profile and options such as `{"model": "sonnet"}`; `{}` clears them. `GET /api/me` has them as `user.defaults`. |

```json
PATCH /api/projects/{id}
{
  "name": "Shop",
  "repo": "acme/shop",
  "base": "main",
  "defaults": { "profile": "p-…", "host": "h-…" },
  "instructions": "Use pnpm. Ask before changing the database schema.",
  "runVisibility": "project",
  "members": ["u-…"]
}
```

All fields are optional; left out, a field stays. `repo` is `owner/name` or its address, `""` removes it; another repository starts from its own default branch unless `base` names one. `defaults` names a worker profile and a machine by id, each may be left empty. `instructions` (up to 20,000 characters) go into the agent's instructions after its profile's. `members` replaces the people besides the owner, by user id, up to 100. A project you may not see answers 404.

A project answers with `id`, `owner`, `members`, `created`, `updated` and `people`: everyone in it with `id`, `name` and `owner` for the owner, who comes first.

When a server first runs with projects, each repository its runs worked in becomes a project, owned by whoever started its newest run, with everyone who started one of its runs as a member. The runs stay private.

## Agent and settings

| Request | What it does |
|---|---|
| `GET /api/agent` | What the hosts last learned about the agent: its options (models, effort, modes), commands and limits. |
| `GET /api/settings`, `PUT /api/settings` | Lifetime defaults for all hosts: `idleTimeout`, `maxLifetime`, `maxTurnRuntime`, `keep`, `standingEvents`, `compactAt`, `handOverAt`. |
| `POST /api/gc` | Cleanup on every host and of the server's copies of the event logs; `?dryRun=1` only reports. Answers the actions: `kind` (`container`, `volume`, `run`, `image`, `events`), `name`, `run`, `do`, `reason`, `error`. |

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
| `GET /api/update` | The running version, the `channel` followed and whether it updates by itself (`auto`), the latest release or development build (`version`, `url`), whether it is `newer`, when it was `checked`, and an update in progress (`updating`: `loading`, `restarting`, `failed`). `manual` says why the server cannot update itself. Open to everyone signed in; 404 when the server does not look for releases. |
| `POST /api/update/check` | Asks GitHub for the latest release now. Admins. |
| `POST /api/update` | Updates the server to the latest release and restarts it, in the background; follow it with `GET /api/update`, then `GET /api/version`. Admins. |
| `PUT /api/server/config` | `{"linkPublic", "previewDomain", "previewScheme", "updates"}`: changes take effect at once. `updates` is `{"channel": "stable" or "dev", "auto": true or false}`, how the server follows Factory's releases. |
| `POST /mcp` | The MCP server; see [Integrations](../use/integrations.md). |
| `GET /api/git` | The Git settings and the connected GitHub token, without its secret. |
| `PUT /api/git` | Changes them; `token` connects a new token, `removeToken` disconnects it. Admins only. |
| `GET /api/git/repos` | The repositories the token may push to. |
| `GET /api/git/repos/{owner}/{name}/issues?q=…` | A repository's issues and pull requests, the recently updated first: all without `q`, the one numbered `q`, or what GitHub's search finds. `max` up to 50 (20). |
| `GET /api/webhooks` | Webhooks without secrets, the events they can want, recent deliveries. |
| `POST /api/webhooks` | `{"name", "url", "events"}`; the answer has the signing secret, this once. |
| `PATCH /api/webhooks/{id}` | `{"name", "url", "events", "active"}`, each optional. |
| `DELETE /api/webhooks/{id}` | Removes a webhook. |
| `POST /api/webhooks/{id}/test` | Sends a `ping` and returns the delivery. |
| `GET /api/images` | The sandbox image on the server, its last build with the log, and each host's copy. |
| `POST /api/images/build` | Builds the image from the shipped Dockerfile, in the background. |
| `GET /api/images/repos` | The repositories with an image of their own: each with its setup and the state of its image. |
| `GET /api/images/repos/{owner}/{name}` | One repository's setup, its image, and the version files (`mise.toml`, `.nvmrc`, `.python-version` and the like) of its default branch, whose versions the image installs. |
| `PUT /api/images/repos/{owner}/{name}` | `{"packages", "script"}`: Debian packages and a script run as root, on top of the sandbox image. Saves the setup and builds the image in the background; new runs of the repository start from it once it is there. Admins. |
| `POST /api/images/repos/{owner}/{name}/build` | Builds the repository's image again, for example after its version files changed. Admins. |
| `DELETE /api/images/repos/{owner}/{name}` | Removes the setup and the image; the repository's runs use the sandbox image again. Admins. |
| `POST /api/hosts/{id}/image` | Tells a host to check its image now. |
| `GET /api/domains` | Domains and HTTPS: the settings, the DNS token's metadata, each certificate's state and dates, the public ports, where previews are published, the server's public addresses and warnings. |
| `PUT /api/domains` | `{"https", "domain", "previewDomain", "previewScheme", "email", "staging", "dnsProvider", "dnsToken"}`. `dnsToken` only when new; it is tried with the provider before it is stored. `dnsProvider: ""` removes the token. |
| `POST /api/domains/check` | Looks the domains up in public DNS and asks the DNS provider whether the token may change the zone. |

## Credentials

| Request | What it does |
|---|---|
| `GET /api/credentials` | The kinds of credential and every credential's metadata. Never the secret. With it: `usage`, the subscription's windows as the provider reports them, and `factory`, what this server's runs used of it in the last five hours and seven days. |
| `POST /api/credentials` | `{"name", "kind", "secret"}`: stores a credential and checks it. `kind` is `claude-subscription` or `anthropic-api-key`. |
| `PATCH /api/credentials/{id}` | `{"name"}` renames; `{"default": true}` makes it the provider's default. |
| `POST /api/credentials/{id}/check` | Checks it with the provider again. |
| `DELETE /api/credentials/{id}` | Forgets it. |

## Network

| Request | What it does |
|---|---|
| `GET /api/egress?run=&limit=` | The policy, the default list, the latest traffic (newest first) and totals. Open to everyone signed in; members get only the traffic of their own runs among the latest entries, and the totals of the whole server. |
| `PUT /api/egress/policy` | `{"open": false, "allow": ["github.com", "*.npmjs.org"]}`. Addresses that are not public are refused. Admins. |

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
