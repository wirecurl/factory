# Events

Every run has an event log: one JSON object per event, in order, never changed afterwards. Only a standing run's log loses its oldest turns, see below.

```json
{ "seq": 42, "time": "2026-11-20T09:15:02.31Z", "run": "20261120-091500-a1b2c3", "type": "tool.started", "data": { … } }
```

`seq` counts from 0 without gaps. Read the log with `GET /api/runs/{id}/events` (server-sent events, resumable with `?after=<seq>`), or from `events.jsonl` in the run's directory.

A [standing run](api.md#standing-runs) keeps the events of the last 30 days (`standingEvents`). Older turns are dropped whole; the events that stay keep their `seq`, and new ones count on, so the log starts at a later number. A reader that asks for events after a position that is gone gets the oldest kept, the first marked `"truncated": true`.

## Run and sandbox

| Type | When | Data |
|---|---|---|
| `run.created` | The run was made. | `owner`, `image` |
| `sandbox.started` | A sandbox started for the run. | `container`, `runtime`, `resumed`, `kit` (what the profile gave the agent: `instructions`, `rules`, `skills`, `helpers`) |
| `sandbox.stopped` | The sandbox ended. | `reason`, the run's `state` afterwards, `expiresAt`; `memory`: `limit` and `peak` in bytes, and `app` when the app ran in it; when nobody stopped it, `cause`: `memory` (it ran out of memory), `killed` (killed from outside) or `exited` (it ended by itself) |
| `sandbox.memory` | The sandbox uses most of its memory limit (`level` `high`), or no longer does (`ok`). When it needs more than the limit, the kernel ends it. | `level`, `used`, `limit` (bytes), `message` |
| `session.started` | The agent's session is ready. | `sessionId`, `resumed`, `fresh` (a new session after a handover, in the same sandbox), `steering` (whether messages can join a turn), `agent` (`name`, `version`) |
| `session.info` | The agent named the session. | `title` |
| `session.config` | The agent's options and their current values. | `options` |
| `config.failed` | An option could not be set. | `id`, `value`, `message` |
| `agent.commands` | The agent's slash commands. | `commands` |
| `preview.ports` | Ports listening in the sandbox changed. | `ports`: `port`, `url`, and when it could be told, `command` and `dir` that started the server |
| `standing.changed` | The run's owner or an admin made the run standing, or ended that. | `standing`, `by` |
| `credential.changed` | The run's credential was switched. | `credential` and `from` (names), `by`; `restart`: `now` or `after the turn` when it needs a new sandbox |
| `profile.changed` | The run's agent was given another profile. | `profile` and `from` (names), `by`; `restart`: `now` or `after the turn` for an awake sandbox |
| `terminal.opened` | A person opened a shell in the run's sandbox. What they type is not recorded. | `by` |
| `service.started` | A woken sandbox started a server the run remembers. | `port`, `command`, `dir`; `alreadyRunning` when something listened there already |
| `service.exited` | Such a server ended, or could not start. | `port`, `command`, `dir`, `code` (`-1`: did not start), `output` (the end of what it printed) |
| `app.wanted` | The agent asked for the app with `factory app start`; Factory starts it as for anyone else. | `by`: `agent` |
| `app.started` | The app was set up and started as `factory.yml` says, or, without one, the servers the run knows were started. | `file`, `setup`, `start`, `seconds` (the setup); `alreadyRunning` when it still ran; `by`: `agent` when the agent asked for it |
| `app.failed` | Reading `factory.yml`, the setup or a start command failed; nothing more starts. | `stage` (`file`, `setup`, `start`), `command`, `code`, `output` |
| `app.exited` | A start command of `factory.yml` ended. | `command`, `code`, `output` |
| `app.stopped` | The app was stopped: on request, when its servers ended, also those the agent started, and its Compose services were stopped (not removed); or a few minutes after the agent's turn, when what the agent started for it ended and nobody opened the preview since. The sandbox and the agent go on. | `stopped` (the commands of the servers ended), `compose`, `by` (`agent` when it concerned what the agent started, or the agent stopped it), `reason`; `partial` when only servers the agent started itself ended and the app goes on |
| `app.held` | The run starts its app with every sandbox, but this one did not: the last ran out of memory. It starts when someone opens the preview or starts it. | `message` |
| `app.missing` | The app was to start, but the repository has no `factory.yml` and the run knows no server. The run asks what to do. | `repo`; `quiet` when the repository's runs do not ask |
| `app.decided` | Someone answered that question. | `decision` (`setup`, `here`, `never`, `ask`), `by`, `run` (the run that sets the app up) |

## Repository

| Type | When | Data |
|---|---|---|
| `git.cloned` | The first sandbox cloned the run's repository. | `base`, `branch`, `commit` |
| `git.committed` | A person committed from Factory. | `by`, `message`, `head`, `branch` |
| `git.pushed` | The branch was pushed: by a person from Factory, or by the agent from its sandbox (`by` is then `agent`). | `by`, `branch`, `head` or `refs` |
| `git.failed` | Cloning, committing or pushing failed. | `op` (`clone`, `commit`, `push`), `message`, `by` |
| `work.saved` | Before the work state was removed, what was not on GitHub was kept. | `commits`, `files`, `bundle`, `patch`, `branch` |
| `pull_request.opened` | A pull request was opened from the branch, or an open one taken up. | `number`, `url`, `title`, `draft`, `by` |
| `github.token_expired` | The run's own GitHub token expired, and something needed it before a new one came. Once per token. | `kind`, `expiresAt`, `use` (`fetch`, `push`, `pull_request`), `repo` |
| `github.token_refused` | GitHub refused the run's own token: revoked, or without access to the repository. Once per token and status. | `kind`, `status` (401 or 403), `use`, `repo`, `message` |
| `github.token_renewed` | The run got a new token of its own. | `kind`, `expiresAt`, `by` |

## Turns and messages

| Type | When | Data |
|---|---|---|
| `turn.started` | A turn began. | `turn`, `joins` (true if it joined a turn in progress) |
| `user.message` | A person's message. | `text`, `owner`, `turn`, `images` (attachments: `id`, `mimeType`, `name`, `size`), `briefed` when a fresh session's briefing went ahead of it |
| `agent.message.delta` | A piece of the agent's answer. | `text` |
| `agent.thought.delta` | A piece of the agent's thinking. | `text` |
| `agent.plan` | The agent's plan, whole, each time it changes. | `entries`: `content`, `priority`, `status` |
| `turn.completed` | The turn ended. | `turn`, `stopReason` (such as `end_turn` or `cancelled`), and usage as reported by the agent |
| `turn.failed` | The turn ended with an error. | `turn`, `message`, and `errorKind` when the agent named one, such as `rate_limit` when the credential's limit is reached |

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

## Network

| Type | When | Data |
|---|---|---|
| `mcp.changed` | The run's MCP servers were replaced. | `servers` (`name`, `url`; never headers), `by` |
| `reach.asked` | The sandbox was refused a destination off the server's allowlist, and the run asks whether it may reach it. Once per destination and run, for at most ten open questions; not for destinations decided already. | `target` (the allowlist entry that would permit it: `example.com`, or `example.com:8443` for another port than 80 and 443), `host`, `port` |
| `reach.decided` | Someone decided about a destination for the run, asked for or not; also right after `run.created` for each destination the run was started with. | `target`, `decision` (`run`: allowed for this run; `always`: put on the server's allowlist; `no`: declined, or taken back), `by` |

Neither carries a path, header or body. See [What a run may reach](api.md#what-a-run-may-reach).

## Usage

| Type | When | Data |
|---|---|---|
| `usage` | The agent reported tokens, context and cost. | as reported by the agent |
| `limits` | The agent reported its subscription limits. | status, windows with utilization and reset time |
| `aside.asked` | A person asked about lines of the code on the side. | `id`, `thread` (the id of the thread's first question), `path`, `from`, `to`, `side` (`new` or `old`), `lang`, `snippet`, `text`, `by` |
| `aside.answered` | The session that only reads answered. | `id`, `thread`, `text`, `usage` |
| `aside.failed` | The question could not be answered. | `id`, `thread`, `message` |
| `context.compacted` | The host had the agent compact its context before the sandbox slept. The turn's `user.message` has `compact: true` and owner `Factory`. | `role`, `before`, `after`, `size` (tokens), `reason`, `failed` when it did not work |
| `context.handed_over` | A session's context filled up, or a person asked; the next round starts a fresh session with a briefing of the run so far. The advisor hands over at half its context window, or at about 150,000 tokens sent when its agent reports no window. The worker hands over after a turn that leaves **Fresh session from** tokens or more; it first writes a handover in a turn whose `user.message` has `handover: true` and owner `Factory`. | `role`, `session` (the one that ended), `reason`, `by` when a person asked, `before` (tokens), `briefing` (worker: what the next message starts from), `noNote` when the old session wrote no handover, `failed` when the handover did not happen |
| `session.new` | A message asked for a new session of the worker; it takes that message without the conversation so far and without a briefing. | `role` (`worker`), `session` (the one left behind, empty when there was none), `by` |
| `agent.unknown` | Something the agent sent that Factory does not know yet. | the original message |
