---
name: debugging-systematically
description: Use when something fails, behaves unexpectedly or a test is red and the cause is not obvious. Finds the root cause with a fast feedback loop and one hypothesis at a time before changing code, then proves the fix with a test.
---

# Debugging systematically

Do not change code until you can explain why it fails.

## Steps

1. **Get a feedback loop.** Find the fastest way to see the failure: a failing test, a script, a single command. If it takes minutes, make it take seconds before going on.
2. **Reproduce.** Make it fail on demand. Note exactly what you ran and what you saw.
3. **Read the evidence.** The full error, the stack trace, the logs, the recent changes (`git log -p` on the files involved). Compare with a case that works.
4. **One hypothesis at a time.** Say what you think is wrong and what observation would prove it. Test that, with a log line or a debugger, not with a fix.
5. **Fix the cause, not the symptom.** Write a test that fails because of the bug, then fix it, then run the whole suite.

## When it does not work

After three fixes that did not hold, stop. The problem is probably in your understanding or in the design, not in one more tweak. Write down what you know, what you tried and what you ruled out, and ask or step back.

## Gotchas

- Remove temporary logging and debug code before you finish.
- "Works now" after an unrelated change is not a fix. Find out why.
- Never paste secrets from logs or environment into the conversation.
