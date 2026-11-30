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
| `start_run` | Starts an agent on a task. Optional: `profile`, `advisor` (true or false), `source` (name, ref, url of the ticket it comes from), `repo` (a GitHub repository, `owner/name`), `base` (the branch to start from) and `idempotencyKey` (see below). Returns the run id at once. |
| `wait_for_run` | Waits until the run is done, waits for an answer, or failed, at most `timeout` seconds (up to 300). |
| `get_run` | State, the agent's last message, open requests, the advisor's last notes, the failure if any. |
| `answer_request` | Answers a permission (`option`) or a question (`answers`, or `decline`). |
| `send_message` | Sends a follow-up; it joins the work if the agent is busy. |
| `get_changes` | The changed files and a unified diff. |
| `open_pull_request` | Pushes the run's branch and opens a pull request from it, or returns the open one. Optional: `title`, `body`, `draft`. |
| `list_runs`, `list_profiles`, `cancel_run` | As named. |

A key acts as the person who made it: runs started through it carry their name.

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

A ticket system should send an `Idempotency-Key` with each start, such as `OP-037` or the id of its job, and send the same request again whenever it did not get an answer:

```sh
curl -H "Authorization: Bearer fx_…" -H "Content-Type: application/json" \
  -H "Idempotency-Key: OP-037-1" https://factory.example.com/api/runs -d '{…}'
```

Whatever happened to the first try, there is then one run: a repeat answers 200 with it and `Idempotent-Replay: true`, a 503 carries the run's id to try again with later, and the same key with another request is refused with 422. Keys belong to the person whose API key calls, and are kept for 30 days or until the run is removed. Through MCP, `start_run` takes the key as `idempotencyKey`. The run uses the credential the ticket system names, or else the profile's or the default; a subscription goes only to its owner's runs. See [Starting a run](../reference/api.md#starting-a-run).

## Webhooks

A webhook is a URL and the events it wants:

| Event | When |
|---|---|
| `run.created` | A run starts |
| `run.waiting` | The agent waits for a person: a permission or a question |
| `turn.completed` | A turn ends |
| `turn.failed` | A turn fails |
| `advisor.notes` | The advisor has notes on a turn |
| `git.pushed` | The run's branch was pushed, by a person or the agent |
| `pull_request.opened` | A pull request was opened from the run's branch |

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
