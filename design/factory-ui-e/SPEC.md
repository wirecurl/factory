# Factory UI · direction E "Control plane"

Design handoff for the web UI of Factory, a self-hosted control plane for coding agents (Claude Code, Codex). UI language is English. Stack: React SPA, Tailwind v4, shadcn/ui, Vercel AI Elements for the conversation parts.

This folder is a design reference, not production code.

## What is in this folder

| Path | What it is |
|---|---|
| `screenshots/*.png` | Rendered screens at 1434×1480 and 2436×1480, dark theme, plus two light samples. Start here. |
| `preview/*.html` | The same screens as static, self-contained HTML (all four screens, both sizes, both data situations, dark and light). Open in a browser; read the markup for exact spacing and structure. |
| `tokens.css` | Colours for both themes, type sizes, radii, shell dimensions. |
| `icons.svg` | The icon set as an SVG sprite (`ic-<name>`). Hand-drawn placeholders; replace with the closest lucide-react icon. |
| `canvas-source/*.dc.html` | The design-canvas source of the four screens (template plus sample data in `renderVals()`). Only useful for looking up sample data. |

File names in `preview/` and `screenshots/`: `<screen>-<data>-<width>-<theme>`. `busy` is a server with 15 runs and 2 open requests. `quiet` is a server with 17 small runs, almost all asleep, without repository.

All numbers in the mockups (token totals, machine sizes, versions, names) are invented sample values.

## The idea

Factory is a platform with resources, not a chat window with settings. Runs, profiles, machines, network and credentials are equal entries in the navigation. There is no settings dump.

One rule drives the whole shell:

1. The **primary navigation** (left column) picks an area.
2. The **second navigation** (next column) lists the objects of that area with live data.
3. The **content** shows the selected object, or the area's overview.

## Shell

Left to right, full height:

| Region | Width | Surface | Content |
|---|---|---|---|
| Primary navigation | 200 px (216 px in wide windows), dragged up to 320 px; collapsed a 56 px rail | `--surface-nav` | Logo and instance name, four groups with icon and label, account row at the bottom with the button that collapses it. As a rail: logo, icons (name and count in a tooltip), the expand button and the avatar |
| Second navigation | 312 px (340 px wide), dragged from 240 to 560 px | `--surface-nav2` | Title, filter and sort icon buttons, "Live" line, grouped object list, optional fleet footer |
| Content | rest | `--surface-content` | Toolbar (52 px), page, status bar (28 px) |

Primary navigation groups:

- **Work:** Overview, Runs, Repositories
- **Agents:** Profiles, Skills
- **Infrastructure:** Machines, Sandbox image, Network
- **Organization:** Credentials, Members, Usage, Settings

What the second navigation shows:

| Area | Second navigation |
|---|---|
| Overview, Runs | Runs grouped by state. Active runs show what the agent is doing right now. Footer: machines with used slots and the queue. |
| Machines | "All machines" plus each machine with load; below: Queue, Placement and limits, Sandbox image |
| Profiles | The profiles with model and number of running runs; below: Skills, Default permissions, Default limits |
| Other areas | Same pattern: the objects of the area. Not drawn yet. |

Toolbar, left to right: toggle sidebars, back, forward, a hairline, breadcrumb, the open page's own actions followed by a hairline, then on the right search (opens the command palette, ⌘K), requests as a bell with a dot, "New run" as a filled round icon button with a compose icon. In a narrow toolbar back, forward and the steps before the page itself are left out, so the page keeps its name.

Breadcrumb: the area with its navigation icon, then the page or object (a run with its state glyph), divided by small chevrons. Sans 14 px; earlier steps muted with a quiet hover fill, the current one in ink and medium weight. Factory itself is no step.

Status bar: connection, machines and slots, subscription quota, queue, version. Sans 12 px with tabular figures.

## Visual rules

These come from explicit decisions; do not deviate without asking.

- **Monochrome.** No accent colour. Diff lines are the only tinted element.
- **No lines.** No borders between columns, under headers or between rows. Structure comes from the three surface steps and from boxes.
- **Boxes.** Content is grouped in borderless boxes (`--surface-box`, radius 18 px) on the content ground.
- **Surface order.** Content is darkest, second navigation one step lighter, primary navigation lightest. In the light theme the same order runs from grey to near-white.
- **Round elements, flush layout.** Buttons and chips are pills, boxes have large radii, but the columns touch the window edges. No floating rounded containers.
- **Padding of pills.** Text sits 14 px from a pill's edge (16 px in large pills, 12 px in small ones); an icon at either end sits 4 px closer, so the chevron of a picker or the icon of a chip does not look indented. A plain icon button beside pills is round as well.
- **Padding of menus, selects and lists in popovers.** The surface has 16 px corners and 6 px padding; rows have 10 px corners, so the corners run parallel. Text, check marks and chevrons sit 12 px inside a row, 18 px from the surface's edge; group labels and footers line up with that text. Separators run the full width.
- **Selected items** get `--surface-hover` as fill and weight 600. Never an inverted fill, never a coloured edge.
- **Attention** ("Needs you") is shown by the inverted label, weight 600 and position at the top of the list. Never a coloured stripe, never a round counter badge. Counts are plain numbers.
- **Forms save from a save bar.** A page whose settings are saved together has no save button in its header. Once something changes, a raised bar rises at the bottom centre of the content and stays there while scrolling: "Unsaved changes", Discard, "Save changes" with ⌘S. Closing the browser tab with changes asks first.
- **Actions are icon buttons** (32×32, radius 10 px) with tooltip and shortcut. Text stays only on the one primary action of a page ("Create pull request", "Save changes") and on answer buttons of a request ("Allow once", "Deny"), where the word is the decision.
- **Type:** Fira Sans, Fira Code for paths, commands, branches and numbers. Sizes in `tokens.css`.
- **States** of a run are a glyph plus a word: Queued, Starting, Working, Needs you, Ready, Asleep, Failed, Interrupted, Expired. Group hints explain a state once per group, not per row.

## Screens

### Overview (`overview-*`)

Top to bottom: title with one status sentence, a start line (task field, pickers for repository, profile, machine, send icon), "Needs you" request cards that can be answered in place, then three boxes (This week, Machines, Subscription usage), then Activity next to Platform.

Platform lists the configuration areas with their current status. It is filled even on a quiet server; that is what keeps this screen from looking empty with thin data. With thin data the "Needs you" block is simply absent.

### Run (`run-*`)

- Header: the title, and below it one line: the state label (its tooltip is the status sentence), then chips with icon, each opening a popover: repository and branch, what the run was started from, "N linked" (not counting what it was started from), the sandbox ("fab-02 · sleeps in 14 min": machine, isolation, start, stay awake, keep work, sleep or wake, delete), the agent ("Builder · Opus · $3.42": profile, model, credential, reviewer, MCP servers, tokens and cost). The repository chip is absent for runs without repository. What does not fit scrolls sideways under a fade. The context meter is in the composer only.
- Once the conversation is scrolled away from its top, the title folds away (the toolbar names the run) and the line stays.
- The actions sit in the toolbar: icon actions (stop, commit and push, more), primary action "Create pull request" (icon only in a narrow toolbar), and showing or hiding the result. For a run without repository: only "sleep now" and more. A phone has no toolbar; there they end the line.
- No permanent metadata column and no step or tab bar under the title. Both were tried and rejected.
- Body with changes: conversation (440 px at 1434, 680 px at 2436) next to the result box (tabs Changes, Files, Preview, Terminal). At 1434 the file list sits above the diff. At 2436 file list, diff and live preview sit side by side.
- Body without changes: only the conversation, centred, max 860 px, with the composer directly under the last message.
- Conversation parts: user message (raised bubble, right), agent text, plan box, collapsed tool-call rows, expanded "Edited n files" group, reviewer note (dashed outline, second agent), permission request box with command, explanation and answer buttons, composer with attach, interrupt and send icons.
- The conversation is scrolled to the newest message.

### Machines (`machines-*`)

One box per machine: name, online label, specs, CPU, RAM and disk meters, slots, the runs awake on it, sandboxes asleep on it, agent version. Below: Placement and limits (settings rows), Queue, Add a machine (install command).

### Profile (`profile-*`)

Header with name, usage label, duplicate icon. "Save changes" sits in the save bar. Tabs Configuration, Runs, History. Settings boxes with uniform rows (label, one-line explanation, control on the right): Agent, Reviewer, Permissions, Limits, Skills. At 2436 an info column appears on the right (this week, used by, recent changes); at 1434 it is hidden.

## Responsive behaviour

- Designed for 1434×1480 and 2436×1480 first. 1440×900 must work: same layout as 1434, lists and conversation scroll.
- Open suggestion, not decided: make the second navigation collapsible below about 1600 px so the diff gets more room next to the conversation.

## Not designed yet

- Runs list page, Repositories, Skills, Sandbox image, Network, Credentials, Members, Usage, Settings. Build them with the same rule: second navigation lists the objects, content uses the page header and boxes.
- New-run dialog, command palette, chip popovers, tooltips.
- Empty server (no runs, no machines), error states, loading states.
- All run states as a full run page (only Needs you and Ready are drawn).
- Light theme was only spot-checked on two screens.
