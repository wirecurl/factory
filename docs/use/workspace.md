# Workspace: code and preview

The column on the right of a run is its workspace: the run's code, its changes and its live preview. Hide and show it with the button at the right end of the row of facts under the run's title, or with `⌘\` (`Ctrl+\`); drag its edge to resize it. To read code at length, let it take the run's whole width with the button at the right of its tabs, `⇧⌘\`, or a double-click on its edge; the conversation, the message field and requests step aside until you go back; the label beside the title still says when the run needs you. Its width, whether it shows and whether it takes the whole width are remembered in the browser, for every run, until you change them.

## Code

What the run did to `/work`: a tree on the left, one file on the right.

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

## Preview

Every port something listens on inside the sandbox appears here by itself, usually within two seconds of the server starting.

- Pick a port, reload, switch between desktop and phone width, or open the address in a new tab.
- The address works from any browser that can reach the server's preview port, for example to show the result to someone. Its secret part is unique to the run, so only people who have the address can open it.
- Servers that listen only on `localhost` inside the sandbox work too. The app sees itself as running on `localhost:<port>`, as on a developer's machine; hot reload over WebSockets passes through. It is not told the public address, so frameworks that check where a form comes from, such as Next.js, accept their own forms.
- An app that forbids being shown in a frame, with `X-Frame-Options` or `frame-ancestors`, may still be shown here: Factory's own address is allowed to frame it, and no other.
- Using a preview keeps the sandbox awake.

### Logs

**Logs**, beside the ports, shows what the sandbox's servers print, the end of it, updated every two seconds while you read:

- **Ports:** the server on a port, when its output goes to a file. That is so for the servers Factory starts after sleep, and for those the agent starts in the background with their output in a file, as its instructions ask. A server whose output went to the agent's command is not there.
- **Compose services:** each service, such as `postgres` or `redis`, also those that show no port, and **Compose start**, how the sandbox started them.

Logs live in the sandbox, so they can be read while it is awake.

### After the sandbox slept

Servers end when the sandbox goes to sleep. So that a preview works again without asking the agent, Factory remembers how each server was started:

- **Detected:** when a port starts listening, the runner finds the process behind it and the command that started it, for example `npm run dev` in `/work/app`. The preview shows it under the address. The runner also keeps what the command had in its environment beyond the sandbox's, such as a `PATH` the agent extended to tools it installed, and starts it with that again.
- **Set by hand:** **Edit** or **Set command** changes it, for example to `PORT=3000 npm start`, or adds one when nothing could be detected. A command you set is never replaced by detection. **Forget** removes it.

**Wake and start servers** wakes the sandbox and runs these commands in the background, in the agent's environment, without the agent and without using your subscription. A command that serves several ports starts once. What the server prints goes into the conversation if it ends.

**Wake when someone opens the preview** goes one step further: opening the preview of a sleeping sandbox wakes it and starts its servers. Visitors see a page that reloads by itself until the server answers. Anyone with the address can do that, so it is off by default and happens at most once a minute per run. The default for all runs is in **Settings → Lifetime defaults**; each run can choose otherwise.

Without it, the preview of a sleeping sandbox says so. When the interface has its own HTTPS domain, the page has a button **Wake and start the server**, which works for people signed in to Factory.

### Compose services

On hosts with [Docker in sandboxes](../operate/install.md#docker-in-sandboxes), the sandbox starts the services of the repository's Compose file that run from images, such as a database, a cache or a mail catcher, each time it starts, before servers come back for the preview. The run shows a line when they are up or did not start. Services that are built from the repository are the application itself: the sandbox leaves them to the agent, which runs the application from its sources as the README describes, or starts them with Compose when that is how the project runs. A service that depends on one of them waits for the agent too.

Before the start, the sandbox does what setup notes ask of a developer: if the repository has no `.env` but a template such as `.env.example`, and Git ignores `.env`, it copies the template. It also creates the directories the services bind-mount from the repository, so that they belong to the agent rather than to Docker's root.

Published ports that answer HTTP, such as Mailpit's web interface, appear in the preview; a database's or a cache's port does not. They come back with Compose after sleep, not as servers of their own.

How previews are published is described in [Previews](../operate/previews.md).
