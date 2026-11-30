# Subscription limits

A Claude subscription counts its use in two windows: five hours and a week. When one is used up, the provider refuses requests until it resets. Factory shows how full each window is and keeps a history of it, so you can see a window filling up before a run stops on it.

## Where the figures come from

Factory never sends a request to Anthropic just to read the limits: no probes, no pings. Every figure comes from something that happens anyway:

| Source | What it is |
|---|---|
| `request` | The headers of the provider's answer to a model request an agent of a run made. |
| `agent` | Claude Code's own rate limit event in a run. It names its window only sometimes; when it does not, it is kept but fills no window. |
| `turn` | A turn the provider refused because a window ran out. The window is full until the reset the agent was told. |
| `report` | A report from a person's own Claude Code session on their computer, when they set it up (see below). |
| `check` | Someone pressed **Check now** on the credential. This one does make a request, the free list of models, because a person asked for it. |

So while no run works and nobody reports, Factory learns nothing new, and its newest figure only ages. Use of the same subscription in claude.ai on the web, in the desktop or mobile apps, or in Claude Code on a computer without the report, is invisible to Factory until the next figure arrives; it then shows as growth nobody explains.

Every figure is kept, with its time, source and run, for 120 days: `GET /api/credentials/{id}/usage` returns them (see the [HTTP API](../reference/api.md#subscription-limits)). A run that works for hours would make one figure per request, so of the passive sources (`request`, `agent`) a figure is kept only when it moved by at least half a point, the status changed, or five minutes passed since the last one kept from that source.

The headers the provider sends are not documented. The server logs once a day per subscription which of them arrived ("quota: the provider's answers for c-… carry …"), so a renamed one shows in the log.

## Reading the figures

Each window shows its newest figure with its age and source, for example:

> 5-hour window: **≥ 42 %** · as of 14:05 · source run 20261130-140000-a1b2c3

- **42 %** is what the provider said at 14:05, in the answer to a request of that run.
- **as of 14:05** is when Factory learned it. Up to 15 minutes old, the figure counts as current.
- **≥** appears once the figure is older than that and the window has not reset since: use can only have grown, so at least 42 % is used now, maybe more. Someone may have kept working in claude.ai or on their laptop.
- After the window's reset time the figure says nothing about the new window: it is **unknown**, though at least 0 %. Factory does not guess; the next request, report or check brings a new figure.
- The source is `run <id>` for a figure from a run's request, its agent or a refused turn; `report from <device>` for a report from someone's Claude Code; `check` for **Check now**; nothing for a figure from before the history was kept.

Why not simply ask? A request only to read the limits would be traffic of a kind the subscription is not meant for, made by a program on a schedule, with someone's personal subscription. Factory keeps to the requests its agents make for their work and to what people choose to report. The price is that figures age; Factory says so instead of hiding it.

A run that starts on an old figure finds out with its first request: the answer brings a new figure, and if the window is full, the provider refuses and the turn stops on the limit (see [Runs](runs.md#switching-the-credential)).

## Reporting from your own Claude Code

If you use the same subscription in Claude Code on your own computer, it can tell Factory what it knows of the windows. Claude Code gives its status line the windows as part of its input (`rate_limits.five_hour` and `rate_limits.seven_day`, see Claude Code's [status line documentation](https://code.claude.com/docs/en/statusline)); a small script in the status line passes them on. It:

- sends nothing to Anthropic, only to your Factory server, and only figures Claude Code already has;
- sends only when a figure changed, at most once a minute, in the background, never retrying and never making the status line wait;
- shows your own status line as before.

Use in claude.ai on the web, in the desktop or mobile apps, stays invisible: only Claude Code has a status line.

### Setting it up

1. **Make a report token.** For a subscription you may use (your own, or one given to nobody): `POST /api/credentials/{id}/report-tokens` with `{"name": "my laptop"}`, signed in or with your [API key](../operate/access.md). The answer has the token as `secret`, this once. It is good for nothing but reporting this one subscription.

   ```sh
   curl -s -X POST https://factory.example.com/api/credentials/c-…/report-tokens \
     -H "Authorization: Bearer fx_…" -d '{"name":"my laptop"}'
   ```

2. **Install the script** from the repository, [`scripts/factory-statusline.sh`](https://github.com/wirecurl/factory/blob/main/scripts/factory-statusline.sh), for example as `~/.claude/factory-statusline.sh`, and make it executable. It needs `jq` and `curl`.

3. **Write the settings** to `~/.config/factory/report`, readable only by you (`chmod 600`):

   ```
   url=https://factory.example.com
   token=fxr_…
   device=my laptop
   ```

   `device` is optional; the host name is used without it. It is what Factory shows as the source.

4. **Put it into the status line** in `~/.claude/settings.json`. Your own status line command, if you have one, goes after the script:

   ```json
   {
     "statusLine": {
       "type": "command",
       "command": "~/.claude/factory-statusline.sh ~/.claude/statusline.sh"
     }
   }
   ```

   A command with pipes or quotes of its own goes in as `… factory-statusline.sh sh -c '…'`.

Revoke a token with `DELETE /api/credentials/{id}/report-tokens/{token}`; list yours with `GET /api/credentials/{id}/report-tokens`. A token stops working when the subscription is given to someone else or disconnected.
