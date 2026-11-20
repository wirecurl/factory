---
name: verifying-before-done
description: Use right before saying a task is done, fixed, passing or ready. Proves the claim by running the commands that show it, reading their output, and reporting what was checked and what was not.
---

# Verifying before done

"Done" is a claim. Back it with evidence from this session, not from memory or intention.

## Steps

1. Name the command that would prove the work: the tests, the build, the linter, the type checker, a request to the running app.
2. Run it now, after your last change.
3. Read the output. Count failures and warnings; do not skim.
4. For a bug fix, check that the test would catch the bug: undo the fix, see the test fail, put the fix back.
5. For a user-facing change, look at it: open the page, call the endpoint.

## Report

- What you ran and the result, in one or two lines each.
- What you could not verify, and why.
- Anything you noticed that still looks wrong.

## Gotchas

- "Should work", "probably" and "I believe" mean it is not verified. Either verify it or say it is not.
- A green run of part of the suite is not a green suite. Say which part ran.
- Do not hide a failing check by skipping or loosening it.
