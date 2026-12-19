# Runs and conversations

## Starting a run

On **Home**, or on a [project](./projects.md)'s page to start it there, write what you want in the composer and press Enter. On Home, **Project** beside the task picks the project the run starts in, or none; Home keeps the choice for the next run. **New run** in the sidebar, or the key C, leads to the composer. Shift+Enter makes a new line.

- **Pictures**: paste them from the clipboard, drop them on the page, or pick them with the plus button. Up to ten per message; large ones are scaled down before sending. Useful for screenshots of bugs or designs.
- **Profile and options**: the button next to the plus shows the profile the run starts from and its model, for example "Builder · Default model". Behind it you choose:
  - the **profile** (see [Agent profiles](./profiles.md)),
  - **model**, **effort**, **mode** and any other option the agent offers, on top of the profile,
  - the **advisor** for this run, when there are advisor profiles,
  - the **machine**, when there is more than one host; "Any machine" picks the least busy one.

Which profile and model a run starts with when you pick nothing: the project's profile, else yours from **Settings → Run defaults**, else the server's default worker. Your model counts for runs that start from your profile; a profile picked in the composer brings its own. Your defaults hold for runs you start through the API or MCP too.

When no credential is connected yet, Home says so and runs cannot start.

## Modes

The mode decides when the agent asks before acting. Factory names them by what they do:

| Mode | The agent… |
|---|---|
| Asks first | asks before changing files or running commands that change things |
| Edits freely | edits files without asking, asks before other actions |
| Plans only | reads and plans, and asks before leaving the plan to make changes |
| Asks when risky | decides on its own for safe actions and asks for risky ones |
| Never asks | acts without asking |

Rules in a profile's rights apply in every mode: what is denied stays denied, also in "Never asks". Factory never answers a request in a person's place.

## Following the work

The conversation shows, in order:

- your messages, with their pictures;
- the agent's answers, as they are written;
- what the agent thought and did between two things it said, as one line: "Worked for 3m 40s · read 6 files · edited 2 files · ran 2 commands". Open it for the single steps; a thought opens to its text ("Thought for 8 seconds"), a tool call to its command, output or diff. While the agent works, the steps show as they happen;
- the agent's plan with its steps, updated as it goes;
- lines for sandbox events: started (and with which instructions, skills, helpers and rules), woke up, went to sleep and why;
- at the end of each turn: how long it took, tokens, context used and cost.

## Answering the agent

When the agent asks for permission or has a question, the run's state becomes **waiting**, the run appears under "Needs you" in the sidebar and on Home, and a card docks above the composer:

- **Permission**: what the agent wants to do in plain words, the exact command, and the options the agent offers, such as "Allow once", "Always allow …" and "Deny".
- **Question**: a form with the agent's choices or fields. You can also reply in your own words.

You can answer from Home too, without opening the run.

## Steering and stopping

- Send a message while the agent works to steer it: it joins the turn in progress.
- **Stop** ends what the agent is doing right now. The sandbox stays awake and the run goes on with your next message.
- `/` in the composer lists the agent's commands, and the skills of the run's profile, marked "Skill": Claude Code runs a skill when its name follows the slash. Type on to narrow them by name or description; the arrow keys choose, Tab or Enter inserts the command, Esc closes the list.
- `@` names a file, an earlier turn, an issue or pull request, another run, a commit or a port of the preview; see [the workspace](workspace.md#naming-things-with).

## Linked runs and issues

A run is linked with the issue or ticket it came from, its pull request, the runs and issues named in its messages, and the runs whose messages name it. Other runs that are linked with the same issue count too. The chip **N linked** under the title lists them: issues and pull requests open on GitHub, runs here, each saying how it is linked ("named here", "names this run", "also on #476"). Only what people write counts, not what the agent says. Other systems ask the same through `GET /api/links` or the MCP tool `get_links`.

## Changing options during a run

The picker in the composer changes model, effort, mode and other options for the run. The choice is kept with the run and applied again whenever a new sandbox starts.

## The sandbox menu

The button at the top right of a run ("Sandbox on factory-test · sleeps in 12:34") opens the sandbox menu:

- the machine and isolation level (gVisor or runc), the profile and credential,
- **Model use**: what the run's agents used so far, as cost and tokens; hover for the breakdown by model and kind of token,
- **Stay awake**: how long the sandbox waits after a turn before it sleeps: as set for all hosts, right away, 5 or 15 minutes, 1 hour, or until you put it to sleep,
- **Keep work**: how long the work state stays after the last turn (1, 7 or 30 days, or the run's own value); a standing run keeps it until deleted,
- **Advisor**: whether an advisor reads along in this run, and which,
- **Sleep now**, **Wake** (start a sandbox without a task, for example to use a preview), **Delete run** (removes the work state now; the conversation stays),
- **Make it standing** or **End standing**, for the run's owner and admins: a standing run keeps its work until someone deletes it, finishes a turn even past the sandbox's longest life, and keeps the last 30 days of its conversation. It suits a run a program sends work at intervals. The conversation notes each switch with who made it, and where older turns were dropped. See [Lifetimes](../operate/lifetimes.md#standing-runs).

## When the machines are full

A sandbox needs memory, a lot of it with the app running. Before one starts, Factory checks that its machine has room, and puts sandboxes to sleep that nobody has used for a while. When that is not enough, a new run or a message to a sleeping run waits: a box above the composer says where it stands ("Waiting for room, 2nd of 3 in line") and why, and the list shows the run as queued. It starts by itself as soon as there is room; you can take it back meanwhile. Messages to existing runs go before new runs. Waking a run by hand does not wait: it says that there is no room right now.

## When the context fills up

Every step of the agent reads its whole context, so a full context makes each step dearer, from the cache too. Once the agent's context is 60% full, a box above the composer says so and offers:

- **Compact now**, when the agent can compact (Claude Code can): it sends `/compact`, and the agent replaces the conversation so far with a summary. Later turns cost less and have room again, but details of earlier work are gone.
- **Fresh session**, for every agent: the agent writes a handover with the headings Goal, State, Decisions, Next steps and Open questions, and the run goes on in a new session of the agent. Factory puts the handover, the task as first written, the agent's latest plan and the branch ahead of the next message, so the new session starts from a page instead of the whole conversation. The conversation shows the handover as the agent's answer. For a sleeping run Factory does not wake the agent to write one; its own part is the briefing.

**Not now** hides the box until the context has grown by another tenth of the window.

A program that sends a run work at intervals can instead start every message in a new session, without the conversation so far and without a briefing: see [A new session](../reference/api.md#a-new-session).

Factory also does both by itself. After a turn that leaves the agent's context with **Fresh session from** tokens or more (400,000 by default, see [Lifetimes](../operate/lifetimes.md)), it hands over to a fresh session, after the advisor's review when the run has one; messages sent while the agent writes the handover are turned away with a note to send them again. Before a sandbox goes to sleep, it compacts a large context, see [Lifetimes](../operate/lifetimes.md#sleeping-and-waking). An advisor starts a fresh session with a briefing once its own fills up.

## Switching the credential

A run can change its credential while it runs, in the menu beside the composer (where model, effort and mode are), for example from your Max subscription to your team's API key when the subscription's 5-hour window is used up. The agent never holds the secret; the server puts it into each request, so:

- **Same kind** (subscription to subscription, key to key): the next request of the agent goes out with the new one, even in the middle of a turn.
- **Another kind** (subscription to API key or back): the agent signs in differently, so it needs a new sandbox. When the agent is idle the sandbox restarts at once; while it works, the new credential takes over when it has finished. The conversation goes on either way.

The first request after a switch reads the whole conversation again without the provider's cache, which counts against the new credential.

When a turn stops at a credential's limit, a box above the composer offers **Switch and send again** or **Switch only**, with the credentials you may use. Nothing switches by itself.

A subscription belongs to one person (see [Credentials](credentials.md)): a run may use only the subscriptions of the person who started it, besides shared API keys. Using someone else's subscription to get around one's own limits is what the providers forbid, and the server refuses it. Each switch is noted in the conversation with who made it.

## Switching the profile

The run's owner and admins can give the agent another worker profile in the same menu, under **Profile**, for example from a builder to a careful reviewer for the last turns. Only profiles of the run's agent are offered, since the agent's session goes on. The run takes the profile's options (model, effort, mode) and, when you may use it, its credential at once. Its instructions, skills, helpers and rules are files the agent reads when it starts, so they take over with a new sandbox: right away when the agent is idle, when it has finished while it works, and with the next message while the run sleeps. The conversation goes on in the new sandbox, and says who switched to which profile.

## Keyboard

On a Mac the shortcuts use ⌘, elsewhere Ctrl. Where the keyboard types `[`, `]` or `\` with Option or AltGr, as a German one does, hold it as well: `⌘⌥5` is `⌘[` there. `|` counts as Shift with `\`.

| Keys | What it does |
|---|---|
| `⌘K` | Search runs, projects and pages |
| `C` | New run, outside a text field |
| `⌘B` | Hide or show the sidebar |
| `⌘[` and `⌘]` | Back and forward |
| `⌘\` | Hide or show a run's workspace; `⇧⌘\` gives it the whole width |
| `⌘E` | Show a run's code, or hide it when it shows |
| `⌘P` | Open a file of the run |
| `⌘J` | Show a terminal in the run's sandbox, or hide it when it shows; owner and admins |

## The Runs page

**Runs** lists every run in a table, what needs you first. Each row says in plain words what is happening, in which repository and pull request, on which machine, who started it and when it last moved. Search at the top; filter by what a run needs (Needs you, Working, Resting, Ended), by owner, by repository and, once a run stands, by whether it stands. Standing runs carry a **standing** mark. Tick runs to put several to sleep or delete their work at once.

The list beside the navigation shows the runs too: what needs you, what is active, what is ready, stopped, asleep or expired, or grouped by repository if you prefer. With several people on a server, the filter above the list narrows it to your own.

## Through the API

Everything above is available through the [HTTP API](../reference/api.md). A run started there behaves the same; the interface shows it like any other.
