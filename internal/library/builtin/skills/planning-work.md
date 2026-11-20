---
name: planning-work
description: Use when a task is too big to do in one go or touches several parts of the system, before writing code. Turns a goal into a written plan of small, checkable steps with exact files, interfaces and how each step is verified.
---

# Planning work

A plan is good when someone else could carry it out without asking you anything.

## Before writing it

- Read how the codebase already solves similar problems and follow that. Name the places with `path:line`.
- Choose one approach. Mention alternatives only if the choice is genuinely close, and then say which one you recommend and why.

## The plan

Start with a short header:
- **Goal**: what changes for the user.
- **Approach**: the design in a few sentences, with the main types, interfaces or endpoints.
- **Constraints**: what must not change or break.

Then numbered steps. Each step:
- does one thing that can be checked on its own,
- names the files it touches and the functions or interfaces it adds or changes,
- says how to verify it: a test to write, a command to run, a page to look at.

Order the steps so the system works after each one. Prefer thin end-to-end slices to building one layer at a time.

## Review it before handing it over

- Does every requirement map to a step? Does any step do something nobody asked for?
- Do names and types match across steps?
- Is the plan in proportion to the task? A small fix needs three steps, not twenty.

## Gotchas

- "Refactor X" is not a step. Say what moves where and why.
- Do not plan what you have not read. If a step depends on code you have not looked at, look first.
