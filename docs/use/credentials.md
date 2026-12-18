# Credentials

Agents need a credential to reach their model provider. Factory keeps credentials on the server and lends them to runs; sandboxes never see them.

## Kinds

| Kind | Where it comes from | Notes |
|---|---|---|
| Claude subscription | `claude setup-token` on a computer with Claude Code logged in to your Pro or Max plan | valid for about a year; use counts against the subscription's 5-hour and weekly limits |
| Anthropic API key | Anthropic Console, API keys | billed per use to its organization |

## Connecting one

**Settings → Credentials → Connect credential**: choose the kind, give it a name, paste the secret. The dialog lists the steps to get a secret of the chosen kind. Factory checks it against the provider immediately by listing the models, which costs nothing, and tells you if the provider refuses it. A secret of the wrong kind (an API key pasted as a subscription token) is refused with a clear message.

The first credential for a provider becomes its **default**. Runs and profiles that do not name one use the default.

## What you see

For each credential: its kind, the last four characters, about when it ends, when it was last used and how often, the last refusal from the provider with its message, and, for subscriptions, how much of the 5-hour and weekly windows is used and when they reset. These figures come from the provider's answers to the agents' requests, so they are as fresh as the last request; the page updates by itself as agents work. A new subscription shows its windows with the first request an agent makes with it. When the provider refuses requests because a window ran out, that window shows as used up at 100% until it resets, even if the last figure before was a little lower. **Settings → Operation** and the status bar show the same for the default credential.

Below that, each credential shows what this server's runs used of it in the last five hours and seven days: tokens and cost. Factory counts these itself from the provider's answers as they pass the server, for every agent of every run. They are the part of the account's use that went through Factory; use in claude.ai or in Claude Code on someone's laptop appears only in the provider's percentages. Cost is at the provider's list prices. For an API key that is what is billed; for a subscription it is what the same tokens would cost with an API key, a way to compare runs.

A run shows the same for itself under its sandbox menu, as **Model use**, with a breakdown by model and kind of token on hover.

From a credential's menu: **Check now**, **Use for new runs** (make it the default), **Rename**, **Belongs to…** (for a subscription), **Disconnect**.

## Whose a subscription is

A subscription belongs to one person, and the providers do not allow sharing it. Factory keeps track of that:

- A subscription you connect belongs to you. **Belongs to…** gives it to someone else or to nobody; the list shows whose it is. A subscription given to nobody is used by no run.
- A run may use only the subscriptions of the person who started it. Naming someone else's, when starting a run, sending a message or [switching a run's credential](runs.md#switching-the-credential), is refused.
- API keys are billed to an organization and can be shared by everyone.
- The default credential for new runs is lent by the same rule. A run whose person may not use it gets their own subscription, else a shared API key; if there is neither, it does not start, and the refusal says why.

## Whose a run is

Every run belongs to one person and uses only credentials that are theirs to use: their own subscription, their own API key, or an API key their organization gives everyone. Never another person's subscription.

- The person who starts a run owns it. Starting it with your API key from **Settings → Your account** makes you the owner, the same as starting it in the interface.
- Messages may come from you or from a program that uses your API key, such as a scheduler that sends the run a check every hour. The run stays yours and uses your credential either way.
- You answer for what your runs do: you see their questions, check their results and can stop them at any time.

For a program that sends runs work on its own, use an API key, not a subscription. The providers allow automated use of a subscription only in narrow cases; see the notes on the providers' rules in the concept (`KONZEPT.md`, section 9).

## How lending works

1. When a run starts, the server picks its credential: the one the run names; else its profile's, if the run's person may use it; else the first they may use of the default, their own subscription and a shared API key.
2. The sandbox gets a placeholder in the variable the agent reads (`CLAUDE_CODE_OAUTH_TOKEN` or `ANTHROPIC_API_KEY`) and the address of its host's gateway as the API's base address.
3. The agent's requests go to the gateway, which passes them over the host's connection to the server.
4. The server replaces the placeholder with the real secret and sends the request to the provider. The answer streams back the same way.

A run keeps its credential while it exists. If it is disconnected, the run gets another by the same rule from its next request on. If its person may no longer use it, for example because the subscription was given to someone else, the agent's requests and the run's messages are refused until the run is [switched](runs.md#switching-the-credential) to one they may use.

Secrets are stored encrypted with AES-256-GCM. The key is in a file of its own (by default `/var/lib/factory/vault.key`), apart from the data. See [Data, backups, upgrades](../operate/data.md).

## Running Factory without a server

`factory run` on its own (without `factory serve`) has no vault. It takes an environment file with the credential (`--credentials`) and gives it to the sandbox directly.
