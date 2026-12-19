# Factory UI · direction F "Workbench"

Successor of direction E ("Control plane", `../factory-ui-e/`). E made Factory a platform whose resources are equal entries in the navigation. F turns it into a harness one works in: projects and their runs are in front, everything that is set up once lives in Settings. The run view, the visual rules and the tokens of E stay.

No mockups yet. Where this file says nothing, E applies.

## The idea

1. The **sidebar** holds the work: new run, search, what needs you, and the projects with their runs.
2. The **content** shows a run, a project, or the start page.
3. **Settings** is a mode of its own: its navigation replaces the sidebar until one leaves it.

## Projects

A project is a workspace of its own in Factory, not a repository and not a plan. It has no tasks or topics; those belong to callers such as workbench.

| Part | What it is |
|---|---|
| Name | The only thing needed to create one |
| Repository | None or one GitHub repository, with its base branch. Connected, changed or removed at any time. New runs work in it; runs keep the repository they started with. |
| Defaults | Profile, machine and MCP servers of new runs |
| Instructions | Text every run of the project gets, so a project without repository still carries its context |
| Environment | With a repository: its image and `factory.yml` (what Settings → Sandbox image has per repository today) |
| People | Owner and invited members |
| Run visibility | Default for new runs: private (default) or shared with the project |

Every run of a project gets the project's **folder** at `/project`, shared with the project's other runs and outliving each of them. It is a volume per machine: runs on different machines see different folders. A run moved to another project gets that project's folder with its next sandbox; the folders go when the project is deleted.

A run belongs to one project or to none. Runs started through the API or MCP without a project land in **No project**; `POST /api/runs` and `start_run` take an optional project. A run can be moved to another project from its menu.

Migration: every repository existing runs used becomes a project named after it, owned by the person who started its newest run. Runs without repository stay in No project.

## Who sees what

- A project is private to its owner. The owner invites people on the server; they become members.
- A run is **private** (only the person who started it) or **shared with the project** (every member). New runs take the project's default; the run's owner changes it per run.
- Runs in No project are private.
- Admins have a view option **All runs**, which lists every run on the server, those in private projects included. Everyone else sees their own runs and those shared with them, through the interface, the API and MCP alike. A run one may not see answers as if it did not exist.
- Members who see a shared run may read it, write to it and answer its requests. Only its owner (or an admin) deletes it, changes its visibility, and decides what it may reach.

## Shell

| Region | Content |
|---|---|
| Sidebar | New run, search (⌘K), Needs you with count; Projects with `+`, each project folding out its runs (what needs you and works first, then the newest few, then "All n"); No project; at the bottom Settings and the account |
| Content | Toolbar, page, status bar as in E |

The second navigation and the fleet footer of E are gone. Machines, slots and quota stay in the status bar and open their settings.

The view option (mine / all runs) sits in the sidebar's menu and only admins have it.

## Pages

- **Start** (`/`): a large composer with project, profile and machine; below it Needs you and the recent runs. The dashboard of E moves to Settings → Operation.
- **Project** (`/projects/:id`): name, repository chip ("No repository · Connect" when there is none), composer, tabs Runs, Pull requests, Settings.
- **Run** (`/runs/:id`): as in E. Additions: profile and model switch at the composer (profiles of the run's agent only; the session goes on); the result area and the terminal toggle by keyboard.

## Terminal

A tab **Terminal** in the run's result area, beside Code and Preview, with a shell in the run's sandbox.

- Only the run's owner and admins open one.
- The shell runs as the agent's user, with the agent's network rules and credential placeholders: no more than the agent may.
- The conversation notes who opened a terminal and when; what is typed is not recorded.
- It lives while the run's page is open, also behind the other tabs; a sleeping sandbox is woken from the tab, without a turn.
- Where Ctrl is the shortcut key, the shell keeps Ctrl's keys while it has the keyboard; only ⌘J leaves it.

## Settings

| Group | Pages |
|---|---|
| You | Account (passkeys, API keys), Appearance, Run defaults (profile, model) |
| Agents | Profiles, Skills and helpers |
| Connections | Credentials and usage, GitHub, Integrations (MCP, webhooks) |
| Infrastructure | Machines (with queue and placement), Sandboxes (lifetimes and cleanup), Base image, Network |
| Server (admins) | Operation (the former overview), Members, Domains and HTTPS, Version and updates |

Projects are set up on their own page, not here.

## Keyboard

⌘K palette, ⌘B sidebar, ⌘\ result area (⇧⌘\ whole width), ⌘J terminal, ⌘E code, ⌘P files, ⌘[ and ⌘] back and forward, `C` new run. Browsers keep ⌘N, ⌘T and ⌘W for themselves. ⌘ is Ctrl outside Apple's systems. Where a keyboard types `[`, `]` or `\` with Option or AltGr, the shortcut takes that key too.

## Phone

Tabs: Needs you (with a dot while a run waits), Projects, New, More (Settings). Each returns to the page last open in it.

## Order of work

1. Visibility on the server: own runs, All runs for admins.
2. Settings as a mode, with the new groups.
3. Projects on the server: model, API, MCP, migration.
4. Sidebar with projects, project page, creating and connecting a repository.
5. Start page with the composer; the dashboard becomes Operation.
6. Run view and keyboard.
7. Run defaults per person, phone tabs.
8. The project's folder.
9. Terminal.

All steps are done.
