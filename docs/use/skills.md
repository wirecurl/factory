# Skills and helpers

**Settings → Skills and helpers** is the library that profiles draw from.

## Skills

A skill is a set of instructions for one kind of task, such as "verify a user interface in a browser" or "debug systematically". The agent always sees each skill's name and description; it reads the rest only when a task matches. So a profile can carry many skills without crowding the agent's attention.

Skills follow the [Agent Skills](https://agentskills.io) format, which Claude Code, Codex and other agents share:

- **name**: lowercase letters, digits and dashes, unique in the library.
- **description**: what the skill does and when to use it, main trigger first. The agent decides by it whether to load the skill, so be concrete.
- **instructions**: Markdown. Keep them short and specific: a default way of working, a fixed form for the result, and a "Gotchas" section with the mistakes agents actually make.

Claude Code itself has a few built-in skills (such as `code-review` and `security-review`). Avoid their names for your own.

## Helpers

A helper is a smaller agent the main agent can hand work to: it gets a task, works in its own context and returns a result. That keeps long searches or test logs out of the main conversation, and lets a fast model do simple work.

- **name** and **description**: the main agent decides by the description when to use the helper.
- **tools**: what the helper may use, such as `Read, Grep, Glob, Bash`. Empty means all the main agent has.
- **model**: Haiku (fast), Sonnet, Opus (thorough), or the main agent's.
- **instructions**: its role and the form of its answer.

## Shipped entries

Factory ships a set of skills and helpers ([starter set](../reference/starter-set.md)). Like shipped profiles, they follow Factory's updates until you change them, show "changed here" when you did, can be reset, and stay deleted when you delete them.

The list shows for each entry which profiles use it.
