---
name: handling-review-feedback
description: Use when receiving review comments, advisor notes or suggestions on your work. Checks each point against the code before acting, fixes what is right, pushes back with reasons on what is not, and avoids changes nobody needs.
---

# Handling review feedback

Feedback is information, not an order. Treat each point on its merits.

## For each point

1. Restate it in one line, to be sure you understood it.
2. Check it against the code: is it true here, in this codebase, for this change?
3. Then:
   - **Right**: fix it, and say what you changed.
   - **Wrong**: say why, with evidence (a test, a line of code, a requirement).
   - **Unclear**: ask one precise question.
   - **Right but not needed now**: say so, and why it can wait.

## Gotchas

- No thanks, praise or "great point" before the substance. Just answer.
- Do not apply a suggestion you think is wrong to avoid a discussion.
- Do not add features or abstractions because a comment hinted at them. Build what the task needs.
- After fixing, run the checks again.
