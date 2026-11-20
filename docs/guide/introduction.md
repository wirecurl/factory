# Introduction

Factory runs coding agents, such as Claude Code, in sandboxes on Linux machines you control. You give an agent a task in the web interface (or through the API), watch it work, answer its questions, look at what it changed and try the result in a preview. Every run has its own isolated container and keeps its work between messages.

## Why

Coding agents are most useful when they can work on their own: install packages, run tests, start servers, take their time. That is also when they are risky to run on a laptop or a shared server. Factory gives each run a place of its own, with:

- **isolation**: a container per run, with gVisor where it is installed, no access to the host, no Docker socket, CPU and memory limits;
- **no secrets inside**: credentials stay on the server; the sandbox holds a placeholder, and the server puts the real secret into requests as they leave;
- **controlled network**: sandboxes reach the internet only through the server, which allows model APIs, code hosts and package registries and refuses the rest unless you allow it;
- **a complete record**: every message, tool call, file change and decision is in an event log you can read later, stream live or build on.

## How it fits together

```
 Browser / API clients
        │
        ▼
 factory serve ──────────────── the server: web interface, API, event logs,
   │   ▲                        credentials, network exit, profiles
   │   │  one outgoing connection per host (TLS, certificates on both sides)
   ▼   │
 factory host (machine 1) ──── sandboxes ── runner ── agent (Claude Code)
 factory host (machine 2) ──── sandboxes ── …
```

- The **server** (`factory serve`) is where people and programs talk to Factory. It keeps the record of every run and everything that is shared: credentials, profiles, skills, network rules. On a single machine it is also a host.
- **Hosts** (`factory host`) are the machines that run sandboxes. Each one connects out to the server and keeps that connection open; you add a host with one command shown in the interface.
- In each sandbox, the **runner** starts the agent and translates between the agent's protocol (the [Agent Client Protocol](https://agentclientprotocol.com)) and Factory's events.

All three are the same binary, `factory`.

## What you can do today

- Start runs from the web interface, with pictures pasted from the clipboard, and follow them live: messages, thinking, tool calls, plans, permission requests and questions.
- Steer an agent while it works, stop it, change its model, effort and mode.
- See every change as a diff, browse the files, and open any server the agent starts in a preview, also from outside.
- Run on several machines, with a live view of every host and connection.
- Keep Claude subscription tokens and API keys on the server only, with their use and limits visible.
- Decide where sandboxes may connect, and watch the traffic.
- Define agent profiles with instructions, skills, helpers and rights, starting from a shipped set for building, design, planning, debugging, review, security, operations and writing.

## What is not there yet

- Sign-in for the web interface. Until then, keep the server on localhost and reach it through an SSH tunnel.
- HTTPS and domains managed from the interface.
- The advisor reading along (its profiles can be prepared already).
- Codex as an agent.
- Git integration (cloning repositories, pushing branches, pull requests).
- Shipping the sandbox image to new hosts automatically.

Next: [Quick start](./quickstart.md).
