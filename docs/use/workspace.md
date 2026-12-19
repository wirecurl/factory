# Workspace: code, preview and terminal

The column on the right of a run is its workspace: the run's code, its changes, its live preview and a terminal in its sandbox. Hide and show it with the button at the right end of the row of facts under the run's title, or with `⌘\` (`Ctrl+\`); drag its edge to resize it. To read code at length, let it take the run's whole width with the button at the right of its tabs, `⇧⌘\`, or a double-click on its edge; the conversation, the message field and requests step aside until you go back; the label beside the title still says when the run needs you. Its width, whether it shows and whether it takes the whole width are remembered in the browser, for every run, until you change them.

## Code

What the run did to `/work`: a tree on the left, one file on the right. `⌘E` shows it, and hides the workspace when it shows already. `⌘P`, or the search button at the right of the tabs, opens any file of the run by its name, the changed ones first.

- **Changed | All** above the tree: the files the run changed since its first sandbox started (shown while there are any), or every file in `/work` with the changed ones in place. The tree ends with the total of added and removed lines.
- A changed file opens on its **Changes**: its diff with the line numbers of both sides. **File** shows the whole file with syntax highlighting. The switch is there for every file.
- Tick **Viewed** on a file you have read; the mark holds until the agent changes the file further. The arrows beside it go to the changed file before and after.
- The info button tells the file's status, changes, size, lines and kind, and copies its path. The pin keeps a file open in a tab of its own.
- Drag the tree's edge to make it wider or narrower. Where the workspace is narrow, the tree opens from the button at the start of the row.

### Naming things with @

Type `@` in the message field to name something of the run: a file (the changed ones first), an earlier turn of the conversation, an issue or pull request of its repository (what you type is searched on GitHub too), another run (those of the same repository first), a commit of the run's branch, or a port of the preview. Keep typing to narrow the list, and take an entry with Tab or Enter; it stands in your text as a pill, which its × or Backspace right after it removes. Add lines to a file as in `@PaymentForm.tsx:21-24`. The message the agent gets holds what each pill names (the path, `turn 3` with the start of the agent's answer, `#482` with the issue's title, the other run's title with its repository, branch and pull request so the agent can fetch its work, the short hash, `localhost:5173`), and the conversation shows each as a link to the place.

### Comments on lines

Select lines of code with the mouse, or click a line number (shift-click for more). A small bar appears under the selection: **Comment** lets you write what the agent should do there, **Add to message** takes the lines as they are. Your notes wait as pills in the message field and go with your next message, which you may then send without text: the agent gets each place as its path and lines, the lines themselves, and what you wrote. A pill leads back to its lines, shows the comment when you hold the pointer over it, and its × removes the note. In the code, the lines of a note are underlined; hold the pointer over them to read the note, or click them to keep it open and edit or remove it. It says so if the file changed since.

### Questions on the side

**Ask** in the same bar puts a question about the selected lines to a second session of the agent that only reads (it may read and search files, nothing else) and answers beside the work: the agent goes on undisturbed, and nothing of the question reaches it. The session knows the run's task, the lines and your question. The lines get a dashed underline, and the answer waits there: hold the pointer over them, or click them to keep the thread open and ask more; each thread keeps its own session while the sandbox is awake, and a new one reads the thread so far. **Give to the agent** turns the questions and answers into a note on the lines, which goes with your next message like any other.

A question wakes a sleeping sandbox, and the sandbox goes to sleep again once the answer is there and nothing else keeps it awake. The conversation says who asked about which lines, with a link to them, so everyone on the run finds the thread. The session runs the run's agent and model with the run's credential.

### Links

- In the conversation, the files, lines, commits, pull requests and ports the agent names are links: a file opens here, at its lines; a port opens the preview.
- In a file, the module of a relative import is a link to its file.
- The info button of a file tells in which turns the agent changed it; each leads to its place in the conversation.

It works whether or not `/work` is a Git repository: Factory takes a snapshot of `/work` when the first sandbox starts and compares against it.

## Branch

Runs that work in a GitHub repository have a line under the workspace's tabs that is always there: the run's branch, where it stands, and **Push** and **Open pull request**. A click on the line opens the branch's own view with its commits, what is uncommitted, and committing. See [Git and GitHub](git.md).

The code is available while the run sleeps too: Factory reads them with a short-lived helper container that mounts the volumes read-only and has no network.

## Terminal

The run's owner and admins open a shell in the run's sandbox with **Terminal**, or `⌘J`, which also hides it again. It is a real terminal in `/work`, for looking around, running a test or starting a server by hand.

- The shell runs as the agent's user, with the agent's network rules and placeholders for its credentials: what the agent may not reach, the terminal may not either.
- The conversation notes who opened a terminal and when. What is typed in it is not recorded.
- It lives as long as the run's page is open, also behind the other tabs. Closing the page, or the sandbox going to sleep, ends it; **Open a new one** starts another.
- Using it keeps the sandbox awake. While the sandbox sleeps, **Wake the sandbox** starts it without a turn of the agent.
- With Ctrl as the shortcut key (outside a Mac), the terminal keeps Ctrl's keys for the shell, such as `Ctrl+C`, `Ctrl+E` and `Ctrl+R`; only `Ctrl+J` leaves it.

## Preview

Every port something listens on inside the sandbox appears here by itself, usually within two seconds of the server starting.

- Pick a port, reload, switch between desktop and phone width, or open the address in a new tab.
- The address works from any browser that can reach the server's preview port, for example to show the result to someone. Its secret part is unique to the run, so only people who have the address can open it.
- Servers that listen only on `localhost` inside the sandbox work too. The app sees itself as running on `localhost:<port>`, as on a developer's machine; hot reload over WebSockets passes through. It is not told the public address, so frameworks that check where a form comes from, such as Next.js, accept their own forms.
- An app that forbids being shown in a frame, with `X-Frame-Options` or `frame-ancestors`, may still be shown here: Factory's own address is allowed to frame it, and no other.
- Using a preview keeps the sandbox awake.

### Logs

**Logs**, beside the ports, shows what the sandbox's servers print, the end of it, updated every two seconds while you read:

- **Ports:** the server on a port, when its output goes to a file. That is so for the servers Factory starts, and for those the agent starts in the background with their output in a file, as its instructions ask. A server whose output went to the agent's command is not there.
- **App setup** and **App start 1, 2, …:** what the setup and the start commands of the repository's `factory.yml` printed.
- **Compose services:** each service, such as `postgres` or `redis`, also those that show no port, and **Compose start**, how the sandbox started them.

Logs live in the sandbox, so they can be read while it is awake.

### After the sandbox slept

Servers end when the sandbox goes to sleep. So that a preview works again without asking the agent, Factory remembers how each server was started:

- **Detected:** when a port starts listening, the runner finds the process behind it and the command that started it, for example `npm run dev` in `/work/app`. The preview shows it under the address. The runner also keeps what the command had in its environment beyond the sandbox's, such as a `PATH` the agent extended to tools it installed, and starts it with that again.
- **Set by hand:** **Edit** or **Set command** changes it, for example to `PORT=3000 npm start`, or adds one when nothing could be detected. A command you set is never replaced by detection. **Forget** removes it.

The agent starts the app itself when it needs it, to test it or to take screenshots: with `factory app start` in the sandbox, which sets it up and starts it as `factory.yml` says, or tells it that it runs already, and waits until it listens. What the agent starts for its turn, that app and servers it started on its own, stops five minutes after the turn ends, unless someone opened the preview since or still has it open; the conversation says so. An app you started stays until you stop it or the sandbox sleeps.

**Stop** (the square beside the address) ends the app's servers, also those the agent started itself, and stops its Compose services, keeping their data; the sandbox and the agent go on. Use it to free the memory the app holds when nobody looks at it. Starting the app again brings the Compose services back first. The preview in Factory never starts the app by itself, only its buttons do.

**Start app** runs these commands in the background, in the agent's environment, without the agent and without using your subscription; for a sleeping sandbox it is **Wake and start the app**. A command that serves several ports starts once. What the server prints goes into the conversation if it ends. When the repository has a [`factory.yml`](#the-app-factoryyml), Factory starts the app as it says instead.

Visitors of the preview can start the app too: when the sandbox sleeps, or nothing listens on the port in an awake one, the preview shows a button that wakes the sandbox and starts the app, then a page that reloads by itself until the app answers. Opening the address alone starts nothing, so link previews and tabs left open do not. Anyone with the address can press it, at most once a minute per run, and not after the run's last sandbox crashed; **Start the app when someone opens the preview** turns it off for a run. See [Previews](../operate/previews.md#when-the-sandbox-sleeps).

When a sandbox runs out of memory, the kernel ends it and the run says so in its conversation. The next sandbox, with your next message, does not start the app by itself then; start it when you need it.

When it is off, the preview of a sleeping sandbox says so. When the interface has its own HTTPS domain, the page has a button **Wake and start the server**, which works for people signed in to Factory.

### The app: factory.yml

A run often needs the app itself, for example to take screenshots for a ticket, and every run starts from a fresh clone and an empty database. How the app is set up and started therefore lives in the repository, versioned with the code, in a `factory.yml` in its root:

```yaml
app:
  setup: mise run setup     # before every start; safe to run again, asks nothing
  start:                    # each runs in the background; Factory finds their ports
    - mise run dev:api
    - mise run dev:web
```

- `setup` runs in the work directory once the Compose services are up: installing dependencies, migrating the database, creating a test user when it is missing. It must not wait for input, and it runs before every start, so it must be safe to run again. A block (`setup: |`) holds several lines.
- `start` is one command or a list. Each runs in the background in a session of its own; the ports they listen on appear in the preview by themselves. A failed setup stops the start.
- Point the commands at the project's own entry points, such as a mise task, a Makefile target, an npm or composer script or `bin/setup`, so they serve developers too and change with the code. Factory knows nothing about frameworks; it only runs these commands.

The app starts when someone presses **Start app** or opens the preview, or, for a run started with `"app": true` through the API or MCP, with every sandbox, beside the agent's work. **Start the app with every sandbox** in the preview turns that on or off for a run. The agent learns from its instructions where the logs are and that it should not start the app a second time.

When the setup or a start command fails, the preview shows what it printed, with **Ask the agent to fix it**.

When the app is to start but the repository has no `factory.yml` and the run knows no server, the run asks in the conversation, as it does about destinations off the allowlist:

- **Set it up in its own run** (recommended): a new run of the repository, on the same base branch, finds out how the app is set up and started, whatever the stack. It adds entry points in the tool the project uses, writes the `factory.yml`, checks both from a fresh start with a screenshot, notes how to sign in in `AGENTS.md`, and asks you with a form when it needs a decision, such as the test user's password. When a turn of it ends with commits, Factory opens the pull request. Once that is merged, every run starts the app by itself.
- **Start it in this run only:** the agent of this run sets the app up and starts it, without a `factory.yml`.
- **Don't ask for this repository:** runs of the repository no longer ask, until someone chooses **Ask again**.

The same choice shows in the preview.

### Package caches

The runs of a repository on a host share a volume of package caches, mounted at `/cache`, so setting the app up from a fresh clone does not download every dependency again. Factory points uv, pip, Poetry, npm, pnpm, Yarn, Bun, Composer, Bundler, Go, Deno and mise there, unless the image sets their cache otherwise. Runs of the same repository see what others put there; runs of other repositories do not. The volume goes once no run of the repository is left on the host.

### Compose services

On hosts with [Docker in sandboxes](../operate/install.md#docker-in-sandboxes), the sandbox starts the services of the repository's Compose file that run from images, such as a database, a cache or a mail catcher, each time it starts, before servers come back for the preview. The run shows a line when they are up or did not start. Services that are built from the repository are the application itself: the sandbox leaves them to the agent, which runs the application from its sources as the README describes, or starts them with Compose when that is how the project runs. A service that depends on one of them waits for the agent too.

Before the start, the sandbox does what setup notes ask of a developer: if the repository has no `.env` but a template such as `.env.example`, and Git ignores `.env`, it copies the template. It also creates the directories the services bind-mount from the repository, so that they belong to the agent rather than to Docker's root.

Published ports that answer HTTP, such as Mailpit's web interface, appear in the preview; a database's or a cache's port does not. They come back with Compose after sleep, not as servers of their own.

How previews are published is described in [Previews](../operate/previews.md).
