---
name: finishing-work
description: Use when the work on a task is complete and it is time to hand it over: before committing, pushing or opening a pull request. Leaves a clean, reviewed, verified change with a clear message, and nothing stray behind.
---

# Finishing work

## Checklist

1. **Verified**: tests, build and linters pass now, after your last change.
2. **Clean diff**: read `git diff` once more. No debug output, commented-out code, unrelated changes, stray files or secrets.
3. **Follow the project**: its commit message style, branch naming and pull request template, as the history and docs show them.
4. **Message**: what changed and why, in the project's language. The reader of the history needs the reason more than a list of files.
5. **Pull request** (when asked for one): what the change does, how it was tested, and anything the reviewer should look at closely.

## Gotchas

- Do not commit, push or open a pull request unless that is part of the task.
- Never force-push to shared branches or rewrite history others may have.
- If something is left undone, say so in the message instead of hiding it.
