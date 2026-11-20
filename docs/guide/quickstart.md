# Quick start

This sets up Factory on one Linux machine, connects a credential and starts a first run. It takes about fifteen minutes.

## What you need

- A Linux machine (x86-64) with Docker. Two CPUs and 4 GB of memory are enough to start.
- Optional but recommended: [gVisor](https://gvisor.dev/docs/user_guide/install/) installed as a Docker runtime (`runsc`). Factory uses it automatically when it is there.
- A Claude subscription (Pro or Max) or an Anthropic API key.
- To build Factory: Go 1.26 or newer, and Node 24 for the web interface. Building can happen on another machine.

## 1. Build and install

```sh
git clone <repository> factory && cd factory
make                                   # web interface, then bin/factory
sudo install bin/factory /usr/local/bin/
docker build -t factory-sandbox sandbox/
```

`sandbox/Dockerfile` is the default sandbox image: Node.js, Git, ripgrep, the Claude Code agent adapter and a headless Chromium for checking web interfaces. Any image works if it has an ACP agent on its path and a non-root user whose home is `/home/node` and who owns `/work`.

## 2. Run the server

For a first try, in a terminal:

```sh
sudo factory serve --preview-addr :80
```

To keep it running, use a systemd service:

```ini
# /etc/systemd/system/factory.service
[Unit]
Description=Factory
After=docker.service
Requires=docker.service

[Service]
ExecStart=/usr/local/bin/factory serve --addr 127.0.0.1:8080 --link-addr :7443 --preview-addr :80
Restart=on-failure

[Install]
WantedBy=multi-user.target
```

```sh
sudo systemctl daemon-reload && sudo systemctl enable --now factory
```

The server listens on `127.0.0.1:8080`. It has no sign-in yet, so do not expose that port. From your own computer, open a tunnel and use the interface in your browser:

```sh
ssh -L 8080:localhost:8080 you@your-machine
# then open http://localhost:8080
```

On its first start the server also becomes a host of its own, so this machine runs sandboxes right away. It creates the profiles, skills and helpers Factory ships with.

## 3. Tell Factory who you are

At the bottom left of the interface, enter your name. Runs record who started them and who answered what.

## 4. Connect a credential

Open **Settings → Credentials → Connect credential**:

- For a **Claude subscription**, run `claude setup-token` on any computer where Claude Code is installed and logged in, and paste the token it prints. It is valid for a year.
- For an **Anthropic API key**, create one in the Anthropic Console and paste it.

Factory checks the credential with the provider right away (this costs nothing) and stores it encrypted on the server. It is never shown again, and it never enters a sandbox.

## 5. Start a run

On **Home**, describe a task, for example:

> Create a small Node.js script in /work that prints the five largest files in a directory, with a test.

Press Enter. The run opens: you see the agent's messages, the commands it runs and the files it changes. When it asks for permission, answer in the card above the composer. When it is done, look at **Changes** in the workspace on the right.

Send a follow-up in the same run. The sandbox stays awake for 15 minutes after the last message; after that it goes to sleep, and your next message wakes it on the same files.

## 6. Try a preview

Ask the agent to start a web server, for example "start a small HTTP server on port 3000 that serves a hello page, in the background". Open **Preview** in the workspace: the port appears on its own, with an address you can also open in another browser tab.

## Next steps

- [Concepts](./concepts.md): runs, sandboxes, hosts, profiles in one page.
- [Agent profiles](../use/profiles.md): pick the UI/UX designer or the Planner for a run, or make your own.
- [Hosts](../operate/hosts.md): add a second machine.
- [Network](../use/network.md): allow a destination your project needs.
