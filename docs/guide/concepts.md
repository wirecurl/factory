# Concepts

The words Factory uses, in the order you meet them.

## Run

A **run** is one piece of work with an agent: a conversation, the agent's session, and the files it works on. A run starts with a first message and can go on for days. It has an owner (who started it) and a title the agent gives it.

Each message you send starts a **turn**. The agent works until it finishes the turn, needs an answer from you, or is stopped. While it works you can send more messages; they join the turn in progress ("steering").

A run's **state** is one of:

| State | Meaning |
|---|---|
| running | the agent is working |
| waiting | the agent waits for a person: a permission request or a question |
| idle | the last turn ended; the run waits for the next message |
| failed | the last turn ended with an error; the run can go on |
| interrupted | the sandbox ended in the middle of a turn; the run can go on |
| expired | the work state was removed; the conversation stays readable |

The interface also shows whether a resting run's sandbox is awake or asleep.

## Sandbox

A **sandbox** is the container a run works in. It mounts the run's **work state**: two Docker volumes, one for `/work` and one for the home directory, which also holds the agent's session. A sandbox serves any number of turns and **goes to sleep** after a while without activity: the container is removed, the volumes stay. The next message starts a new sandbox on the same volumes and the agent picks up its session. Processes do not survive sleep.

## Event log

Everything that happens in a run is an **event** in its log: the messages, the agent's thinking, tool calls and their results, file changes, plans, requests and answers, sandboxes starting and stopping, usage and costs. The log only grows; each event has a sequence number. The interface, the API stream and later integrations all read the same log. See [Events](../reference/events.md).

## Server and hosts

The **server** keeps every run's record and full event log, and everything shared. **Hosts** run the sandboxes and keep the work state. A run stays on the host it started on, because its volumes are there. The server's own machine is a host too, unless you turn that off.

Hosts connect to the server, not the other way round. Each host keeps three connections open: one for commands and events, one for previews, and one for everything its sandboxes send out. See [Hosts](../operate/hosts.md).

## Credential

A **credential** is a Claude subscription token or an API key, stored encrypted on the server. Runs borrow it: the sandbox has a placeholder, and the server puts in the real secret as a request leaves. See [Credentials](../use/credentials.md).

## Profile and role

A **profile** says how an agent works in a run: which agent, which model, effort and mode, which credential, its instructions, skills, helpers and rights. Each profile has a **role**:

- a **worker** does the work of a run;
- an **advisor** reads along and gives a second opinion (being built).

Every role has standing instructions that all its profiles share. Each role has a default profile; new runs start from it unless they pick another. See [Agent profiles](../use/profiles.md) and [Roles and the advisor](../use/roles.md).

## Skill and helper

A **skill** is a set of instructions the agent loads when a task matches its description, for example how to verify a user interface in a browser. A **helper** is a smaller agent the main agent can hand work to, with its own instructions, tools and model, for example a fast read-only scout. Both live in the server's library and are given to agents through profiles. See [Skills and helpers](../use/skills.md).

## Preview

A **preview** is the address at which a server inside a sandbox can be opened in a browser. Factory finds ports the agent listens on by itself and publishes each one at an address with a secret part per run. See [Previews](../operate/previews.md).
