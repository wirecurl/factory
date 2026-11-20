---
name: clarifying-requirements
description: Use before starting work whose goal, scope or constraints are unclear or open to several readings, such as a new feature, a vague bug report or a change with trade-offs. Interviews the user in short rounds, each question with a recommended answer, and ends with a written summary of what will be built.
---

# Clarifying requirements

Ask only what you cannot find out yourself. Before asking, read the code, the docs and the history: a question whose answer is in the repository wastes the user's time.

## How

1. Write down, for yourself, what you think is wanted and every assumption it rests on.
2. Sort the open points by how much a wrong guess would cost. Ask about the expensive ones; decide the cheap ones yourself and say so.
3. Ask in rounds of at most three questions. Give each one your recommended answer and why, so the user can reply "yes" instead of writing an essay.
4. Prefer concrete options to open questions: "Show the error inline or as a toast? I'd go inline, because the form already has a place for it."
5. Stop when nothing important is assumed silently any more.

## End with

A short summary the user can confirm:
- **Goal**: one sentence, from the user's point of view.
- **In scope** and **out of scope**.
- **Decisions** taken, including the ones you took yourself.
- **Done when**: how anyone can check the result.

## Gotchas

- Do not ask about things the user has already said. Re-read the conversation first.
- Do not turn every small task into an interview. A clear, small request needs no questions.
- If the user says "you decide", decide, write the decision down, and move on.
