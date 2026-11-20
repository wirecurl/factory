---
layout: home
hero:
  name: Factory
  text: Sandboxes for coding agents on your own machines
  tagline: Run Claude Code and other agents in isolated sandboxes on Linux hosts you control, steer them from one web interface, and keep secrets and network under your rules.
  actions:
    - theme: brand
      text: Introduction
      link: /guide/introduction
    - theme: alt
      text: Quick start
      link: /guide/quickstart
features:
  - title: Isolated by default
    details: Every run works in its own container, with gVisor where available. Sandboxes never hold a secret and reach the internet only through the server.
  - title: Your machines
    details: One server, any number of hosts. Hosts connect out to the server, so they need no open port and can sit behind NAT.
  - title: Everything in the interface
    details: Conversations, changes, files and previews; hosts with live connection status; credentials, network rules, profiles, skills and helpers.
  - title: Roles with intent
    details: Profiles say what an agent does, with which model, instructions, skills, helpers and rights. A starter set ships with Factory and stays current.
---

::: warning Not released yet
Factory is in active development. Interfaces and file formats may still change.
:::
