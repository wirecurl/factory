# Agent profiles

A profile describes how an agent works in a run. **Settings → Agent profiles** lists them by role; a new server comes with a [starter set](../reference/starter-set.md).

## What a profile holds

| Part | What it does |
|---|---|
| Name and role | Worker (does the work) or advisor (reads along). |
| Agent | Claude Code for now; Codex follows. |
| Options | Model, effort, mode, and whatever else the agent offers (such as Ultracode or Fast mode). |
| Credential | A specific one, or the default credential of the agent's provider. A run whose person may not use the profile's gets another; see [Credentials](credentials.md#whose-a-subscription-is). |
| Instructions | How this profile works, in Markdown. They come after what every agent of the role is told. |
| Skills | From the library: instructions the agent loads when a task matches. |
| Helpers | From the library: smaller agents it can hand work to. |
| Rights | Rules for the agent's tools: always allowed, denied, and optionally "only these rules". |
| Advisor only | When it reads along (after every turn, or when the work is done) and how strict it is. |

Each role has a **default** profile. New runs start from the default worker unless they choose another one in the composer.

## Instructions

Write what this agent should do differently from a general one: its focus, its standards, what to check before it is done. Keep them short; the agent is capable, and every line costs attention. The standing instructions of the role come first: open "What every worker is told" at the top of the role's list to read or change them.

## Rights

Rules use Claude Code's permission syntax, one per line:

| Rule | Matches |
|---|---|
| `Edit` | every file edit |
| `Edit(docs/**)` | edits under `docs/` |
| `Bash(npm test:*)` | the command `npm test` with any arguments |
| `Bash(git push:*)` | `git push` with any arguments |
| `WebFetch` | fetching web pages |
| `mcp__github__create_issue` | one tool of an MCP server |

- **Always allowed** rules let the agent act without asking.
- **Denied** rules block, in every mode, also in "Never asks". The read-only reviewer profiles deny `Edit`, `Write` and `NotebookEdit`.
- **Only these rules apply** ignores rules from the repository and from the agent's own settings.

## How a profile reaches the agent

When a sandbox starts, the server turns the run's profile into files and the host mounts them **read-only** at `/etc/claude-code` inside the sandbox. That is where Claude Code reads managed instructions (`CLAUDE.md`) and managed settings (`managed-settings.json`); they take precedence over a repository's files, and the agent cannot change them. The runner links the profile's skills and helpers into `~/.claude/skills` and `~/.claude/agents`, next to any the agent made itself.

Changes to a profile reach a run with its next sandbox. A run can also [switch to another profile](runs.md#switching-the-profile) of its agent. The run's conversation says what each sandbox started with, for example "Sandbox started with instructions, 5 skills, 3 helpers".

## Shipped profiles stay current

Profiles from the starter set say so on their page. As long as nobody changes one here, it takes the new text when a new version of Factory brings one. Once changed, it keeps your version and shows "changed here"; **Reset to Factory's version** brings back the shipped one. Deleted shipped profiles do not come back.

## Duplicating

To adapt a shipped profile without losing its updates, duplicate it from its menu and change the copy.
