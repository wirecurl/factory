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

For each credential: its kind, the last four characters, about when it ends, when it was last used and how often, the last refusal from the provider with its message, and, for subscriptions, how much of the 5-hour and weekly windows is used and when they reset. These figures come from the provider's answers to the agents' requests, so they are as fresh as the last request; the page updates by itself as agents work. A new subscription shows its windows with the first request an agent makes with it. When the provider refuses requests because a window ran out, that window shows as used up at 100% until it resets, even if the last figure before was a little lower. Home and the sidebar show the same for the default credential.

From a credential's menu: **Check now**, **Use for new runs** (make it the default), **Rename**, **Disconnect**.

## How lending works

1. When a run starts, the server picks its credential: the one the run or its profile names, else the provider's default.
2. The sandbox gets a placeholder in the variable the agent reads (`CLAUDE_CODE_OAUTH_TOKEN` or `ANTHROPIC_API_KEY`) and the address of its host's gateway as the API's base address.
3. The agent's requests go to the gateway, which passes them over the host's connection to the server.
4. The server replaces the placeholder with the real secret and sends the request to the provider. The answer streams back the same way.

A run keeps its credential while it exists. If it is disconnected, the run uses the default from its next request on.

Secrets are stored encrypted with AES-256-GCM. The key is in a file of its own (by default `/var/lib/factory/vault.key`), apart from the data. See [Data, backups, upgrades](../operate/data.md).

## Running Factory without a server

`factory run` on its own (without `factory serve`) has no vault. It takes an environment file with the credential (`--credentials`) and gives it to the sandbox directly.
