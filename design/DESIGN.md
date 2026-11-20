# Factory web UI: design spec

Working title "Factory": a self-hosted control plane that runs coding agents (Claude Code, Codex) in isolated sandboxes on your own Linux machines. This document is the source of truth for the web interface. Where the reference mocks in `reference/` and this document disagree, this document and `tokens.css` win.

Design canvas (for humans): https://claude.ai/artifact/B1jT5TD9Dt3HdVc1vpcpYU

## 1. Status

| Area | State |
|---|---|
| Tokens, color and radius rules, type | Final, see `tokens.css` |
| Mark (logo) | Final shape, see `logo/` |
| State glyphs | Final, see `reference/state-glyphs.ts` |
| App shell (sidebar) | Designed |
| Home, Home with a tile opened | Designed |
| Runs (list) | Designed |
| Run view (waiting on a permission) | Designed |
| Settings: Hosts, Agent profiles, Credentials, Sandboxes and runs, Environments, API clients, Lifetime defaults | **Not designed in this style.** Build them from the rules below. The canvas has an archive page with an older, denser version of Hosts, Agent profiles and Credentials: use it for structure and content only, never for looks. |
| Interface icons | Placeholders drawn in the target style. Pick a real set (see 6). |
| Phone layout | Not designed. Screens are desktop-first; the sidebar only stacks. |

The mocks were checked for valid markup, not reviewed pixel by pixel in a browser. Expect small spacing issues in them; fix by following the rules, not by copying the glitch.

## 2. Principles

1. **The first level answers three questions:** what should happen, does anything need me, is everything running. Nothing else is on Home.
2. **Detail on demand.** Counts and one-line summaries first; lists and meters open on click or live on their own page.
3. **Human language first, technical detail second.** Headline: "Run the database migration?" Second line, in mono: `pnpm prisma migrate deploy`. Tool calls read "Running the auth tests", the command sits underneath.
4. **Monochrome.** Ink on paper, no hue. Weight and shape carry meaning. What needs the user is drawn in full ink.
5. **Few icons.** Icons mark actions and navigation. They are never decoration, and never sit in tinted circles.
6. **One radius rule.** What you click is a pill. What holds content is a rounded box.

## 3. Stack

React SPA, Tailwind v4, shadcn/ui, Vercel AI Elements for conversation parts.

- Fonts: **Fira Sans** (400, 500, 600) for everything, **Fira Code** (400, 500) for code, commands, branch names and file paths only.
- Theme: dark is the default (`class="dark"` on `<html>`), light is `:root`.
- Layout: shadcn `Sidebar` with `variant="inset"`. The sidebar sits on `--sidebar`, the content is a rounded panel on `--background` with an 8px gap around it.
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
- `--signal`, `--signal-foreground`, `--signal-text` exist as their own tokens and currently equal the ink. They mark "this needs you". Keep using them for that, so a tint can be introduced later in one place.
- Diffs are the only colored thing: `--diff-add`, `--diff-del` and their `-bg` variants.
- No tinted backgrounds, no colored status pills, no gradients.

### Radius

| Token | px | Use |
|---|---|---|
| `rounded-full` | pill | Everything clickable: buttons, sidebar rows, inputs, badges, segmented controls |
| `rounded-sm` | 12 | Nested content: code blocks, image thumbnails |
| `rounded-lg` | 20 | Cards, popovers, the workspace panel |
| `rounded-xl` | 24 | The content panel, composers, the docked request |

No other radii. Boxes get rounder the further out they sit.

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

Buttons 32px high (36px for the primary action of a card or composer). List rows 56px. Sidebar rows 34px. Sidebar 240px wide. Reading column 720px on Home, 660px in the conversation.

Widths are each person's to choose and are kept per person in the browser:

- Sidebar: 240px by default, dragged between 200 and 400px.
- Workspace in the run view: 46% by default, dragged from 360px up to what leaves the conversation 400px. Hidden (⌘\) it takes no room; shown, it slides in from the right and takes its width from the conversation. It never floats over the conversation.
- Content has a maximum width and is centered, but the area that scrolls always spans the whole space: the conversation everything left of the workspace, pages the whole panel. Scroll bars sit at the edge, never in the middle.
- Content width, one choice for the conversation, Home and list pages: **Wide** (default) is 960px, 960px and 1200px; **Full** uses the space, Home stops at 1280px; **Narrow** is the measure above (660px conversation, 720px Home, 860px pages).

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

The frame is the sandbox, the block is the work. Path data and a small React component are in `reference/state-glyphs.ts`. Glyphs are 16px in lists, 18px in list rows on Home and Runs, 12 to 14px inside pills.

Counts for "Needs you" use a small filled pill (`bg-signal text-signal-foreground`, 18px high).

Advisor severity is told by weight, not hue: **nit** faint outline pill, **concern** outline pill with full-ink text, **blocker** ink-filled pill.

Usage and load meters are grey (`--muted-foreground`) and turn full ink from 90%.

## 6. Icons and mark

- Interface icons: 2px strokes with round caps, filled where the shape allows (Home, Stop, Folder). 16px. The mocks contain hand-drawn placeholders. Use a set with bold and filled weights, for example Phosphor (`@phosphor-icons/react`, weights `bold` and `fill`), not the shadcn default Lucide at its thin default.
- Never put an icon in a tinted circle. No sparkles, no robots.
- Mark: one line draws a box and loops once at the corner. `logo/mark.svg` uses `currentColor`. Inside the app the mark stands alone, without a tile. `logo/app-icon-dark.svg` and `logo/app-icon-light.svg` are for app icon and favicon only. Favicon while a run needs the user: the inverted tile.
- The mark files are exported as dense polygons, fine on screen. Redraw as curves before print or very large use.
- No wordmark in the app. "Factory" is a working title.

## 7. App shell

Sidebar, top to bottom (`reference/sidebar.mock.html`):

1. One row: mark (links Home), a search pill with `⌘K`, a round ink-filled plus button for a new run. The plus is the only filled element in the sidebar.
2. Navigation: Home, Runs, Settings. Rows are pills; the active row has the `--sidebar-accent` fill.
3. "Needs you" with its count, then one row per waiting run (solid glyph, title).
4. "Working": up to three active runs (glyph, title), then "All runs" with the total.
5. Pinned to the bottom: usage as two small rings with one line each ("62% of 5 hours, resets in 1h 48m" and the weekly window), then the user row.

Sleeping and ended runs are not in the sidebar. They live on Runs.

## 8. Screens

### Home (`reference/home.mock.html`)

A 720px column, centered in the panel.

1. Headline "What should we work on?"
2. The new-run composer: a `rounded-xl` card with `shadow-float`. Prompt at 17px. Below it one row: add images (round), repository pill, agent profile pill, and a round ink-filled send button on the right. Base branch, image and host are not shown; they belong in a popover behind the profile pill.
3. One muted line under it: "Every run works in its own sandbox on your machines."
4. "Waiting for you" with a count, then one card per blocked run: muted line with glyph, run title and age; a headline in plain words; the command or a one-line explanation; the answer buttons. Primary answer is ink-filled, alternatives are soft, the refusal is a ghost button. Questions list their options as soft buttons plus "Reply".
5. "Right now": three tiles, each a button with the same anatomy: label, one figure with a unit, one supporting line.
   - Working: number of agents, live line of one run.
   - Machines: number online, "All healthy · 11 sandboxes".
   - Usage: percent of the 5-hour window, reset time and weekly percent.
6. Clicking a tile opens its detail card underneath and outlines the tile (1.5px ink). Only one is open at a time.
   - Working: list rows (glyph, title, live activity, age, owner avatar), last row links to Runs.
   - Machines: one row per host: name, sandbox count and isolation level in words, three meters (CPU, Memory, Disk).
   - Usage: one row per credential: name, kind, two meters (5 hours, this week) with reset times.

No run table, no host table and no per-credential limits on the first level.

### Runs (`reference/runs.mock.html`)

Page title, a search pill, a segmented filter (All, Needs you, Working, Resting, Ended, each with a count). Then one list card per bucket. Row: 18px glyph, title, one line saying what is happening in plain words, repository and agent (right-aligned, muted), the exact state name, age, owner avatar. "Waiting" is full ink and medium weight; working and failed are full ink; everything else is muted.

### Run view (`reference/run.mock.html`)

Header, one row: title, a neutral pill "Waiting for you" with the solid glyph, repository (muted). On the right a single soft button: "Sandbox on fab-02 · sleeps in 25:48". It opens a popover with machine, isolation level, branch, start time, the idle countdown, and the actions Sleep now, Wake, Delete run. Host, isolation badge, countdown and lifecycle actions are not spread across the header.

Body, two parts:

**Conversation** (max 660px, centered in its column), each element with its own treatment:

| Element | Treatment |
|---|---|
| User message | Right-aligned bubble on `--secondary`, radius 20 with a 6px tail corner. Attached images as 96×64 thumbnails above it. |
| Agent text | Plain prose, 15/24, no bubble. Code blocks on `--code`, radius 12, with a file label and Copy. |
| Thinking | One ghost line, "Thought for 8 seconds" with a chevron. Expands in place. |
| Plan | Card. Header: "Plan", "2 of 5", a small meter. Rows 32px: done = filled circle with check, muted text; current = spinner, medium weight; open = empty circle. No strikethrough. Updates live. |
| Tool calls | Consecutive calls share one card as list rows. Row: status icon (check muted, spinner ink, cross for failed), human label, result meta on the right (file count, `+9 −1`, "4 of 7 · 14s"), chevron. A running or important call gets a second line with the command in mono. Expanding a row shows input and output on `--code`, or the diff inline. |
| Advisor | Card. "Second opinion", second line "Codex reviewed the last step", severity pill on the right. The hint as prose. Actions: "Send to Claude" (soft), "Dismiss" (ghost). Model and cost as 12px muted text on the right. |
| Sandbox lifecycle | One centered 12px muted line: "Sandbox started · 09:02", "Went to sleep 09:38 · woke up 10:14". No rules, no icons. |
| Turn completed or failed | Same centered line: "Done in 6m 12s · 48.2k tokens · 31% context · $0.84". A failed turn uses full ink and the failed glyph. |
| Permission request or question | **Docked directly above the composer**, never left behind in the stream. `rounded-xl` card with `shadow-float` and an `--input` border. First line: solid glyph, "Waiting for your OK", age. Then the headline in plain words, one muted line of explanation, the command on `--code`. Actions: "Allow once" (ink, with `↵`), "Always allow …" (soft), "Deny" (ghost, right). Once answered it collapses to a single tool-call row in the stream ("Allowed once · Mira · 10:21"). |

**Composer**: `rounded-xl` card. Placeholder "Steer Claude while it works" while a turn runs, "Message Claude" when idle. One row below: add images, one combined picker for model, effort and mode ("Opus · High effort · Asks first"), a `/` hint for commands, and on the right a soft round Stop button (only while running) and the round ink send button. Permission modes get human labels in the picker: default = "Asks first", plan = "Plans only", bypassPermissions = "Never asks".

**Workspace** (right, a `rounded-lg` card with 12px margin): a segmented control Changes, Files, Preview; total `+131 −22`; "Open pull request".
- Changes: file list as pill rows (name, folder, changed or new, counts), then one diff block per file with a one-line plain-words summary.
- Files: tree on the left, read-only viewer on the right.
- Preview: ports as neutral tags (the selected one ink-filled), a URL pill with reload, Desktop or Phone switch and open-in-tab, then the iframe.

## 9. Component mapping

| Design element | Build with |
|---|---|
| Buttons | shadcn `Button`, restyled: `rounded-full`. Variants: default (ink), secondary (soft, `--secondary`), ghost (muted text), outline for destructive actions with ink text. No colored destructive button; confirm in an `AlertDialog`. |
| Count and severity pills | shadcn `Badge`, `rounded-full` |
| Cards, tiles | shadcn `Card`, `rounded-lg`; tiles are a `button` wrapping card content |
| List rows | shadcn `Item` (or a plain flex row), 56px, hairline between rows |
| Segmented controls | shadcn `Tabs` or `ToggleGroup`, pill track on `--muted`, selected segment on `--card` (light) or `--accent` (dark) |
| Sandbox popover, pickers | shadcn `Popover`, `DropdownMenu`, `Command` for search |
| Shell | shadcn `Sidebar` `variant="inset"` |
| Conversation container, messages, markdown | AI Elements `Conversation`, `Message` |
| Thinking | AI Elements `Reasoning` |
| Tool calls | AI Elements `Tool`, grouped into one card |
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

Follow the same structure for every settings page: page title with one muted sentence, one primary action as an ink pill on the right, then list cards with 56px rows instead of dense tables. Each row: name and one secondary line on the left, at most three facts on the right, actions in a row menu. Flows such as "Add host" and "Connect credential" open as a `Dialog` or an inline card with `shadow-float`, one step visible at a time.

Content requirements, from the original brief:

- **Hosts**: list and detail, CPU, memory, disk, isolation level (runc, gVisor, Kata), sandbox count; "Add host" shows a one-time join command with an expiry countdown; revoke.
- **Sandboxes and runs**: state, owner, host, age, expiry; bulk stop and cleanup; a cleanup dry run that lists what would be removed and why.
- **Environments**: images per repository, a build button, a live build log.
- **Agent profiles**: per role (worker, advisor) agent, model, effort, permission mode, credential; for the advisor also cadence and strictness.
- **Credentials**: connect a subscription token or API key; show only metadata (connected since, valid until, last used), never the secret; disconnect.
- **API clients**: API keys, webhook targets.
- **Lifetime defaults**: idle timeout, max lifetime, max turn runtime, retention.

## 12. Suggested build order

1. `tokens.css`, fonts, dark default, the inset shell.
2. Restyle the shadcn primitives (Button, Badge, Card, Tabs, Popover, Input) to the radius and color rules. Build `StateGlyph` and `Mark`.
3. Sidebar.
4. Home with static data, then the tile details.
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
    home.mock.html          Home, including the three tile details
    runs.mock.html          Runs
    run.mock.html           Run view, all three workspace tabs
    sidebar.mock.html       Sidebar
    foundations.mock.html   Color, states, mark, icons, radii, type
```

The `.mock.html` files are sources from the design canvas, not runnable pages. Read them for structure, spacing and inline styles. `{{name}}` is a template binding to the values returned by `renderVals()` in the script block at the bottom of each file; `<sc-for>` repeats, `<sc-if>` branches, `<dc-import>` mounts another mock. Class names resolve in `mock-helpers.css`. Do not port the helper classes; rebuild with Tailwind utilities and shadcn components.
