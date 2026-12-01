# Events

Every run has an event log: one JSON object per event, in order, never changed afterwards.

```json
{ "seq": 42, "time": "2026-11-20T09:15:02.31Z", "run": "20261120-091500-a1b2c3", "type": "tool.started", "data": { … } }
```

`seq` counts from 0 without gaps. Read the log with `GET /api/runs/{id}/events` (server-sent events, resumable with `?after=<seq>`; with `?follow=false`, JSON pages up to the log's current end, see [Reading the event log](api.md#reading-the-event-log)), or from `events.jsonl` in the run's directory. `GET /api/runs/{id}` has `lastSeq`, the seq of the last event.

The log is the run's whole story: every change of its `state` (`running`, `waiting`, `idle`, `failed`, `interrupted`, `expired`) has an event, so a program that reads the log alone, once per seq, misses no turn's start or end. Webhooks only point at it; see [Webhooks are a nudge, the event log is the truth](../use/integrations.md#webhooks-are-a-nudge-the-event-log-is-the-truth).

Should a line of the log ever be unreadable, as after damage on disk, a reader gets an event of type `log.unreadable` in its place, with the line's `seq` and a `reason`, and the server logs it. It is never written to a log; it marks a gap instead of hiding it.

## Run and sandbox

| Type | When | Data |
|---|---|---|
| `run.created` | The run was made. | `owner`, `image` |
| `run.expired` | The run's work state was removed: its retention ended, the disk ran full, or someone deleted it. The record and this log stay. | `reason` |
| `sandbox.started` | A sandbox started for the run. | `container`, `runtime`, `resumed`, `kit` (what the profile gave the agent: `instructions`, `rules`, `skills`, `helpers`) |
| `sandbox.stopped` | The sandbox ended. | `reason`, the run's `state` afterwards, `expiresAt` |
| `session.started` | The agent's session is ready. | `sessionId`, `resumed`, `steering` (whether messages can join a turn), `agent` (`name`, `version`) |
| `session.info` | The agent named the session. | `title` |
| `session.config` | The agent's options and their current values. | `options` |
| `config.failed` | An option could not be set. | `id`, `value`, `message` |
| `agent.commands` | The agent's slash commands. | `commands` |
| `preview.ports` | Ports listening in the sandbox changed. | `ports`: `port`, `url`, and when it could be told, `command` and `dir` that started the server |
| `credential.changed` | The run's credential was switched. | `credential` and `from` (names), `by`; `restart`: `now` or `after the turn` when it needs a new sandbox |
| `service.started` | A woken sandbox started a server the run remembers. | `port`, `command`, `dir`; `alreadyRunning` when something listened there already |
| `service.exited` | Such a server ended, or could not start. | `port`, `command`, `dir`, `code` (`-1`: did not start), `output` (the end of what it printed) |

## Repository

| Type | When | Data |
|---|---|---|
| `git.cloned` | The first sandbox cloned the run's repository. | `base`, `branch`, `commit` |
| `git.committed` | A person committed from Factory. | `by`, `message`, `head`, `branch` |
| `git.pushed` | The branch was pushed: by a person from Factory, or by the agent from its sandbox (`by` is then `agent`). | `by`, `branch`, `head` or `refs` |
| `git.failed` | Cloning, committing or pushing failed. | `op` (`clone`, `commit`, `push`), `message`, `by` |
| `work.saved` | Before the work state was removed, what was not on GitHub was kept. | `commits`, `files`, `bundle`, `patch`, `branch` |
| `pull_request.opened` | A pull request was opened from the branch, or an open one taken up. | `number`, `url`, `title`, `draft`, `by` |

## Turns and messages

| Type | When | Data |
|---|---|---|
| `turn.started` | A turn began. | `turn`, `joins` (true if it joined a turn in progress) |
| `user.message` | A person's message. | `text`, `owner`, `turn`, `images` (attachments: `id`, `mimeType`, `name`, `size`) |
| `agent.message.delta` | A piece of the agent's answer. | `text` |
| `agent.thought.delta` | A piece of the agent's thinking. | `text` |
| `agent.plan` | The agent's plan, whole, each time it changes. | `entries`: `content`, `priority`, `status` |
| `turn.completed` | The turn ended. | `turn`, `stopReason` (such as `end_turn` or `cancelled`), and usage as reported by the agent |
| `turn.failed` | The turn ended with an error. | `turn`, `message`, and `errorKind` when the agent named one, such as `rate_limit` when the credential's limit is reached, or `interrupted` (see below) |

A sandbox that ends in the middle of a turn withdraws the open requests (`request.resolved`), fails the turns in progress (`turn.failed`) and writes `sandbox.stopped`. When it vanished without a word, as when its host stopped, cleanup finds the run later and writes the same events for it, with `errorKind: "interrupted"` and the run's `state` `interrupted`. Every change of a run's state is in its log, so a reader of the log alone always sees a turn end.

## Tools

| Type | When | Data |
|---|---|---|
| `tool.started` | The agent called a tool. | `id`, `title`, `kind` (read, edit, execute, search, fetch, think, …), `status`, `input` |
| `tool.updated` | Its status or output changed. | `id`, `status` (`in_progress`, `completed`, `failed`), `output`, `diffs` (`path`, `oldText`, `newText`) |

## Requests

| Type | When | Data |
|---|---|---|
| `permission.requested` | The agent asks before acting. | `id`, `tool`, `options` (`id`, `name`, `kind`: `allow_once`, `allow_always`, `reject_once`, `reject_always`) |
| `question.requested` | The agent asks a question. | `id`, `message`, `schema` (a JSON schema of the form) |
| `request.resolved` | A request was settled. | `id`, `outcome` (`answered`, `cancelled`, `withdrawn`), `by`, `answer` |

## Usage

| Type | When | Data |
|---|---|---|
| `usage` | The agent reported tokens, context and cost. | as reported by the agent |
| `limits` | The agent reported its subscription limits. | status, windows with utilization and reset time |
| `context.compacted` | The host had the agent compact its context before the sandbox slept. The turn's `user.message` has `compact: true` and owner `Factory`. | `role`, `before`, `after`, `size` (tokens), `reason`, `failed` when it did not work |
| `context.handed_over` | A session's context filled up; the next round starts a fresh session with a briefing of the run so far. So far for the advisor, at half its context window, or at about 150,000 tokens sent when its agent reports no window. | `role`, `session` (the one that ended), `reason` |
| `agent.unknown` | Something the agent sent that Factory does not know yet. | the original message |
