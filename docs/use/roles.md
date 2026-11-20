# Roles and the advisor

A role is what an agent is in a run. There are two:

- **Worker**: does the work. Every run has one.
- **Advisor**: reads along while the worker works and gives a second opinion, possibly with another model or provider.

## Standing instructions

Each role has instructions every agent of that role gets, before its profile's own. Read and change them at the top of each role's list under **Settings → Agent profiles**.

- **Workers** are told how the Factory sandbox works: what survives sleep, that they have no root rights, what to do when a network destination is refused, and that servers they start appear as previews.
- **Advisors** are told how to give a useful second opinion: what to look for, what to leave alone, to check before speaking, and to stay silent when the work is on track.

Factory's texts follow its updates until you change them; **Reset to Factory's text** brings them back.

## How the advisor works

- **When**: after each turn the worker finishes. With the cadence **end**, only after turns a person started, not after the ones the advisor started itself. A turn a person cancelled is not reviewed.
- **What it reads**: everything since its last look, as text: messages, the worker's thinking, tool calls with the files they changed and the output of failed ones, plans, and how each turn ended. Because it reads text, the advisor's agent and model are independent of the worker's.
- **Where**: in a second agent session in the same sandbox, so it can open files to check a point. It can only read: its tools are Read, Glob and Grep, and Factory turns down anything else it asks for. Its session continues across sandboxes, so it remembers what it already said.
- **What it says**: up to three notes per round, each a **nit**, **concern** or **blocker**, or nothing when the work is on track. Strictness decides how much: *relaxed* leaves nits out, *strict* also comments on tests, naming and edge cases.
- **What happens with the notes**:
  - **Concerns and blockers** go to the worker at once, as a turn of their own, marked as coming from the advisor. The worker weighs them and may disagree. That turn's review starts no further turn, so the two cannot loop.
  - **Nits** wait for the next message from a person and go along with it to the worker, without changing the message in the conversation.
- **In the conversation**: a line while it reviews, then a card with its notes by severity, or a line that it has nothing to add.
- **Credential**: the advisor uses the run's credential.

## Turning roles on and off

- **By default**: under the advisor's list, "Joins new runs" decides whether new runs get the default advisor.
- **When starting a run**: in the composer's picker, "Advisor" chooses one or none for this run.
- **Later**: in a run's sandbox menu, "Advisor" switches it on, off, or to another profile.
