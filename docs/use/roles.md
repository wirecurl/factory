# Roles and the advisor

A role is what an agent is in a run. There are two:

- **Worker**: does the work. Every run has one.
- **Advisor**: reads along while the worker works and gives a second opinion, possibly with another model or provider.

::: info The advisor is being built
Advisor profiles, their settings and the choice per run are in place, so you can prepare them. Advisors do not join runs yet.
:::

## Standing instructions

Each role has instructions every agent of that role gets, before its profile's own. Read and change them at the top of each role's list under **Settings → Agent profiles**.

- **Workers** are told how the Factory sandbox works: what survives sleep, that they have no root rights, what to do when a network destination is refused, and that servers they start appear as previews.
- **Advisors** are told how to give a useful second opinion: what to look for, what to leave alone, to check before speaking, and to stay silent when the work is on track.

Factory's texts follow its updates until you change them; **Reset to Factory's text** brings them back.

## How the advisor will work

- It gets the new part of the run's log after each turn (or when the work is done), including the worker's reasoning and tool calls.
- It may only read; its rights deny editing.
- Each note has a severity: **nit** (passed on at the next pause), **concern** (reaches the worker while it works; the worker decides), **blocker** (interrupts).
- It stays quiet when the work is on track, never repeats itself, and does not restart a worker a person has stopped.
- Its notes appear in the conversation as cards, with model and cost.

## Turning roles on and off

- **By default**: under the advisor's list, "Joins new runs" decides whether new runs get the default advisor.
- **When starting a run**: in the composer's picker, "Advisor" chooses one or none for this run.
- **Later**: in a run's sandbox menu, "Advisor" switches it on, off, or to another profile.
