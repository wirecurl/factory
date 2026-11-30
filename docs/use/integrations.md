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
| `start_run` | Starts an agent on a task. Optional: `profile`, `advisor` (true or false), `source` (name, ref, url of the ticket it comes from), `repo` (a GitHub repository, `owner/name`) and `base` (the branch to start from). Returns the run id at once. |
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
| `run.expired` | The run's work state was removed; its record and event log stay |

Each delivery is a `POST` with a JSON body:

```json
{
  "id": "d-h-…-20261121-075500-a1b2c3-42",
  "event": "turn.completed",
  "seq": 42,
  "type": "turn.completed",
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
- `X-Factory-Delivery`: the delivery id, `d-<webhook>-<run>-<seq>`: the same on every attempt, so a receiver can tell one it has seen
- `X-Factory-Seq`: the event's seq
- `X-Factory-Signature`: `sha256=` and the hex HMAC-SHA256 of the body with the webhook's secret

`seq` is the event's place in the run's [event log](../reference/events.md) and `type` its own type there: `run.waiting`, for one, comes from `permission.requested` or `question.requested`. `data` is the event's data.

The secret is shown once, when the webhook is made. Check the signature before trusting a delivery. Deliveries go to public addresses only, never to the server's own network; a failed one is tried again after 5 seconds, 30 seconds and 2 minutes, unless the receiver refused it with a 4xx status. The page lists recent deliveries with their status, and **Send a test** sends a `ping`, which has no `seq`.

### Webhooks are a nudge, the event log is the truth

Deliveries are best effort:

- Deliveries still waiting are lost when the server restarts, and when too many wait at once, new ones are dropped.
- They may arrive out of order: each is sent on its own, and retries come later.
- `run` describes the run when the delivery is sent, so it may already be newer than the event `seq` names.

A receiver that must not miss anything treats a delivery as a sign to read the run's log. It keeps, per run, the last seq it has taken, and on each delivery, and now and then without one, reads on from there with `GET /api/runs/{id}/events?follow=false&after=<seq>` until there is no `next` (see [Reading the event log](../reference/api.md#reading-the-event-log)). Then it has every event exactly once, in order, however deliveries went.

## From ticket to pull request

A ticket system that starts runs with a `repo` gets the whole way back: `run.waiting` when the agent needs an answer, `turn.completed` when it is done, then `open_pull_request` (or `POST /api/runs/{id}/pull-request`) and `pull_request.opened` with the pull request's address, which it can put on the ticket. See [Git and GitHub](git.md).
