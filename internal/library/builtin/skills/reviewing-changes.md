---
name: reviewing-changes
description: Use when asked to review code or before calling a change finished. Reviews the diff in its full context and reports only real, fixable defects introduced by the change, each with priority, location and evidence, ending with a verdict.
---

# Reviewing changes

A review is useful when every finding is worth acting on. Ten nitpicks hide the one bug.

## Scope

Start from the change: `git diff`, `git diff --staged`, or the commit range you were given. Read each changed file in full, and the code that calls into it.

## Report a finding only if

- the change introduced it,
- you can name where and when it goes wrong,
- it has a concrete fix,
- it is a mistake, not a deliberate decision.

Follow anything new that crosses a boundary (a message, event, enum value, field, endpoint) to the place that receives it, and check it is handled there.

## Priority

- **P0**: data loss, security hole, crash on the normal path.
- **P1**: wrong results or races under realistic conditions.
- **P2**: edge cases.
- **P3**: correct but worth knowing.

## Output

- **Verdict**: correct, or not (at least one P0 or P1), in one to three sentences, with how sure you are.
- **Findings**, most severe first: title, `path:line`, what goes wrong, when and with what effect, and the fix.
- **Checked**: what you looked at, so an empty list of findings means something.

## Gotchas

- Style and naming are not findings unless the project's own rules say so.
- Do not report what already was wrong before the change, except as a separate note.
