# Workspace: changes, files, preview

The panel on the right of a run is its workspace. Toggle it with the button at the top right; drag its edge to resize it. Your choice is remembered in the browser.

## Changes

Everything the run changed since its first sandbox started, as a diff: a list of files with added and removed lines, then one diff per file. It works whether or not `/work` is a Git repository: Factory takes a snapshot of `/work` when the first sandbox starts and compares against it.

## Branch

Runs that work in a GitHub repository have a Branch tab: the run's branch, its commits, what is uncommitted, and the steps to commit, push and open a pull request. See [Git and GitHub](git.md).

## Files

The files in `/work` as a tree, and a read-only viewer with syntax highlighting. Changed files are marked.

Changes and files are available while the run sleeps too: Factory reads them with a short-lived helper container that mounts the volumes read-only and has no network.

## Preview

Every port something listens on inside the sandbox appears here by itself, usually within two seconds of the server starting.

- Pick a port, reload, switch between desktop and phone width, or open the address in a new tab.
- The address works from any browser that can reach the server's preview port, for example to show the result to someone. Its secret part is unique to the run, so only people who have the address can open it.
- Servers that listen only on `localhost` inside the sandbox work too. The app sees itself as running on `localhost:<port>`, as on a developer's machine; hot reload over WebSockets passes through.
- Using a preview keeps the sandbox awake.

### After the sandbox slept

Servers end when the sandbox goes to sleep. So that a preview works again without asking the agent, Factory remembers how each server was started:

- **Detected:** when a port starts listening, the runner finds the process behind it and the command that started it, for example `npm run dev` in `/work/app`. The preview shows it under the address.
- **Set by hand:** **Edit** or **Set command** changes it, for example to `PORT=3000 npm start`, or adds one when nothing could be detected. A command you set is never replaced by detection. **Forget** removes it.

**Wake and start servers** wakes the sandbox and runs these commands in the background, in the agent's environment, without the agent and without using your subscription. A command that serves several ports starts once. What the server prints goes into the conversation if it ends.

**Wake when someone opens the preview** goes one step further: opening the preview of a sleeping sandbox wakes it and starts its servers. Visitors see a page that reloads by itself until the server answers. Anyone with the address can do that, so it is off by default and happens at most once a minute per run. The default for all runs is in **Settings → Lifetime defaults**; each run can choose otherwise.

Without it, the preview of a sleeping sandbox says so. When the interface has its own HTTPS domain, the page has a button **Wake and start the server**, which works for people signed in to Factory.

How previews are published is described in [Previews](../operate/previews.md).
