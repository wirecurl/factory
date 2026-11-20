---
name: test-first
description: Use when adding behavior or fixing a bug in code that has, or should have, automated tests. Writes the test first, watches it fail for the right reason, then writes the least code that makes it pass, one small slice at a time.
---

# Test first

The point of a test written first is that you have seen it fail. A test you never saw fail proves nothing.

## The cycle

1. **Red**: write one test for the next small piece of behavior. Run it. It must fail, and the failure message must be the one you expect. If it passes or fails for another reason, fix the test first.
2. **Green**: write the simplest code that makes it pass. Nothing for later.
3. **Clean up**: improve names and structure while the tests stay green.
4. Repeat with the next piece. Run the whole suite before you say you are done.

## What to test

- Behavior through the public interface: what a caller can observe. Not private helpers, not the order of internal calls.
- One reason to fail per test, with a name that says what should happen.
- For a bug: first a test that reproduces it, then the fix.

## Gotchas

- Do not change a test to make it pass unless the test itself was wrong; say so when you do.
- Mocks that only repeat the implementation make tests that cannot fail. Prefer real objects and fakes at the edges of the system.
- If the project has no test setup for this kind of code, say so and ask before inventing one.
