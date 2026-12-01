# Workspace: changes, files, preview

The column on the right of a run is its workspace. It is there when it has something to show: changes, a live preview, an open file, or a repository. A run that only talks keeps the whole width for the conversation. Hide and show it with the button at the top right, or with `⌘\` (`Ctrl+\`); drag its edge to resize it. Hiding it hides it for every run until you show it again; the choice is remembered in the browser.

## Changes

Everything the run changed since its first sandbox started, as a diff: one section per file, with its added and removed lines. A section folds with a click on its head. Lock files and generated code start folded. Tick **Viewed** on a file you have read: it folds, and opens again once the agent changes it further. It works whether or not `/work` is a Git repository: Factory takes a snapshot of `/work` when the first sandbox starts and compares against it.

## Branch

Runs that work in a GitHub repository have a line under the workspace's tabs that is always there: the run's branch, where it stands, and **Push** and **Open pull request**. A click on the line opens the branch's own view with its commits, what is uncommitted, and committing. See [Git and GitHub](git.md).

## Files

The files in `/work` as a tree, and a read-only viewer with syntax highlighting. Changed files are marked.

Changes and files are available while the run sleeps too: Factory reads them with a short-lived helper container that mounts the volumes read-only and has no network.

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
