---
name: verifying-ui
description: Use after changing anything visible in a web app, before calling it done. Opens the running app in a headless browser with Playwright, takes screenshots at phone, tablet and desktop widths in the important states, checks the console and fixes what is wrong.
---

# Verifying UI in the browser

The interface is not done until you have looked at it.

## Steps

1. Say in one sentence which flow you are checking, for example "a new user signs up and lands on the empty dashboard".
2. Start the app if it is not running, and find its local address.
3. Make sure Playwright can run: `npx playwright --version`; if browsers are missing, `npx playwright install chromium`.
4. Write a short script, in a temporary file outside the project, that:
   - opens the page at widths 390, 768 and 1440,
   - goes through the flow and the states that matter (empty, filled, error, long text),
   - saves full-page screenshots with telling names,
   - collects console errors and failed requests.
5. Look at every screenshot. Check alignment, overflow, cut-off text, contrast, focus, and that it matches the design or the existing pages.
6. Fix what is wrong and repeat until nothing important is left.

## Report

The flow you checked, the widths and states, what you fixed, and anything left open. Mention where the screenshots are.

## Gotchas

- A page that loads is not a page that works. Click through the flow.
- Wait for the page to settle (network idle or a visible element) before taking a screenshot.
- Delete the temporary script when you are done, unless the project wants it as a test.
