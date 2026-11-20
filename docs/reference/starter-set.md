# Starter set

A new server comes with these profiles, skills and helpers, and with standing instructions for workers and advisors. They live in `internal/library/builtin` in the source. Entries nobody changed take new texts from Factory updates; see [Agent profiles](../use/profiles.md#shipped-profiles-stay-current).

The texts follow current practice for agent instructions: short rules the agent would get wrong without, a fixed form for results, and the mistakes to avoid. The skills use the [Agent Skills](https://agentskills.io) format. They draw on ideas from obra/superpowers, Anthropic's skills, Vercel's web interface guidelines, mattpocock/skills and oh-my-pi, in Factory's own words.

## Profiles

| Profile | Role | Model, effort, mode | Skills | Helpers | Denied |
|---|---|---|---|---|---|
| Builder (default) | worker | Default, high, Asks when risky | `clarifying-requirements`, `planning-work`, `test-first`, `debugging-systematically`, `verifying-before-done`, `handling-review-feedback`, `finishing-work` | `scout`, `reviewer`, `test-runner` | – |
| UI/UX designer | worker | Opus, high, Asks when risky | `designing-interfaces`, `verifying-ui`, `clarifying-requirements`, `verifying-before-done`, `finishing-work` | `scout`, `ui-checker`, `reviewer` | – |
| Planner | worker | Opus, high, Plans only | `clarifying-requirements`, `planning-work` | `scout` | – |
| Debugger | worker | Opus, high, Asks when risky | `debugging-systematically`, `test-first`, `verifying-before-done` | `scout`, `test-runner` | – |
| Reviewer | worker | Opus, high, Asks when risky | `reviewing-changes`, `reviewing-security` | `scout`, `test-runner`, `security-reviewer` | `Edit`, `Write`, `NotebookEdit` |
| Security reviewer | worker | Opus, high, Asks when risky | `reviewing-security` | `scout` | `Edit`, `Write`, `NotebookEdit` |
| Operator | worker | Sonnet, medium, Asks first | `fixing-ci`, `verifying-before-done` | `scout`, `test-runner` | – |
| Technical writer | worker | Sonnet, medium, Asks when risky | `writing-docs`, `clarifying-requirements`, `finishing-work` | `scout` | – |
| Advisor (default) | advisor | Opus, medium, Asks first | – | – | `Edit`, `Write`, `NotebookEdit` |

Each profile's instructions are on its page in Settings → Agent profiles.

## Skills

| Skill | When the agent uses it |
|---|---|
| `clarifying-requirements` | Use before starting work whose goal, scope or constraints are unclear or open to several readings, such as a new feature, a vague bug report or a change with trade-offs. Interviews the user in short rounds, each question with a recommended answer, and ends with a written summary of what will be built. |
| `debugging-systematically` | Use when something fails, behaves unexpectedly or a test is red and the cause is not obvious. Finds the root cause with a fast feedback loop and one hypothesis at a time before changing code, then proves the fix with a test. |
| `designing-interfaces` | Use when building or changing anything people see and use: pages, components, forms, dashboards, emails, landing pages. Designs deliberately from the subject and the existing design system, avoids the generic look of generated interfaces, and meets accessibility and responsiveness as a floor. |
| `finishing-work` | Use when the work on a task is complete and it is time to hand it over: before committing, pushing or opening a pull request. Leaves a clean, reviewed, verified change with a clear message, and nothing stray behind. |
| `fixing-ci` | Use when a build, pipeline, deployment or test run fails in CI or an environment, or when changing infrastructure, containers or configuration. Reads the logs first, reproduces locally, makes the smallest safe change, and asks before anything destructive or production-facing. |
| `handling-review-feedback` | Use when receiving review comments, advisor notes or suggestions on your work. Checks each point against the code before acting, fixes what is right, pushes back with reasons on what is not, and avoids changes nobody needs. |
| `planning-work` | Use when a task is too big to do in one go or touches several parts of the system, before writing code. Turns a goal into a written plan of small, checkable steps with exact files, interfaces and how each step is verified. |
| `reviewing-changes` | Use when asked to review code or before calling a change finished. Reviews the diff in its full context and reports only real, fixable defects introduced by the change, each with priority, location and evidence, ending with a verdict. |
| `reviewing-security` | Use when code handles input from outside, authentication, permissions, secrets, files, shells, queries or network calls, or when asked for a security review. Traces untrusted input to dangerous sinks and reports verified, located findings with severity and a fix. |
| `test-first` | Use when adding behavior or fixing a bug in code that has, or should have, automated tests. Writes the test first, watches it fail for the right reason, then writes the least code that makes it pass, one small slice at a time. |
| `verifying-before-done` | Use right before saying a task is done, fixed, passing or ready. Proves the claim by running the commands that show it, reading their output, and reporting what was checked and what was not. |
| `verifying-ui` | Use after changing anything visible in a web app, before calling it done. Opens the running app in a headless browser with Playwright, takes screenshots at phone, tablet and desktop widths in the important states, checks the console and fixes what is wrong. |
| `writing-docs` | Use when writing or updating documentation, READMEs, guides, API references, changelogs or the agent instructions in AGENTS.md and CLAUDE.md. Writes for the reader's task, keeps docs in step with the code, and keeps instructions for agents short. |

## Helpers

| Helper | Model | Tools | What it is for |
|---|---|---|---|
| `reviewer` | Opus | Read, Grep, Glob, Bash | Reviews a change for bugs before it is called done. Use it after implementing something and before reporting success; it reads the diff and the code around it and reports only real, fixable defects. |
| `scout` | Haiku | Read, Grep, Glob, WebSearch | Looks things up in the codebase quickly and without changing anything. Use it before a change to learn where something lives, how parts connect, or whether a pattern exists, so the main agent does not have to read everything itself. |
| `security-reviewer` | Same as the main agent | Read, Grep, Glob | Looks for security holes in a given part of the repository, read-only. Use it for code that handles input from outside, authentication, secrets, files, shells or the network. |
| `test-runner` | Haiku | Bash, Read, Grep, Glob | Runs the project's tests, build or linters and reports only what failed, with the relevant output. Use it to check work without filling the main conversation with long logs. |
| `ui-checker` | Sonnet | Bash, Read, Glob, Grep | Looks at a running web app in a headless browser and reports what is visibly wrong. Use it after interface changes to get screenshots at phone, tablet and desktop widths and a list of layout, contrast, focus and console problems. |

## Standing instructions

- **Workers** are told how the Factory sandbox works: what survives sleep, no root rights, what to do when a network destination is refused, and that servers they start appear as previews.
- **Advisors** are told what a useful second opinion looks for, what it leaves alone, to check before speaking, and the meaning of the severities nit, concern and blocker.
