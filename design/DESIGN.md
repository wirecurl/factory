# Factory web UI: design spec

Working title "Factory": a self-hosted control plane that runs coding agents (Claude Code, Codex) in isolated sandboxes on your own Linux machines. This document is the source of truth for the web interface. Where the reference mocks in `reference/` and this document disagree, this document and `tokens.css` win. The mocks show the earlier look ("Calm": pills, large radii, an inset content panel) and are kept for content and wording only.

Design canvas (for humans): https://claude.ai/artifact/B1jT5TD9Dt3HdVc1vpcpYU

> **Being rebuilt.** The interface moves to direction E "Control plane", specified in `factory-ui-e/SPEC.md` with screenshots beside it. Built so far: the tokens (surfaces, round radii), the shell (both navigations, toolbar, status bar), the run page, the overview, the machines and the profiles. Where this document and that spec disagree, the spec wins. The other areas (runs list, repositories, skills, sandbox image, network, credentials, members, settings) still follow this document until they are rebuilt.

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
| Phone and tablet layout | Built, see 7a |

The mocks were checked for valid markup, not reviewed pixel by pixel in a browser. Expect small spacing issues in them; fix by following the rules, not by copying the glitch.

**Check at the sizes people use.** A browser window is often 1400 to 2500px wide and 1400px or more high. Every screen is looked at with real runs at 1434×1480 and 2436×1480 as well as on a laptop, never only in a 1240×780 mock: a layout that fills a small frame leaves a large window half empty.

## 2. Principles

1. **The first level answers three questions:** what should happen, does anything need me, is everything running. Nothing else is on Home.
2. **Nothing hides behind a click that fits beside it.** A figure comes with the few lines that explain it. Long lists and settings live on their own page; work that is done folds into one line that opens.
3. **Human language first, technical detail second.** Headline: "Run the database migration?" Second line, in mono: `pnpm prisma migrate deploy`. Tool calls read "Running the auth tests", the command sits beside it.
4. **Monochrome.** Ink on paper, no hue. Weight and shape carry meaning. What needs the user is drawn in full ink and medium weight. No colored edge, stripe or badge marks it.
5. **Few icons.** Icons mark actions and navigation. They are never decoration, and never sit in tinted circles.
6. **Round elements, flush layout.** Buttons, chips and inputs are pills, icon buttons have 10px corners, boxes 18px. The columns themselves touch the window edges and have no radius.
7. **Flush columns, no lines.** The two navigations and the content stand side by side, told apart by their surfaces, not by hairlines. Content is grouped in borderless boxes. Nothing is a box in a box: a column is not a card, and a card does not hold cards.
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

- Light mirrors dark: the content is the lightest ground (white), the second navigation a step greyer, the primary navigation greyer still; boxes, chips and selection are soft greys on the white. The selected entry of the second navigation is on `--secondary` in light (`--accent` in dark), a light step off its ground rather than a block. Never put the content on the darkest grey of the light theme.
- Surfaces, darkest to lightest in dark mode: `--sidebar` → `--background` (content panel) → `--card` → `--popover`.
- Text: `--foreground`, `--muted-foreground`.
- Lines are translucent hairlines: `--border`, stronger `--input`.
- `--signal`, `--signal-foreground`, `--signal-text` exist as their own tokens and currently equal the ink. They mark "this needs you". Keep using them for that, so a tint can be introduced later in one place. A tint would color the glyph and the text, never an edge of a card.
- Diffs are the only colored thing: `--diff-add`, `--diff-del` and their `-bg` variants.
- No tinted backgrounds, no colored status pills, no gradients.

### Radius

| Token | px | Use |
|---|---|---|
| `rounded-sm` | 10 | Icon buttons, menu items, nested content: code blocks, thumbnails |
| `rounded-md` | 12 | Tool-call rows in the conversation |
| `rounded-lg` | 16 | Popovers, menus, dialogs |
| `rounded-xl`, `rounded-box` | 18 | Boxes on the content ground, the composer, the docked request, the result box |
| `rounded-[14px]` | 14 | Entries of the second navigation |
| `rounded-full` | pill | Buttons, chips, inputs, selects, tabs, entries of the primary navigation, avatars, switches |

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

Mono (`mono`, 12.5px) is for what one would type or copy: commands, paths and file names, diffs, logs, commit hashes, keys, and fields that take code. Names are set in sans even when they are technical, such as machines, repositories, branches and images, and so are figures, with tabular numbers. A chip in a run's header is never mono.

### Sizes

Buttons 32px high (36px for the primary action of a card or composer, 28px inside a line such as the branch line). List rows 46px, table rows 40px, sidebar rows 30px, the steps of a turn 28px. Sidebar 256px wide.

Widths are each person's to drag and are kept per person in the browser:

- Sidebar: 256px by default, dragged between 200 and 400px.
- Workspace in the run view: shown or hidden, and taking the whole width or not, as the person last chose, for every run and the next visit (kept in the browser with the layout). It shows the work tree even before anything changed. Width: the conversation keeps a pane of 900px and the workspace takes the rest, at least 46%, dragged from 360px up to what leaves the conversation 400px. Hidden (⌘\) it takes no room; shown, it slides in from the right and takes its width from the conversation. It never floats over the conversation.
- Content has a maximum width and is centered, but the area that scrolls always spans the whole space: the conversation everything left of the workspace, pages the whole content area. Scroll bars sit at the edge, never in the middle.
- Nobody chooses a content width. The conversation stops at 820px, Home at 780px, pages at 860px, tables at 1280px.

### Motion

Short and calm, defined in `tokens.css`: `--duration-quick` (150ms) for hover and press, `--duration-base` (220ms) for entering, expanding and sliding, one easing that settles without bounce. New items enter from 6px below (`animate-enter`), the docked request rises (`animate-rise`), a state that just changed pops (`animate-pop`), pages fade in (`animate-fade`). Expanding content grows in height; the selected segment of a segmented control slides; meters fill. Buttons give a little when pressed. Everything is off with `prefers-reduced-motion`.

### Elevation

`shadow-card` for cards (barely visible), `shadow-float` for things that sit above the page: the Home composer, popovers, the docked request. Popovers, menus, selects, dialogs and toasts have no border; the shadow sets them off (in light with a faint 1px edge of its own). In dark the popover has the tone of the controls, so on it buttons, selects, inputs, hover and selection move one step lighter.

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

## 7a. Phones and tablets

Below 768px (Tailwind `md`) the interface is laid out as a phone app, in `phone-shell.tsx`. There is room for one column, so the navigations give way:

- **Tabs** at the bottom, on `--sidebar`: Overview, Runs, Machines, Profiles, More. The open tab is semibold with a pill behind its icon. Runs carries a small dot while a run needs the user, never a count badge. A tab returns to the page that was last open in it; tapped while open, to its own page. The tabs make way for the keyboard and for a run, whose composer holds the bottom.
- **Bar** at the top: back (to the object's list, or to More), the page's name, search, and New run. A page keeps its title large (28px) at its top; the bar shows the name only once that title has scrolled away, and then steps to `--nav2`. A run has no large title: the bar names it with its state glyph.
- **Scrolling**: every page but a run scrolls as the document, not inside a column, so the browser can tuck its own address and tool bars away while one reads. The bar stays at the top and the tabs at the bottom (both `sticky`); a SaveBar floats just above the tabs. Each page keeps where it was scrolled to: back and another tab return there, a page one goes deeper to starts at its top. A run keeps the screen's height and scrolls inside, held to its newest message above the composer, so the composer does not move with the browser's bars.
- **More** lists the account, every settings page that has no tab, the documentation, appearance, sign out, the connection and the version. `/settings` leads there on a phone.
- **Runs** is the second navigation's run list as a page, without a cut: every run is listed.
- **Run**: the facts under the title are one row that scrolls sideways, edge to edge. The result opens over the conversation as a page of its own, with a back button; the back gesture closes it. The same overlay is used wherever the run's body is narrower than the result's minimum plus 400px.
- **Dialogs** rise from the bottom as sheets; search hangs from the top, clear of the keyboard. Toasts come from the top.
- **Motion**: a page deeper in the same tab slides in from the right, one higher from the left; another tab fades in. Installed to the home screen, a swipe from the left edge goes back.
- **Touch**: the page never bounces or zooms; fields are 16px on touch screens so the phone does not zoom into them; rows give way when pressed (`active:`), since there is no hover. Safe areas (`pt-safe`, `pb-safe`) keep the bars clear of the notch and the home indicator.
- The app can be installed (`web/public/manifest.webmanifest`, standalone, icons from the dark tile).

Between 768 and 1023px the primary navigation is always a rail.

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

Header, two lines. First the title with the state as a pill beside it (ink while it needs the user). The sentence of what the run is doing ("Waiting 12 min for your permission", "Ready, no files changed · asleep, wakes with your next message") is the pill's tooltip, opened by a tap on a phone, not a line of its own. Second, the facts as chips: the repository and branch (link), the owner, what the run was started from, and "N linked" (link icon) when it is linked with issues or other runs: its popover lists issues and pull requests, then runs, one line each with an icon, the number or title, and a muted line of how it is linked and its state; an issue opens on GitHub, a run in place. On the right only what is acted on: the pull request as an outlined button, and the sandbox ("fab-02 · sleeps in 25:48") as a ghost button. It opens a popover with machine, isolation level, profile, credential, model use, start time, the idle countdown, and the actions Sleep now, Wake, Delete run.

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

**Links in the conversation**: what the agent and the user write links what the run knows, and only that: a file of the tree or the changes (its path, or a name or tail only one file has; with `:21-24` its lines), a commit of the branch and `#482` on GitHub, and an address of a port something listens on. A file or lines open in the code view, picked; a port opens the preview. Code blocks stay as they are. Steps lead to their files the same way. The user's notes on code show in their message as their place, a link, and the lines in a small block.

**Composer**: `rounded-xl` box with `shadow-float` at the bottom of the conversation, however short the conversation is. In light it is a `--card`; in dark a card barely stands off the ground, so it takes `--secondary`, the surface of inputs, and its Stop button and picker pill `--accent`. Its text is the conversation's size (`text-md`, 15px). Placeholder "Steer Claude while it works" while a turn runs, "Message Claude" when idle. One row below: add images, one combined picker for model, effort and mode, and the credential when the user has more than one to choose from ("Opus · High effort · Asks first · Claude Max"; switching is always by hand, for example to go on with a second subscription once the first is at its limit; a value left at its default that says nothing, such as "Default effort", is left out), a `/` hint for commands (typing `/` opens a list above the composer, the agent's commands and then the skills of the run's profile, which Claude Code takes as commands too, marked "Skill"; while there are none, one muted line says so: name and argument hint in mono, the description in one muted line below, the chosen one in full; a footer with the keys and the count), `@` at the start of a word to name something of the run (a list like the commands' one, each row with its kind's icon, its name and a muted detail; with nothing typed it stands in parts: changed files, the conversation's turns from the latest, issues and pull requests of the run's repository (searched on GitHub as one types), other runs (the same repository's first), commits, the preview's ports, the other files; `@name:21-24` adds lines to a file; what is chosen stands in the text as a pill like the notes' (its kind's icon, its name, lines muted, a ×; the address it stands for as its tooltip): the field is editable HTML with the pills as elements that cannot be edited, so the caret steps over a pill and Backspace removes it whole; pasted text comes in plain, pasted pictures are attached; sent, each pill becomes what the agent reads and the conversation links: a path, `turn 3 ("the start of its answer")`, `#482 (its title)`, `[the run's title](/runs/…)` with its repository, branch and pull request, which the conversation mutes, a short hash, `localhost:5173`), and on the right how full the agent's context is ("31% context" with a small ring, always), a soft round Stop button (only while running) and the round ink send button. Permission modes get human labels in the picker: default = "Asks first", plan = "Plans only", bypassPermissions = "Never asks".

**Workspace** (right, a column with a hairline on its left, not a card):

- Tabs: Code (with the number of changed files) and Preview (with the number of ports). On the right of the tabs the button that gives the workspace the run's whole width (⇧⌘\, or a double-click on its edge): the conversation steps aside with its composer and requests, which stay mounted so a message being written is kept; the state pill at the title still says when the run needs the user. The choice is kept like the workspace's width; following a link into the conversation ends it.
- One toggle shows and hides the workspace (⌘\): an icon at the right end of the row of facts under the run's title, always on the right, whether the facts wrap or scroll. There is no other button for it, neither beside the title nor in the workspace; only where the workspace covers the conversation does it have a back arrow of its own.
- Files kept open show as a second row of small tabs, only while there are any.
- With a repository, the **branch line** is always there under the tabs: the branch, its base, where it stands ("1 uncommitted file · 2 commits ahead · not pushed yet"), then "Push" and "Open pull request" (or the pull request's number once it is open). Clicking the line opens the branch's own view: uncommitted files with a commit form, the commits, and what was kept when the work state went.
- Code: what the run did, in one setup: a tree, and beside it one file. The tree stands beside the file from 720px of width, dragged from 180 to 480px (at most half the box; double-click or Home resets it); narrower, it opens from a tree button at the start of the file's head, in a popover that closes on a pick.
  - One tree, one look, whatever it holds: a folder is a chevron and its name, muted; a file its name, what the run did ("new", "renamed", "generated"; a deleted file struck through) and its counts. No folder or file icons. A folder holding only one folder is one row; generated files come last. Above it, level with the file's head, a small switch **Changed 12 | All**: the changed files, on while there are any, or every file of the work tree with the changed ones in place. Of the changed files every folder starts open; of every file the folders that hold changes do, and a closed one shows a dot. After the tree a quiet line adds up the changes ("+65 −38 in 12 files · 3 viewed"). A click shows a file, a double-click keeps it in a tab.
  - The file's head is one row that stays in place: the path (folder muted, cut from the left), for a changed file a "Viewed" checkbox, the steps to the changed files before and after it ("3/12" between two arrows), the switch **File | Changes**, always there (a file the run did not change says so), an info button with status, changes, size, lines and kind and a button that copies the path, and the pin that keeps the file open in a tab. A changed file opens on its changes. A mark as viewed holds until the agent changes the file again.
  - The diff is flush, without a box of its own, with the line numbers of both sides; a new file is not tinted line by line. Code and diffs wrap instead of scrolling sideways. Until a file is chosen the first changed one is shown, or the readme.
- Lines: the file and its diff are drawn line by line, with the syntax colours of the file (removed lines plain). Lines are picked as text is: select them with the mouse (the selection is grey, not the browser's blue), or click a line number, shift and a click for more. A small bar floats under the end of the selection, on the page: **Comment** and **Add to message**. Comment turns the bar into a card to write in (⌘↵ keeps it); nothing in the code moves. A note, with or without words, underlines its lines from their first character on (not under the indent; darker while the note is open): under the pointer a popover under its last line shows it, a click that selects nothing keeps it open to edit, comment or remove; it says when the file changed since, and gives the file a count in the tree and its head. Notes wait inside the composer, above the text, as pills (icon, file name, `:lines` muted; × removes; a click leads back to the lines; under the pointer a card shows the comment and the lines) and go with the next message, which may then be sent without text: each as its path and lines, the lines in a code block, and the words. A link to lines opens the file with those lines selected and the bar under them.
- Imports name their files: the module of a relative or `@/` import is a link to the file it resolves to in the tree.
- The info of a file says in which turns the agent changed it, each leading to its place in the conversation.
- Preview: under "Nothing is listening yet" the logs show only once there is something to read; no second empty state.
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
| Segmented controls | `Segmented`: track on `--muted` with 8px corners, selected segment on `--background`, white (light), or `--accent` (dark) |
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
