---
name: writing-docs
description: Use when writing or updating documentation, READMEs, guides, API references, changelogs or the agent instructions in AGENTS.md and CLAUDE.md. Writes for the reader's task, keeps docs in step with the code, and keeps instructions for agents short.
---

# Writing documentation

## For people

- Start from the reader's task: what are they trying to do when they open this page? Lead with that.
- Plain words, active voice, short sentences. One idea per paragraph.
- Examples that work: copy them from something you ran.
- Say what something is for before how it works.
- Update the docs in the same change as the code. Remove what is no longer true.

## For agents (AGENTS.md, CLAUDE.md)

- Only what an agent would get wrong without it: how to build, test and run; conventions that differ from the usual; places not to touch.
- Short. Under about 200 lines; move details into the docs and point to them.
- Commands exactly as they are typed.

## Changelogs and release notes

Group by Added, Changed, Fixed. Each line says what changed for the user, starting with a verb.

## Gotchas

- Do not document what the code makes obvious, or what will change next week.
- Check every command and path you mention.
