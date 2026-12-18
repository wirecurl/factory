# Integrations

Factory works with other systems in two directions. Agents elsewhere, such as Claude Code on your computer, use it as an **MCP server**: they start runs, follow them and answer their questions. **Webhooks** tell other systems, such as a ticket tracker or a chat, what runs do. Both are set up in **Settings → Integrations**.

## MCP server

The server is at `https://<your domain>/mcp` (or `http://localhost:8080/mcp` through the tunnel) and speaks MCP's Streamable HTTP transport. It needs an API key from **Settings → Your account**:

```sh
claude mcp add --transport http factory https://factory.example.com/mcp \
  --header "Authorization: Bearer fx_…"
```

| Tool | Does |
|---|---|
| `start_run` | Starts an agent on a task. Optional: `profile`, `advisor` (true or false), `source` (name, ref, url of the ticket it comes from), `repo` (a GitHub repository, `owner/name`), `base` (the branch to start from), `project` (a project to start in; its repository and defaults apply), `idempotencyKey` (see [Starting runs from a ticket](#starting-runs-from-a-ticket)) and `app` (set up and start the repository's app with every sandbox, as its [`factory.yml`](workspace.md#the-app-factoryyml) says, for runs that need it, e.g. for screenshots). Returns the run id at once. |
| `wait_for_run` | Waits until the run is done, waits for an answer, or failed, at most `timeout` seconds (up to 300). |
| `get_run` | State, the agent's last message, open requests, the advisor's last notes, the failure if any. |
| `answer_request` | Answers a permission (`option`) or a question (`answers`, or `decline`). |
| `send_message` | Sends a follow-up; it joins the work if the agent is busy. With `session` `new`, the agent takes it in a new session, without the conversation so far; refused while the agent or its advisor works. |
| `get_changes` | The changed files and a unified diff. |
| `open_pull_request` | Pushes the run's branch and opens a pull request from it, or returns the open one. Optional: `title`, `body`, `draft`. |
| `get_links` | For a `run`: the issue or ticket it came from, its pull request, the runs and issues its conversation names, the runs that name it, and other runs of the same issues. For an `issue` (`owner/name#12` or its address): the runs that came from it, opened it or name it. |
| `list_runs` | Your runs and those shared with you. With `all`, every run on the server, for admins. |
| `list_projects` | The projects you are in, with their repository and whether their runs are shared by default. |
| `list_profiles`, `cancel_run` | As named. |

A key acts as the person who made it: runs started through it carry their name.

## MCP servers for a run

The other way round, a run's agent can use the tools of an MCP server elsewhere, such as the ticket system that started it. Its caller names the servers with `mcp` when it starts the run, with the headers they need:

```json
POST /api/runs
{
  "prompt": "Summarise this week's open tickets",
  "owner": "alex",
  "mcp": [{ "name": "tracker", "url": "https://tracker.example.com/mcp", "headers": { "Authorization": "Bearer …" } }]
}
```

The agent uses their tools (`mcp__tracker__…`) without asking. The headers stay on the server; the sandbox never sees them. To rotate a token, the caller sends the list again with `PUT /api/runs/{id}/mcp`; the next request uses it. The run page lists the servers by name and address. See [MCP servers for a run](../reference/api.md#mcp-servers-for-a-run).

## Starting runs from a ticket

A ticket system starts a run with `POST /api/runs` (or `start_run`) and says where it comes from:

```sh
curl -H "Authorization: Bearer fx_…" -H "Content-Type: application/json" \
  https://factory.example.com/api/runs -d '{
    "prompt": "Implement OP-037 as planned: …",
    "source": {"name": "Projektstatus", "ref": "OP-037", "url": "https://…/OP-037"},
    "roles": {"advisor": "<advisor profile id>"}
  }'
```

The source shows on the run and comes back in every webhook about it, so the ticket system can match the run to its item.

A ticket system should also send an `Idempotency-Key` with each start, such as `OP-037-1`, and send the same request again whenever it got no answer:

```sh
curl -H "Authorization: Bearer fx_…" -H "Content-Type: application/json" \
  -H "Idempotency-Key: OP-037-1" https://factory.example.com/api/runs -d '{…}'
```

However the first try went, there is then one run: a repeat answers 200 with it and `Idempotent-Replay: true`, and the same key with another request is refused with 422. Keys belong to the person whose API key calls and are kept for 30 days or until the run is removed. Through MCP, `start_run` takes the key as `idempotencyKey`. See [Starting a run](../reference/api.md#starting-a-run).

## Webhooks

A webhook is a URL and the events it wants:

| Event | When |
|---|---|
| `run.created` | A run starts |
| `run.waiting` | The agent waits for a person: a permission, a question, or a destination off the allowlist (`reach.asked`) |
| `turn.completed` | A turn ends |
| `turn.failed` | A turn fails |
| `advisor.notes` | The advisor has notes on a turn |
| `git.pushed` | The run's branch was pushed, by a person or the agent |
| `pull_request.opened` | A pull request was opened from the run's branch |
| `github.token_expired` | The run's own GitHub token expired and no new one has arrived |
| `github.token_refused` | GitHub refused the run's own GitHub token |
| `reach.asked` | The run's sandbox was refused a destination off the allowlist, and the run asks whether it may reach it |
| `reach.decided` | Someone allowed, declined or took back a destination for the run |

A refused destination goes to a webhook that wants `run.waiting` and to one that wants `reach.asked`; a webhook that wants both gets it twice, once under each name. The data of both `reach` events is in [Events](../reference/events.md#network).

Each delivery is a `POST` with a JSON body:

```json
{
  "id": "d-…",
  "event": "turn.completed",
  "time": "2026-11-21T08:00:00Z",
  "run": {"id": "…", "title": "…", "state": "idle", "owner": "Ada", "turns": 2,
          "source": {"name": "Projektstatus", "ref": "OP-037"}, "url": "https://factory.example.com/runs/…",
          "repo": {"name": "acme/shop", "base": "main", "branch": "factory/…",
                   "pullRequest": {"number": 7, "url": "https://github.com/acme/shop/pull/7", "state": "open"}}},
  "data": { "…": "the event's own data" }
}
```

and these headers:

- `X-Factory-Event`: the event
- `X-Factory-Delivery`: the delivery id
- `X-Factory-Signature`: `sha256=` and the hex HMAC-SHA256 of the body with the webhook's secret

The secret is shown once, when the webhook is made. Check the signature before trusting a delivery. Deliveries go to public addresses only, never to the server's own network; a failed one is tried again after 5 seconds, 30 seconds and 2 minutes, unless the receiver refused it with a 4xx status. The page lists recent deliveries with their status, and **Send a test** sends a `ping`.

## From ticket to pull request

A ticket system that starts runs with a `repo` gets the whole way back: `run.waiting` when the agent needs an answer, `turn.completed` when it is done, then `open_pull_request` (or `POST /api/runs/{id}/pull-request`) and `pull_request.opened` with the pull request's address, which it can put on the ticket. See [Git and GitHub](git.md).
