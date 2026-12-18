# Sign-in and access

People sign in with **passkeys**: the phone, laptop or password manager they already unlock with a fingerprint, face or PIN. There are no passwords. Programs use **API keys**.

## The first account

When the server starts and nobody has an account yet, it writes a setup link to its log:

```sh
journalctl -u factory | grep "set up the first account"
```

Open the link, enter your name and make a passkey. You are the first admin. The link is valid for a day and once. To make a new one at any time:

```sh
sudo factory auth link
```

The same command lets an admin back in who lost their passkeys: open the link and enter **their existing name**; it adds a passkey to that person instead of making a new one.

## Passkeys belong to an address

A passkey works only at the address it was made at. `localhost` (through the SSH tunnel) and `factory.example.com` are two addresses, so make a passkey at each you use: sign in at one, open the other, and use **Settings → Your account → Add a passkey here**. Passkeys do not work at a bare IP address, nor over plain HTTP except at `localhost`; set a domain in [Domains and HTTPS](domains.md) for access from outside.

## People and roles

Admins invite people in **Settings → People and access**: a name, a role, and a link to send. The link is valid for 7 days and once; whoever opens it makes their passkey and is in.

| Role | May |
|---|---|
| Member | Start and continue their own runs, answer their requests, decide what their runs may reach off the allowlist, make projects and add people to them, see the settings, make their own API keys |
| Admin | Also see and act on every run (**All runs** in the sidebar's menu) and every project, change settings, credentials, network rules, hosts, profiles, skills, domains, and who may use Factory; **Settings → Operation** shows the whole server at a glance |

Members see their own runs and those shared with a project they are in, in the interface, the API and MCP alike; any other run answers as if it did not exist. Projects are private to their owner and the people they add. A run in a project is private unless the project shares its runs by default or the run's owner shares it. Who sees a shared run may read it, write to it and answer its requests; only its owner and admins delete it, move it, share it and decide what it may reach.

Runs and answers carry the signed-in person's name. There must always be one admin; admins cannot remove themselves.

## API keys

In **Settings → Your account**, make a key for each program, such as CI or a script. It is shown once. Send it as a header:

```sh
curl -H "Authorization: Bearer fx_…" https://factory.example.com/api/runs
```

A key acts as the person who made it, with their role, and stops working when it is removed or the person is.

## How it is protected

- Sessions last 30 days from the last use. The cookie is `HttpOnly`, `SameSite=Lax`, `Secure` over HTTPS, and belongs only to the interface's domain, so previews on their own domain cannot read or set it.
- Changes made with a session cookie must come from the interface's own origin.
- Setup and invitation tokens travel after the `#` of the link, so they never reach a server log; the server keeps only hashes of tokens, sessions and keys.
- People, passkeys, sessions and keys are in `central/auth/auth.json`; setup tokens in `central/auth/setup.json`.
