# Quick start

This sets up Factory on one Linux machine, connects a credential and starts a first run. It takes about fifteen minutes.

## What you need

- A Linux machine (x86-64) with systemd, for example a fresh Debian or Ubuntu VM. Two CPUs and 4 GB of memory are enough to start. The installer adds Docker and gVisor if they are missing.
- A Claude subscription (Pro or Max) or an Anthropic API key.

## 1. Install

On the machine, as root:

```sh
curl -fsSL https://github.com/wirecurl/factory/releases/latest/download/install.sh | sudo sh
```

The installer asks for the domain of the interface; Enter takes `<the machine's IPv4>.sslip.io`, which needs no DNS of your own, and Factory serves HTTPS for it with its own Let's Encrypt certificate. A domain of your own works too once its A record points at the machine. Then it downloads the latest release, checks its checksum, installs Docker and gVisor where they are missing, and sets Factory up as the systemd service `factory`. See [Installation](../operate/install.md) for the options, building it yourself, and a private repository.

On its first start the server builds the sandbox image, which takes a few minutes, becomes a host of its own, so this machine runs sandboxes right away, and creates the profiles, skills and helpers Factory ships with.

## 2. Open the interface

The installer ends with a link to set up the first account. With a domain, open the `https://` link. Without one, open a tunnel from your own computer and use the `localhost` link:

```sh
ssh -L 8080:localhost:8080 root@your-machine
```

## 3. Make your account

The link asks for your name and makes a passkey. Runs record who started them and who answered what. `sudo factory auth link` makes a new link if this one has expired.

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
