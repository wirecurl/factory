# Factory web UI: design spec

Working title "Factory": a self-hosted control plane that runs coding agents (Claude Code, Codex) in isolated sandboxes on your own Linux machines. This document is the source of truth for the web interface. Where the reference mocks in `reference/` and this document disagree, this document and `tokens.css` win. The mocks show the earlier look ("Calm": pills, large radii, an inset content panel) and are kept for content and wording only.

Design canvas (for humans): https://claude.ai/artifact/B1jT5TD9Dt3HdVc1vpcpYU

> **Being rebuilt.** The interface moves to direction E "Control plane", specified in `factory-ui-e/SPEC.md` with screenshots beside it. Built so far: the surface colors in `tokens.css`, the primary navigation and the second navigation. Where this document and that spec disagree about what is already rebuilt (the shell in section 7, the color and line rules), the spec wins; the pages themselves still follow this document until they are rebuilt.

## 1. Status

| Area | State |
|---|---|
| Tokens, color and radius rules, type | Final, see `tokens.css` (rev. 6, "Plain") |
| Mark (logo) | Final shape, see `logo/` |
| State glyphs | Final, see `reference/state-glyphs.ts` |
| App shell (sidebar with every run) | Built, see 7 |
| Home | Built, see 8 |
| Runs (table) | Built, see 8 |
| Run view | Built, see 8 |
| Settings | Built from the rules in 11, with a navigation column of their own |
| Interface icons | Phosphor, weights `bold` and `fill` (see 6) |
| Phone layout | Not designed. Screens are desktop-first; below 1024px the workspace of a run stacks under the conversation. |

The mocks were checked for valid markup, not reviewed pixel by pixel in a browser. Expect small spacing issues in them; fix by following the rules, not by copying the glitch.

**Check at the sizes people use.** A browser window is often 1400 to 2500px wide and 1400px or more high. Every screen is looked at with real runs at 1434×1480 and 2436×1480 as well as on a laptop, never only in a 1240×780 mock: a layout that fills a small frame leaves a large window half empty.

## 2. Principles

1. **The first level answers three questions:** what should happen, does anything need me, is everything running. Nothing else is on Home.
2. **Nothing hides behind a click that fits beside it.** A figure comes with the few lines that explain it. Long lists and settings live on their own page; work that is done folds into one line that opens.
3. **Human language first, technical detail second.** Headline: "Run the database migration?" Second line, in mono: `pnpm prisma migrate deploy`. Tool calls read "Running the auth tests", the command sits beside it.
4. **Monochrome.** Ink on paper, no hue. Weight and shape carry meaning. What needs the user is drawn in full ink and medium weight. No colored edge, stripe or badge marks it.
5. **Few icons.** Icons mark actions and navigation. They are never decoration, and never sit in tinted circles.
6. **Small, even radii.** What you click has 8px corners, what holds content 10 to 12px. Pills are for avatars, switches and small labels, not for buttons and rows.
7. **Flush columns.** The sidebar, the content and a run's workspace stand side by side, parted by hairlines. Nothing is a box in a box: a column is not a card, and a card does not hold cards.
8. **Every run is one click away.** The sidebar lists runs, not pages. A run that just finished stays where it was.

## 3. Stack

React SPA, Tailwind v4, shadcn/ui, Vercel AI Elements for conversation parts.

- Fonts: **Fira Sans** (400, 500, 600) for everything, **Fira Code** (400, 500) for code, commands, branch names and file paths only.
- Theme: dark is the default (`class="dark"` on `<html>`), light is `:root`.
- Layout: flush columns. The sidebar sits on `--sidebar`, the content on `--background` beside it with a hairline between; a run's workspace is a third column. No gaps, no rounded panel.
- CSS entry:

```css
@import "tailwindcss";
@import "./tokens.css";
@custom-variant dark (&:is(.dark *));
```

## 4. Tokens

All values are in `tokens.css` as shadcn CSS variables, mapped for Tailwind v4 in `@theme inline`.

### Color

- Surfaces, darkest to lightest in dark mode: `--sidebar` → `--background` (content panel) → `--card` → `--popover`.
- Text: `--foreground`, `--muted-foreground`.
- Lines are translucent hairlines: `--border`, stronger `--input`.
- `--signal`, `--signal-foreground`, `--signal-text` exist as their own tokens and currently equal the ink. They mark "this needs you". Keep using them for that, so a tint can be introduced later in one place. A tint would color the glyph and the text, never an edge of a card.
- Diffs are the only colored thing: `--diff-add`, `--diff-del` and their `-bg` variants.
- No tinted backgrounds, no colored status pills, no gradients.

### Radius

| Token | px | Use |
|---|---|---|
| `rounded-sm` | 6 | Nested content: code blocks, image thumbnails, tags |
| `rounded-md` | 8 | Everything clickable: buttons, sidebar rows, inputs, menu items, segmented controls |
| `rounded-lg` | 10 | Cards, popovers, the message of a person |
| `rounded-xl` | 12 | Composers, the docked request, dialogs |
| `rounded-full` | pill | Avatars, switches, radio buttons, small outlined labels (`Chip`), and the round send and stop buttons of a composer |

No other radii. Columns have none: the sidebar, the content and the workspace are square.

### Type

| Token | px / line | Use |
|---|---|---|
| `text-2xl` | 32 / 38, 600 | Home headline, key figures |
| `text-xl` | 22 / 28, 600 | Page titles |
| `text-lg` | 17 / 24 | Prompt text, card headlines (600) |
| `text-md` | 15 / 24 | Conversation text |
| `text-base` | 14 / 20 | Interface default |
| `text-sm` | 13 / 18 | Secondary lines, section labels (500, muted) |
| `text-xs` | 12 / 16 | Timestamps, meta |

Section labels are sentence case, 13px medium, muted. No uppercase eyebrows. Use tabular numbers for anything that counts or ticks.

### Sizes

Buttons 32px high (36px for the primary action of a card or composer, 28px inside a line such as the branch line). List rows 46px, table rows 40px, sidebar rows 30px, the steps of a turn 28px. Sidebar 256px wide.

Widths are each person's to drag and are kept per person in the browser:

- Sidebar: 256px by default, dragged between 200 and 400px.
- Workspace in the run view: shown when there is something in it (changes, a live preview, an open file, a repository). A run that only talks keeps the whole width, with its column in the middle; the button in the header still opens the workspace. Hiding it by hand hides it for every run until it is shown again. Width: the conversation keeps a pane of 900px and the workspace takes the rest, at least 46%, dragged from 360px up to what leaves the conversation 400px. Hidden (⌘\) it takes no room; shown, it slides in from the right and takes its width from the conversation. It never floats over the conversation.
- Content has a maximum width and is centered, but the area that scrolls always spans the whole space: the conversation everything left of the workspace, pages the whole content area. Scroll bars sit at the edge, never in the middle.
- Nobody chooses a content width. The conversation stops at 820px, Home at 780px, pages at 860px, tables at 1280px.

### Motion

Short and calm, defined in `tokens.css`: `--duration-quick` (150ms) for hover and press, `--duration-base` (220ms) for entering, expanding and sliding, one easing that settles without bounce. New items enter from 6px below (`animate-enter`), the docked request rises (`animate-rise`), a state that just changed pops (`animate-pop`), pages fade in (`animate-fade`). Expanding content grows in height; the selected segment of a segmented control slides; meters fill. Buttons give a little when pressed. Everything is off with `prefers-reduced-motion`.

### Elevation

`shadow-card` for cards (barely visible), `shadow-float` for things that sit above the page: the Home composer, popovers, the docked request.

## 5. Run states

Nine states. The first level groups them into four buckets and only ever names the bucket.

| Bucket | State | Glyph | Color |
|---|---|---|---|
| Needs you | waiting | Solid rounded square with a cut-out exclamation mark. The only solid glyph. | `--state-waiting` |
| Working | running | Frame with a block inside, pulsing | `--state-running` |
| Working | starting | Two opposite frame corners, pulsing | `--state-starting` |
| Working | queued | Dashed frame | `--state-queued` |
| Resting | idle | Frame with a flat bar resting at the bottom | `--state-idle` |
| Resting | sleeping | Block only, no frame (the sandbox is gone, the work is kept) | `--state-sleeping` |
| Ended | failed | Frame with a cross | `--state-failed` |
| Ended | interrupted | Frame with pause bars | `--state-interrupted` |
| Ended | expired | Frame with a slash | `--state-expired` |

The frame is the sandbox, the block is the work. Path data and a small React component are in `reference/state-glyphs.ts`. Glyphs are 14px in the sidebar, in tables and in lists, 12px inside a line of text such as the header of a run.

Counts for "Needs you" are a plain figure in full ink beside the label ("Needs you 2"), not a badge.

Advisor severity is told by weight, not hue: **nit** faint outline pill, **concern** outline pill with full-ink text, **blocker** ink-filled pill.

Usage and load meters are grey (`--muted-foreground`) and turn full ink from 90%.

## 6. Icons and mark

- Interface icons: 2px strokes with round caps, filled where the shape allows (Home, Stop, Folder). 16px. The mocks contain hand-drawn placeholders. Use a set with bold and filled weights, for example Phosphor (`@phosphor-icons/react`, weights `bold` and `fill`), not the shadcn default Lucide at its thin default.
- Never put an icon in a tinted circle. No sparkles, no robots.
- Mark: one line draws a box and loops once at the corner. `logo/mark.svg` uses `currentColor`. Inside the app the mark stands alone, without a tile. `logo/app-icon-dark.svg` and `logo/app-icon-light.svg` are for app icon and favicon only. Favicon while a run needs the user: the inverted tile.
- The mark files are exported as dense polygons, fine on screen. Redraw as curves before print or very large use.
- No wordmark in the app. "Factory" is a working title.

## 7. App shell

Three flush columns at most: the sidebar, the content, and in the run view the workspace.

Sidebar, top to bottom:

1. One row: the mark (links Home) and search with `⌘K`.
2. "New run": a row-shaped button that opens Home and focuses its composer. Outlined while Home is open.
3. The runs. A row is the state glyph, the title, the pull request number as a small outlined label, and a short age ("2m", "3h", "1d"). What needs the user is full ink and medium weight, what works is full ink, the rest is muted. Two choices above the list, kept per person:
   - **Mine / Everyone**, shown once someone else has runs.
   - **By status** (default): "Needs you" with its count, "Working", then the resting and ended runs by when they last moved: "Today", "Yesterday", "Last 7 days", "Older". The list scrolls and shows up to forty of them, then "and N more", which leads to Runs. The sidebar is as tall as the window; it must not stop after eight rows and leave the rest of its height empty. **By repository**: one group per repository, the one touched last first, what needs the user on top of each, four resting runs at most.
   Then "All runs" with the total, which opens Runs.
4. Pinned to the bottom, one line each: the machines ("3 machines · 11 sandboxes", in full ink when one needs a look), the 5-hour window and the week of the subscription with a small meter. Then the person signed in, the settings and the version.

Home, Runs and Settings are not a navigation list: the mark and "New run" lead Home, "All runs" to Runs, the gear to the settings.

## 8. Screens

### Home

A 780px column, centered.

1. Headline "What should we work on?"
2. The new-run composer: a `rounded-xl` card with `shadow-float`. Prompt at 17px. Below it one row: add images, the profile ("Claude Code · Opus · with Reviewer"), the repository, and a round ink-filled send button on the right. Base branch, advisor and host are in the menus behind the profile and the repository.
3. One muted line under it: "Every run works in its own sandbox on your machines."
4. "Needs you" with its count, then one card per blocked run: muted line with glyph, run title and age; a headline in plain words; the command or a one-line explanation; the answer buttons. Primary answer is ink-filled, alternatives are soft, the refusal is a ghost button. Questions list their options as soft buttons plus "Reply". The card has the same border as every card: no colored or thicker edge.
5. "Right now": three panels, each a figure with its unit that links to the page behind it, and the lines that explain it, without a click:
   - Working: the number of agents, and up to four of the runs with glyph, title and age. When nobody works, "Last worked on" and the three latest runs, muted, so the panel leads somewhere instead of saying only "0".
   - Machines: the number online, and per host its name and a meter of its load (the higher of CPU and memory; the tooltip has all three and the sandboxes).
   - Usage: percent of the 5-hour window with a meter, the reset time, and the week in percent.

No run table, no host table and no per-credential limits here.

The column sits in the middle of the window's height, a little above it, at any size; when it is longer than the window it starts at the top.

### Runs

Page title and search. A segmented filter by bucket (All, Needs you, Working, Resting, Ended, each with a count), and menus for the owner and the repository once there is more than one. Then one table, 40px rows, what needs the user first: checkbox, state (glyph and name), run (title, then in muted text what is happening), repository, pull request, owner, machine, updated. Below 1024px only state, run and updated stay. A column that would be blank in every row is left out (repository and pull request on a server without repositories, machine with a single host), and a resting run gets no second text: "Sleeping" already says it.

Runs are chosen with their checkboxes. While some are chosen, the head of the table shows "2 chosen", "Put to sleep" and "Delete work" in place of the column names, so nothing moves. Deleting is confirmed in a dialog.

### Run view

Header, two lines. First the title. Second, in 12px muted text: the state with its glyph and age ("Waiting for you · 2 min", full ink while it needs the user or failed), the repository and branch (link), the owner, and what the run was started from. On the right only what is acted on: the pull request as an outlined button, and the sandbox ("fab-02 · sleeps in 25:48") as a ghost button. It opens a popover with machine, isolation level, profile, credential, model use, start time, the idle countdown, and the actions Sleep now, Wake, Delete run.

Body, two columns:

**Conversation** (max 820px, centered in its column). Everything starts at the same left edge:

| Element | Treatment |
|---|---|
| User message | A card across the column. First line: avatar, name, time. Then the text at 15/24. Attached images as 96×64 thumbnails above the text. The advisor's message to the agent is the same card in muted text. |
| Agent text | Plain prose, 15/24, no bubble. Code blocks on `--code`, radius 6, with a file label and Copy. |
| Steps | What the agent does between two things it says (tool calls, thoughts, answered requests) is one muted line: "Worked for 3m 40s · read 6 files · edited 2 files · ran 2 commands". It opens to 28px rows on a hairline at the left: status icon (check muted, spinner, cross for failed), human label, the file or command in mono, result meta on the right (`+9 −1`, "14s"), chevron. While the agent is at it the steps are open and the line reads "Working · 1m 12s"; when it is done they fold. A single step is shown as its row, without a summary. Expanding a row shows the command, the diff or the output; long output is cut with "Show all", never a box that scrolls inside the conversation. |
| Plan | Card. Header: "Plan", "2 of 5", a small meter. Rows 32px: done = filled circle with check, muted text; current = spinner, medium weight; open = empty circle. No strikethrough. Updates live. |
| Advisor | Card with the notes by severity. Nothing to add is one line. |
| Sandbox lifecycle, turn end | One 12px muted line at the left edge that runs out in a hairline: "Sandbox started · 09:02", "Done in 6m 12s · 48.2k tokens · 31% context · $0.84". A failed turn uses full ink and the failed glyph. |
| Housekeeping | Sleeping, waking and restarted servers are routine. Two or more such lines in a row fold into one that opens: "Slept and woke up 6 times · asleep again · 11:21 – 20:30". A warning inside (a server that ended with an error) is named in ink. A run left alone for a day must not end in a screen of lifecycle lines. |
| Cut-off steps | A tool call that never reported an end when its turn or sandbox stopped shows a muted dash and "did not finish". It is never left spinning. |
| Permission request or question | **Docked directly above the composer**, never left behind in the stream. `rounded-xl` card with `shadow-float` and an `--input` border on all sides alike. First line: solid glyph, "Waiting for your OK", age. Then the headline in plain words, one muted line of explanation, the command on `--code`. Actions: "Allow once" (ink, with `↵`), "Always allow …" (soft), "Deny" (ghost, right). Once answered it is one row among the steps ("Allowed once · Mira · 10:21"). |

**Composer**: `rounded-xl` card. Placeholder "Steer Claude while it works" while a turn runs, "Message Claude" when idle. One row below: add images, one combined picker for model, effort and mode ("Opus · High effort · Asks first"; a value left at its default that says nothing, such as "Default effort", is left out), a `/` hint for commands (typing `/` opens a list above the composer: name and argument hint in mono, the description in one muted line below, the chosen one in full; a footer with the keys and the count), and on the right how full the agent's context is ("31% context" with a small ring, always), a soft round Stop button (only while running) and the round ink send button. Permission modes get human labels in the picker: default = "Asks first", plan = "Plans only", bypassPermissions = "Never asks".

**Workspace** (right, a column with a hairline on its left, not a card):

- Tabs as words with a line under the open one: Changes (with the number of files), Files, Preview (with the number of ports). On the right the total `+131 −22` and the button that hides the workspace.
- Files kept open show as a second row of small tabs, only while there are any.
- With a repository, the **branch line** is always there under the tabs: the branch, its base, where it stands ("1 uncommitted file · 2 commits ahead · not pushed yet"), then "Push" and "Open pull request" (or the pull request's number once it is open). Clicking the line opens the branch's own view: uncommitted files with a commit form, the commits, and what was kept when the work state went.
- Changes: one section per file. Its head stays at the top while its diff scrolls: chevron, folder (muted) and name in mono, "new", "deleted" or "renamed" as a small label, the counts, a "Viewed" checkbox, and open-in-a-tab. Sections fold. Lock files and generated code start folded and say "generated"; what is marked as viewed folds, and shows again once the agent changes it further. The diff is flush, without a box of its own. A new file is not tinted line by line: it is all additions.
- Files: tree on the left, read-only viewer on the right.
- Preview: ports as neutral tags (the selected one ink-filled), an address field with reload, Desktop or Phone switch and open-in-tab, then the iframe.

### Settings

A navigation column (212px) beside the pages, in five groups: **Agents** (Agent profiles, Skills and helpers, Credentials), **Code** (Git and GitHub, Network, Sandbox image), **Machines** (Hosts, Lifetime defaults, Cleanup), **Server** (Domains and HTTPS, Integrations, Server), **People** (People and access, Your account). The documentation is linked at its foot. A link is named like its page. Pages sit at the start of their area, 860px wide at most. Only pages beneath a page, such as one host or one profile, have a link back. The page's column sits in the middle of the area beside the navigation, as on every other page.

## 9. Component mapping

| Design element | Build with |
|---|---|
| Buttons | shadcn `Button`, restyled: `rounded-md`. Variants: default (ink), secondary (soft, `--secondary`), ghost (muted text), outline for destructive actions with ink text. No colored destructive button; confirm in an `AlertDialog`. |
| Counts | A plain figure beside the label (`Count`) |
| Small labels and severity | `Chip` (outlined, pill) or shadcn `Badge` |
| Cards, panels | A bordered box on `--card`, `rounded-lg` |
| List rows | A plain flex row (`Row`), 46px, hairline between rows |
| Tables | A grid shared by the head and every row, 40px rows |
| Segmented controls | `Segmented`: track on `--muted` with 8px corners, selected segment on `--card` (light) or `--accent` (dark) |
| Views of a column | Words with a line under the open one (the workspace's tabs) |
| Sandbox popover, pickers | shadcn `Popover`, `DropdownMenu`, `Command` for search |
| Shell | Flex columns with hairlines; `ResizeHandle` on the lines that can be dragged |
| Conversation container, messages, markdown | AI Elements `Conversation`, `Message` |
| Thinking | AI Elements `Reasoning` |
| Tool calls | `Steps`: one line per group that opens to rows |
| Permission request | AI Elements `Confirmation`, moved into the dock above the composer |
| Plan | AI Elements `Plan` |
| Composer | AI Elements `PromptInput` with attachments and the model picker |
| File tree, code blocks | AI Elements `FileTree`, `CodeBlock` |
| Preview | AI Elements `WebPreview` if available, else a plain iframe |

AI Elements component and export names change between releases. Check the installed version before wiring (`npx ai-elements@latest`). Restyle every one of them with the tokens here; their defaults are not this design.

## 10. Copy

- Sentence case everywhere. No uppercase labels.
- Buckets on the first level: "Needs you", "Working", "Resting", "Ended".
- Say what is happening, not which tool runs: "Editing the Stripe webhook handler", "Starting the sandbox", "Next in line on fab-01".
- Requests are questions the user can answer: "Run the database migration?"
- Durations in words on the first level ("4 min ago", "18 min"), exact timers only where they tick (the sleep countdown).
- No exclamation marks, no emoji.

## 11. Building the missing settings pages

Follow the same structure for every settings page: page title with one muted sentence, one primary action as an ink button on the right, then list cards with 46px rows instead of dense tables. Each row: name and one secondary line on the left, at most three facts on the right, actions in a row menu. Flows such as "Add host" and "Connect credential" open as a `Dialog` or an inline card with `shadow-float`, one step visible at a time.

Content requirements, from the original brief:

- **Hosts**: list and detail, CPU, memory, disk, isolation level (runc, gVisor, Kata), sandbox count; "Add host" shows a one-time join command with an expiry countdown; revoke.
- **Cleanup**: a cleanup dry run that lists what would be removed and why, then the cleanup itself. State, owner, host and age of every run, and putting several to sleep or deleting their work, are on Runs.
- **Environments**: images per repository, a build button, a live build log.
- **Agent profiles**: per role (worker, advisor) agent, model, effort, permission mode, credential; for the advisor also cadence and strictness.
- **Credentials**: connect a subscription token or API key; show only metadata (connected since, valid until, last used), never the secret; disconnect.
- **API clients**: API keys, webhook targets.
- **Lifetime defaults**: idle timeout, max lifetime, max turn runtime, retention.

## 12. Suggested build order

1. `tokens.css`, fonts, dark default, the shell of flush columns.
2. Restyle the shadcn primitives (Button, Badge, Card, Tabs, Popover, Input) to the radius and color rules. Build `StateGlyph` and `Mark`.
3. Sidebar.
4. Home with static data, then the three panels.
5. Run view: conversation parts one by one, then the dock, composer and workspace.
6. Runs.
7. Settings pages from section 11.
8. Light mode pass and keyboard pass (focus rings use `--ring`).

## 13. Files

```
design/
  DESIGN.md                 this file
  tokens.css                shadcn theme variables, Tailwind v4 mapping
  logo/                     mark.svg, app-icon-dark.svg, app-icon-light.svg
  reference/
    state-glyphs.ts         path data and a React component for the nine states
    mock-helpers.css        the helper classes the mocks use (.btn, .card, .nav, …)
    home.mock.html          Home, in the earlier look
    runs.mock.html          Runs
    run.mock.html           Run view, all three workspace tabs
    sidebar.mock.html       Sidebar
    foundations.mock.html   Color, states, mark, icons, radii, type
```

The `.mock.html` files are sources from the design canvas, not runnable pages. Read them for structure, spacing and inline styles. `{{name}}` is a template binding to the values returned by `renderVals()` in the script block at the bottom of each file; `<sc-for>` repeats, `<sc-if>` branches, `<dc-import>` mounts another mock. Class names resolve in `mock-helpers.css`. Do not port the helper classes; rebuild with Tailwind utilities and shadcn components.
